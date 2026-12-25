package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ip_checker/pkg/allowlist"
	"ip_checker/pkg/db"
	"ip_checker/pkg/models"
)

type fakeRegistryStore struct {
	pingErr           error
	credential        *db.AgentCredential
	agent             *db.AgentRecord
	heartbeat         *models.AgentHeartbeat
	report            *models.Report
	source            *models.SourceInfo
	claimedJob        *models.ScanJob
	startedAttempt    int
	completedAttempt  int
	failedAttempt     int
	failedReason      string
	completeDuplicate bool
	jobErr            error
	allowlistRules    []allowlist.Rule
}

func (f *fakeRegistryStore) Ping(context.Context) error {
	return f.pingErr
}

func (f *fakeRegistryStore) RedeemEnrollmentToken(_ context.Context, token, requestID, agentToken string, _ models.AgentMetadata) (*db.AgentCredential, error) {
	if token != "valid-enrollment" {
		return nil, db.ErrInvalidEnrollmentToken
	}
	return f.credential, nil
}

func (f *fakeRegistryStore) AuthenticateAgentToken(_ context.Context, token string) (*db.AgentRecord, error) {
	if token != "valid-agent-token" {
		return nil, db.ErrAgentNotFound
	}
	return f.agent, nil
}

func (f *fakeRegistryStore) RecordAgentHeartbeat(_ context.Context, _ string, heartbeat models.AgentHeartbeat) error {
	f.heartbeat = &heartbeat
	return nil
}

func (f *fakeRegistryStore) SaveReport(report *models.Report, source *models.SourceInfo) error {
	f.report, f.source = report, source
	return nil
}

func (f *fakeRegistryStore) ClaimNextScanJob(context.Context, string) (*models.ScanJob, error) {
	return f.claimedJob, f.jobErr
}

func (f *fakeRegistryStore) StartScanJob(_ context.Context, _, _ string, attempt int) error {
	f.startedAttempt = attempt
	return f.jobErr
}

func (f *fakeRegistryStore) CompleteScanJob(_ context.Context, _, _ string, attempt int, report *models.Report, source *models.SourceInfo) (bool, error) {
	f.completedAttempt = attempt
	f.report, f.source = report, source
	return f.completeDuplicate, f.jobErr
}

func (f *fakeRegistryStore) FailScanJob(_ context.Context, _, _ string, attempt int, reason string) error {
	f.failedAttempt, f.failedReason = attempt, reason
	return f.jobErr
}

func (f *fakeRegistryStore) ActiveAllowlistRules(context.Context) ([]allowlist.Rule, error) {
	return f.allowlistRules, nil
}

func newTestAPI() (*api, *fakeRegistryStore) {
	store := &fakeRegistryStore{
		credential: &db.AgentCredential{AgentID: "agent-uuid", Name: "test-agent"},
		agent:      &db.AgentRecord{ID: "agent-uuid", Name: "test-agent", Status: "active"},
	}
	return &api{store: store}, store
}

func TestHandleHealthReflectsDatabaseState(t *testing.T) {
	app, store := newTestAPI()
	request := httptest.NewRequest(http.MethodGet, "/health", nil)
	response := httptest.NewRecorder()
	app.handleHealth(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("healthy database status = %d", response.Code)
	}

	store.pingErr = errors.New("database unavailable")
	response = httptest.NewRecorder()
	app.handleHealth(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("unhealthy database status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}

func TestHandleEnrollReturnsCredential(t *testing.T) {
	app, _ := newTestAPI()
	body := `{"enrollment_token":"valid-enrollment","request_id":"123e4567-e89b-42d3-a456-426614174000","agent_token":"agt_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG","metadata":{"hostname":"node1","os":"linux","arch":"amd64","version":"test"}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/enroll", strings.NewReader(body))
	response := httptest.NewRecorder()

	app.handleEnroll(response, req)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	var got models.AgentEnrollmentResponse
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.AgentID != "agent-uuid" || got.Name != "test-agent" {
		t.Fatalf("unexpected enrollment response: %+v", got)
	}
	if strings.Contains(response.Body.String(), "agent_token") {
		t.Fatal("server must not return the permanent token; it is generated and persisted by the agent")
	}
}

func TestHandleEnrollRejectsInvalidToken(t *testing.T) {
	app, _ := newTestAPI()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/enroll", strings.NewReader(`{"enrollment_token":"bad"}`))
	response := httptest.NewRecorder()
	app.handleEnroll(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestHandleHeartbeatRequiresToken(t *testing.T) {
	app, _ := newTestAPI()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/heartbeat", strings.NewReader(`{}`))
	response := httptest.NewRecorder()
	app.handleHeartbeat(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestHandleHeartbeatRecordsNetwork(t *testing.T) {
	app, store := newTestAPI()
	body := `{"metadata":{"hostname":"node1","os":"linux","arch":"amd64","version":"test"},"network":{"public_ipv4":"8.8.8.8","asn":15169,"asn_org":"Google LLC","provider_label":"Google","source":"test"},"control_check":{"observed_at":"2026-12-25T10:00:00Z","status":"healthy","configured_endpoints":1,"healthy_endpoints":1,"observations":[{"endpoint":"www.example.com","hostname":"www.example.com","address":"8.8.8.8","address_family":"ipv4","resolver":"system","observed_at":"2026-12-25T10:00:00Z","dns_success":true,"tcp_success":true,"tcp_connect_ms":10,"tls_success":true,"tls_handshake_ms":20,"tls_version":"TLS 1.3","tls_cipher_suite":"TLS_AES_128_GCM_SHA256"}]}}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/heartbeat", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleHeartbeat(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	if store.heartbeat == nil || store.heartbeat.Network == nil || store.heartbeat.Network.PublicIPv4 != "8.8.8.8" {
		t.Fatalf("heartbeat was not passed to storage: %+v", store.heartbeat)
	}
	if store.heartbeat.ControlCheck == nil || store.heartbeat.ControlCheck.Status != "healthy" ||
		len(store.heartbeat.ControlCheck.Observations) != 1 {
		t.Fatalf("control check was not passed to storage: %+v", store.heartbeat.ControlCheck)
	}
}

func TestHandleReportBindsAuthenticatedAgent(t *testing.T) {
	app, store := newTestAPI()
	body := `{"agent_id":"agent-uuid","source_ip":"8.8.8.8","source_org":"AS15169 Google","timestamp":"2026-12-10T12:00:00Z","results":[]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/report", strings.NewReader(body))
	req.Header.Set("X-Agent-Token", "valid-agent-token")
	response := httptest.NewRecorder()
	app.handleReport(response, req)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	if store.source == nil || store.source.AgentID != "agent-uuid" {
		t.Fatalf("report was not bound to authenticated agent: %+v", store.source)
	}
}

func TestHandleReportRejectsAgentIDMismatch(t *testing.T) {
	app, store := newTestAPI()
	body := `{"agent_id":"some-other-agent","results":[]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/report", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleReport(response, req)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusForbidden)
	}
	if store.report != nil {
		t.Fatal("mismatched report must not be persisted")
	}
}

func TestHandleJobsReturnsEmptyListForAuthenticatedAgent(t *testing.T) {
	app, _ := newTestAPI()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/jobs", nil)
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobs(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), `"jobs":[]`) {
		t.Fatalf("unexpected jobs response: %s", response.Body.String())
	}
}

func TestHandleJobsReturnsClaimedJob(t *testing.T) {
	app, store := newTestAPI()
	store.claimedJob = &models.ScanJob{
		ID: "job-uuid", Attempt: 2,
		Spec: models.ScanJobSpec{Profile: "quick", Targets: []string{"8.8.8.8"}, Ports: []int{443}},
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/agents/jobs", nil)
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobs(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	var got models.AgentJobsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Jobs) != 1 || got.Jobs[0].ID != "job-uuid" || got.Jobs[0].Attempt != 2 {
		t.Fatalf("unexpected claimed jobs: %+v", got.Jobs)
	}
}

func TestHandleJobStartPassesAttemptToStorage(t *testing.T) {
	app, store := newTestAPI()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/jobs/job-uuid/start", strings.NewReader(`{"attempt":3}`))
	req.SetPathValue("jobID", "job-uuid")
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobStart(response, req)
	if response.Code != http.StatusOK || store.startedAttempt != 3 {
		t.Fatalf("status=%d attempt=%d body=%s", response.Code, store.startedAttempt, response.Body.String())
	}
}

func TestHandleJobCompleteRequiresAndPersistsAttempt(t *testing.T) {
	app, store := newTestAPI()
	body := `{"job_id":"job-uuid","job_attempt":2,"agent_id":"agent-uuid","timestamp":"2026-12-11T12:00:00Z","results":[]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/jobs/job-uuid/complete", strings.NewReader(body))
	req.SetPathValue("jobID", "job-uuid")
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobComplete(response, req)
	if response.Code != http.StatusAccepted || store.completedAttempt != 2 {
		t.Fatalf("status=%d attempt=%d body=%s", response.Code, store.completedAttempt, response.Body.String())
	}
}

func TestHandleJobFailRequiresAndPersistsAttempt(t *testing.T) {
	app, store := newTestAPI()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/jobs/job-uuid/fail", strings.NewReader(`{"attempt":4,"error":"checker failed"}`))
	req.SetPathValue("jobID", "job-uuid")
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobFail(response, req)
	if response.Code != http.StatusOK || store.failedAttempt != 4 || store.failedReason != "checker failed" {
		t.Fatalf("status=%d attempt=%d reason=%q body=%s", response.Code, store.failedAttempt, store.failedReason, response.Body.String())
	}
}

func TestConvertToReportPreservesNetworkTimestampAndCountsAnomalies(t *testing.T) {
	checkedAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	payload := models.ReportPayload{
		Timestamp:    checkedAt,
		DurationMs:   1250,
		TargetsCount: 4,
		Results: []models.ProbeResult{
			{IP: "203.0.113.1", Port: 443, IsAlive: true},
			{IP: "203.0.113.2", Port: 443, IsAlive: false},
			{IP: "203.0.113.3", Port: 443, IsAlive: true, Throttle: models.ThrottleAnalysis{IsThrottled: true}},
			{IP: "203.0.113.4", Port: 443, IsAlive: true, DPI: models.DPIAnalysis{SNIBehaviorDiff: true}},
		},
	}
	got := convertToReport(payload)
	if got.Metadata.Timestamp != checkedAt.Format(time.RFC3339) {
		t.Fatalf("timestamp = %q, want %q", got.Metadata.Timestamp, checkedAt.Format(time.RFC3339))
	}
	if got.Metadata.Targets != 4 || got.Metadata.Anomalies != 3 || got.Metadata.DurationMs != 1250 {
		t.Fatalf("unexpected report metadata: %+v", got.Metadata)
	}
}

func TestDecodeJSONRejectsTrailingValuesAndUnknownFields(t *testing.T) {
	app, _ := newTestAPI()
	for _, body := range []string{
		`{"enrollment_token":"valid-enrollment"} {}`,
		`{"enrollment_token":"valid-enrollment","unexpected":true}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/enroll", strings.NewReader(body))
		response := httptest.NewRecorder()
		app.handleEnroll(response, req)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("body %q: status = %d, want bad request", body, response.Code)
		}
	}
}

func TestHandleReportStorageErrorDoesNotReturnAccepted(t *testing.T) {
	app, store := newTestAPI()
	store.report = nil
	broken := &failingRegistryStore{fakeRegistryStore: store}
	app.store = broken
	req := httptest.NewRequest(http.MethodPost, "/api/v1/report", strings.NewReader(`{"results":[]}`))
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleReport(response, req)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want internal server error", response.Code)
	}
}

type failingRegistryStore struct{ *fakeRegistryStore }

func (f *failingRegistryStore) SaveReport(*models.Report, *models.SourceInfo) error {
	return errors.New("database unavailable")
}

func TestConvertToReportLeavesUnknownClientTimestampEmpty(t *testing.T) {
	got := convertToReport(models.ReportPayload{Results: []models.ProbeResult{{IP: "8.8.8.8", Port: 443}}})
	if got.Metadata.Timestamp != "" {
		t.Fatalf("missing client timestamp must remain empty, got %q", got.Metadata.Timestamp)
	}
}

func TestHandleJobCompleteMapsInvalidResultsToUnprocessableEntity(t *testing.T) {
	app, store := newTestAPI()
	store.jobErr = db.ErrScanJobInvalidResult
	body := `{"job_id":"job-uuid","job_attempt":1,"timestamp":"2026-12-11T12:00:00Z","results":[]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/jobs/job-uuid/complete", strings.NewReader(body))
	req.SetPathValue("jobID", "job-uuid")
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobComplete(response, req)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusUnprocessableEntity, response.Body.String())
	}
}

func TestSourceFromPayloadPreservesNetworkObservationTime(t *testing.T) {
	observedAt := time.Date(2026, 12, 11, 12, 34, 56, 123000000, time.UTC)
	payload := models.ReportPayload{
		SourceIP:                "203.0.113.10",
		SourceASN:               64500,
		SourceASNOrg:            "Example Transit",
		SourceProviderLabel:     "Example ISP",
		SourceNetworkObservedAt: observedAt,
	}
	got := sourceFromPayload("agent-uuid", payload)
	if got.AgentID != "agent-uuid" || got.IP != payload.SourceIP || got.ASN != payload.SourceASN ||
		got.ProviderLabel != payload.SourceProviderLabel || !got.ObservedAt.Equal(observedAt) {
		t.Fatalf("source snapshot = %+v", got)
	}
}

func TestHandleJobCompletePersistsRunConfigAndIgnoresUnknownFields(t *testing.T) {
	app, store := newTestAPI()
	body := `{"job_id":"job-uuid","job_attempt":1,"agent_id":"agent-uuid","timestamp":"2026-12-11T12:00:00Z","future_field":{"x":1},` +
		`"run_config":{"timeout":"3s","workers":"20","control_domain":"example.com"},"results":[]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/jobs/job-uuid/complete", strings.NewReader(body))
	req.SetPathValue("jobID", "job-uuid")
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobComplete(response, req)
	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body=%s", response.Code, response.Body.String())
	}
	if store.report == nil || store.report.Metadata.Config["timeout"] != "3s" || store.report.Metadata.Config["control_domain"] != "example.com" {
		t.Fatalf("run_config did not reach storage: %+v", store.report)
	}
}

func TestHandleJobCompleteWithoutRunConfigStillWorks(t *testing.T) {
	app, store := newTestAPI()
	body := `{"job_id":"job-uuid","job_attempt":1,"agent_id":"agent-uuid","timestamp":"2026-12-11T12:00:00Z","results":[]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents/jobs/job-uuid/complete", strings.NewReader(body))
	req.SetPathValue("jobID", "job-uuid")
	req.Header.Set("Authorization", "Bearer valid-agent-token")
	response := httptest.NewRecorder()
	app.handleJobComplete(response, req)
	if response.Code != http.StatusAccepted || store.report == nil || len(store.report.Metadata.Config) != 0 {
		t.Fatalf("report from an agent without run_config: status=%d report=%+v", response.Code, store.report)
	}
}

func TestHandleReportsRejectInvalidRunConfig(t *testing.T) {
	// A NUL byte cannot be stored in JSONB; it must be refused before the transaction.
	invalid := `"run_config":{"timeout":"3\u0000s"}`
	for name, call := range map[string]func(*api, http.ResponseWriter, *http.Request){
		"complete": func(a *api, w http.ResponseWriter, r *http.Request) {
			r.SetPathValue("jobID", "job-uuid")
			a.handleJobComplete(w, r)
		},
		"report": func(a *api, w http.ResponseWriter, r *http.Request) { a.handleReport(w, r) },
	} {
		app, store := newTestAPI()
		body := `{"job_id":"job-uuid","job_attempt":1,"agent_id":"agent-uuid",` + invalid + `,"results":[]}`
		path := "/api/v1/report"
		if name == "complete" {
			path = "/api/v1/agents/jobs/job-uuid/complete"
		}
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer valid-agent-token")
		response := httptest.NewRecorder()
		call(app, response, req)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "invalid_run_config") {
			t.Errorf("%s: status=%d body=%s", name, response.Code, response.Body.String())
		}
		if store.report != nil {
			t.Errorf("%s: report with invalid run_config was persisted", name)
		}
	}
}

func TestLoadServerConfigBulkTargetSourceValidation(t *testing.T) {
	tests := []struct {
		name    string
		config  string
		wantErr string
	}{
		{
			name: "target list and target file are mutually exclusive",
			config: `database:
  url: postgres://localhost/checkrkn
job_scheduler:
  enabled: true
  target_list: research
  target_file: ips.txt
`,
			wantErr: "mutually exclusive",
		},
		{
			name: "bulk target list cannot be used for DNS jobs",
			config: `database:
  url: postgres://localhost/checkrkn
job_scheduler:
  enabled: true
  kind: dns
  target_list: research
`,
			wantErr: "cannot be used with kind=dns",
		},
		{
			name: "bulk target list is accepted without default target file",
			config: `database:
  url: postgres://localhost/checkrkn
job_scheduler:
  enabled: true
  target_list: research
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tt.config), 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadServerConfig(path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("loadServerConfig error = %v, want substring %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Scheduler.TargetList != "research" || cfg.Scheduler.TargetFile != "" {
				t.Fatalf("unexpected bulk target source config: list=%q file=%q",
					cfg.Scheduler.TargetList, cfg.Scheduler.TargetFile)
			}
		})
	}
}
