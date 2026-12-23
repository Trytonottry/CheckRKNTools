package db

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func newReliabilityTestStore(t *testing.T) *TSDBStore {
	t.Helper()
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

func newReliabilityTestAgent(t *testing.T, store *TSDBStore, suffix string) string {
	t.Helper()
	ctx := context.Background()
	name := "job-reliability-" + suffix + "-" + time.Now().UTC().Format("150405.000000000")
	enrollment, err := store.CreateEnrollmentToken(ctx, name, "integration-test", time.Hour)
	if err != nil {
		t.Fatalf("create enrollment token: %v", err)
	}
	agentToken, err := newSecret("agt")
	if err != nil {
		t.Fatalf("generate agent token: %v", err)
	}
	requestID, err := newUUID()
	if err != nil {
		t.Fatalf("generate request ID: %v", err)
	}
	credential, err := store.RedeemEnrollmentToken(ctx, enrollment.Token, requestID, agentToken, models.AgentMetadata{
		Host: "reliability-test", OS: "linux", Arch: "amd64", Version: "test",
	})
	if err != nil {
		t.Fatalf("redeem enrollment token: %v", err)
	}
	t.Cleanup(func() {
		_, _ = store.pool.Exec(context.Background(), "DELETE FROM scan_jobs WHERE target_agent_id = $1 OR assigned_agent_id = $1", credential.AgentID)
		_, _ = store.pool.Exec(context.Background(), "DELETE FROM scans WHERE agent_id = $1", credential.AgentID)
		_, _ = store.pool.Exec(context.Background(), "DELETE FROM agents WHERE id = $1", credential.AgentID)
	})
	return credential.AgentID
}

func reliabilityTestSpec() models.ScanJobSpec {
	return models.ScanJobSpec{
		Profile:    "quick",
		Targets:    []string{"1.1.1.1"},
		Ports:      []int{443},
		Timeout:    "2s",
		Workers:    1,
		RunTimeout: "5m",
	}
}

func createReliabilityTestJob(t *testing.T, store *TSDBStore, targetAgentID string) string {
	t.Helper()
	// Stage 3 allowlist: seed permission for the test target, then remove it
	// so the rule does not leak into other tests (allowlist is global).
	rule, err := store.CreateScanTargetRule(context.Background(), ScanTargetRule{
		Kind: "ip", Value: "1.1.1.1", Action: "allow", ListName: "reliability-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = store.DeleteScanTargetRule(context.Background(), rule.ID)
	})
	id, created, err := store.CreateScanJob(context.Background(), reliabilityTestSpec(), targetAgentID, "", "integration-test")
	if err != nil {
		t.Fatalf("create scan job: %v", err)
	}
	if !created {
		t.Fatal("scan job was not created")
	}
	return id
}

func reliabilityTestReport() *models.Report {
	return &models.Report{Results: []models.ProbeResult{
		{IP: "1.1.1.1", Port: 443, IsAlive: true, TotalMs: 12.5},
	}}
}

func TestCompleteScanJobIsIdempotent(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "duplicate")
	jobID := createReliabilityTestJob(t, store, agentID)

	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || job == nil || job.ID != jobID {
		t.Fatalf("claim job = %#v, error = %v", job, err)
	}
	if err := store.StartScanJob(ctx, jobID, agentID, job.Attempt); err != nil {
		t.Fatalf("start job: %v", err)
	}

	duplicate, err := store.CompleteScanJob(ctx, jobID, agentID, job.Attempt, reliabilityTestReport(), nil)
	if err != nil || duplicate {
		t.Fatalf("first completion = duplicate %v, error %v; want false, nil", duplicate, err)
	}
	duplicate, err = store.CompleteScanJob(ctx, jobID, agentID, job.Attempt, reliabilityTestReport(), nil)
	if err != nil || !duplicate {
		t.Fatalf("second completion = duplicate %v, error %v; want true, nil", duplicate, err)
	}

	var scans int
	if err := store.pool.QueryRow(ctx, "SELECT COUNT(*) FROM scans WHERE id = (SELECT scan_id FROM scan_jobs WHERE id = $1)", jobID).Scan(&scans); err != nil {
		t.Fatal(err)
	}
	if scans != 1 {
		t.Fatalf("persisted scans = %d, want exactly 1", scans)
	}
}

func TestExpiredLeaseCanBeReassignedAndFencesPreviousAttempt(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	firstAgent := newReliabilityTestAgent(t, store, "lease-a")
	secondAgent := newReliabilityTestAgent(t, store, "lease-b")
	jobID := createReliabilityTestJob(t, store, "")

	first, err := store.ClaimNextScanJob(ctx, firstAgent)
	if err != nil || first == nil || first.ID != jobID {
		t.Fatalf("first claim = %#v, error = %v", first, err)
	}
	if err := store.StartScanJob(ctx, jobID, firstAgent, first.Attempt); err != nil {
		t.Fatalf("start first attempt: %v", err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET lease_expires_at = NOW() - INTERVAL '1 second' WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}

	second, err := store.ClaimNextScanJob(ctx, secondAgent)
	if err != nil || second == nil || second.ID != jobID {
		t.Fatalf("reassigned claim = %#v, error = %v", second, err)
	}
	if second.Attempt != first.Attempt+1 {
		t.Fatalf("reassigned attempt = %d, want %d", second.Attempt, first.Attempt+1)
	}

	if _, err := store.CompleteScanJob(ctx, jobID, firstAgent, first.Attempt, reliabilityTestReport(), nil); !errors.Is(err, ErrScanJobNotAssigned) {
		t.Fatalf("stale completion error = %v, want ErrScanJobNotAssigned", err)
	}
	if err := store.StartScanJob(ctx, jobID, secondAgent, second.Attempt); err != nil {
		t.Fatalf("new attempt should remain valid: %v", err)
	}
}

func TestExpiredLeaseAtMaximumAttemptsFailsJob(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "exhausted")
	jobID := createReliabilityTestJob(t, store, agentID)
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET max_attempts = 1 WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}

	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || job == nil {
		t.Fatalf("claim job = %#v, error = %v", job, err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET lease_expires_at = NOW() - INTERVAL '1 second' WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}
	retry, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil {
		t.Fatalf("claim after exhausted lease: %v", err)
	}
	if retry != nil {
		t.Fatalf("got another attempt after max_attempts: %#v", retry)
	}

	var status string
	var assignedAgent *string
	var leaseExpiresAt *time.Time
	if err := store.pool.QueryRow(ctx, "SELECT status, assigned_agent_id::text, lease_expires_at FROM scan_jobs WHERE id = $1", jobID).Scan(&status, &assignedAgent, &leaseExpiresAt); err != nil {
		t.Fatal(err)
	}
	if status != "failed" {
		t.Fatalf("job status = %q, want failed", status)
	}
	if assignedAgent != nil || leaseExpiresAt != nil {
		t.Fatalf("failed job retained assignment/lease: agent=%v lease=%v", assignedAgent, leaseExpiresAt)
	}
}

func TestFailScanJobQueuesRetryAndIncrementsAttempt(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "retry")
	jobID := createReliabilityTestJob(t, store, agentID)

	first, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || first == nil {
		t.Fatalf("first claim = %#v, error = %v", first, err)
	}
	if err := store.FailScanJob(ctx, jobID, agentID, first.Attempt, "temporary scanner failure"); err != nil {
		t.Fatalf("fail first attempt: %v", err)
	}
	if _, err := store.pool.Exec(ctx, "UPDATE scan_jobs SET scheduled_for = NOW() WHERE id = $1", jobID); err != nil {
		t.Fatal(err)
	}

	second, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || second == nil {
		t.Fatalf("retry claim = %#v, error = %v", second, err)
	}
	if second.Attempt != first.Attempt+1 {
		t.Fatalf("retry attempt = %d, want %d", second.Attempt, first.Attempt+1)
	}
}

func TestRevokedAgentCannotClaimJobs(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "revoked")
	_ = createReliabilityTestJob(t, store, agentID)
	if err := store.RevokeAgent(ctx, agentID); err != nil {
		t.Fatalf("revoke agent: %v", err)
	}
	if job, err := store.ClaimNextScanJob(ctx, agentID); !errors.Is(err, ErrAgentNotFound) || job != nil {
		t.Fatalf("claim after revocation = %#v, %v; want nil, ErrAgentNotFound", job, err)
	}
}

func TestClaimScanJobCanRetryAfterCancelledDatabaseRequest(t *testing.T) {
	store := newReliabilityTestStore(t)
	agentID := newReliabilityTestAgent(t, store, "cancelled-context")
	jobID := createReliabilityTestJob(t, store, agentID)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.ClaimNextScanJob(cancelled, agentID); err == nil {
		t.Fatal("claim with cancelled context unexpectedly succeeded")
	}

	job, err := store.ClaimNextScanJob(context.Background(), agentID)
	if err != nil || job == nil || job.ID != jobID {
		t.Fatalf("claim retry = %#v, error = %v", job, err)
	}
}

// TestAgentCapabilitiesPersistAndStillClaimTCPTLS verifies that capabilities
// advertised during enrollment/heartbeat are stored and that an agent that
// declares tcp_tls still receives tcp_tls jobs. Unknown kinds are dropped at
// write time, so only supported kinds can ever be leased.
func TestAgentCapabilitiesPersistAndStillClaimTCPTLS(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "capabilities")

	// Advertise capabilities via heartbeat; unknown kinds must be dropped.
	err := store.RecordAgentHeartbeat(ctx, agentID, models.AgentHeartbeat{
		Metadata: models.AgentMetadata{
			Host: "cap-test", OS: "linux", Arch: "amd64", Version: "test",
			Capabilities: []string{"tcp_tls", "TCP_TLS", "dns", "bogus"},
		},
	})
	if err != nil {
		t.Fatalf("record heartbeat with capabilities: %v", err)
	}

	var stored string
	if err := store.pool.QueryRow(ctx,
		`SELECT capabilities::text FROM agents WHERE id = $1`, agentID).Scan(&stored); err != nil {
		t.Fatalf("read stored capabilities: %v", err)
	}
	var kinds []string
	if err := json.Unmarshal([]byte(stored), &kinds); err != nil {
		t.Fatalf("stored capabilities are not a JSON array: %v (%s)", err, stored)
	}
	// tcp_tls and dns are implemented; the dedupe keeps one tcp_tls entry and
	// bogus is dropped.
	want := map[string]bool{models.ProbeKindTCPTLS: true, models.ProbeKindDNS: true}
	if len(kinds) != len(want) {
		t.Fatalf("stored capabilities = %v, want %v", kinds, want)
	}
	for _, kind := range kinds {
		if !want[kind] {
			t.Fatalf("stored capabilities = %v, want %v", kinds, want)
		}
	}

	// A tcp_tls job must still be leased to this agent.
	jobID := createReliabilityTestJob(t, store, agentID)
	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || job == nil || job.ID != jobID {
		t.Fatalf("claim with capabilities = %#v, error = %v", job, err)
	}
}

// TestClaimNextScanJobSkipsUnsupportedProbeKind verifies that an agent only
// receives jobs matching its advertised capabilities, even when an older
// queued job of another kind is ahead of a supported job. "dns" was unknown
// when this test was written; now that both builds know it, use a genuinely
// unknown kind for the unsupported job.
func TestClaimNextScanJobSkipsUnsupportedProbeKind(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "unsupported-kind")

	if err := store.RecordAgentHeartbeat(ctx, agentID, models.AgentHeartbeat{
		Metadata: models.AgentMetadata{
			Host: "cap-test", OS: "linux", Arch: "amd64", Version: "test",
			Capabilities: []string{models.ProbeKindTCPTLS},
		},
	}); err != nil {
		t.Fatalf("record heartbeat: %v", err)
	}

	unsupportedID := createReliabilityTestJob(t, store, "")
	if _, err := store.pool.Exec(ctx,
		`UPDATE scan_jobs SET spec = jsonb_set(spec, '{kind}', '"bogus_probe"'::jsonb) WHERE id = $1`,
		unsupportedID); err != nil {
		t.Fatalf("mark first job as unsupported kind: %v", err)
	}
	supportedID := createReliabilityTestJob(t, store, "")

	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil {
		t.Fatalf("claim supported job: %v", err)
	}
	if job == nil {
		t.Fatal("claim returned no job; expected supported tcp_tls job")
	}
	if job.ID != supportedID {
		t.Fatalf("claimed job %s, want supported job %s (unsupported job %s must remain queued)", job.ID, supportedID, unsupportedID)
	}

	var unsupportedStatus string
	if err := store.pool.QueryRow(ctx,
		`SELECT status FROM scan_jobs WHERE id = $1`, unsupportedID).Scan(&unsupportedStatus); err != nil {
		t.Fatalf("read unsupported job status: %v", err)
	}
	if unsupportedStatus != "queued" {
		t.Fatalf("unsupported job status = %q, want queued", unsupportedStatus)
	}
}

// An omitted or empty capabilities list is treated as "no capability update",
// not as a request to erase previously advertised capabilities. This keeps
// older agents (which omit the field) from accidentally downgrading registry
// state after a newer agent version has advertised its capabilities.
func TestHeartbeatWithEmptyCapabilitiesPreservesStoredCapabilities(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "empty-capabilities")

	if _, err := store.pool.Exec(ctx,
		`UPDATE agents SET capabilities = '["tcp_tls"]'::jsonb WHERE id = $1`, agentID); err != nil {
		t.Fatalf("seed capabilities: %v", err)
	}
	if err := store.RecordAgentHeartbeat(ctx, agentID, models.AgentHeartbeat{
		Metadata: models.AgentMetadata{
			Host: "cap-test", OS: "linux", Arch: "amd64", Version: "test",
			Capabilities: []string{},
		},
	}); err != nil {
		t.Fatalf("record empty-capabilities heartbeat: %v", err)
	}

	var stored string
	if err := store.pool.QueryRow(ctx,
		`SELECT capabilities::text FROM agents WHERE id = $1`, agentID).Scan(&stored); err != nil {
		t.Fatalf("read stored capabilities: %v", err)
	}
	var kinds []string
	if err := json.Unmarshal([]byte(stored), &kinds); err != nil {
		t.Fatalf("decode stored capabilities %q: %v", stored, err)
	}
	if len(kinds) != 1 || kinds[0] != models.ProbeKindTCPTLS {
		t.Fatalf("stored capabilities = %v, want [tcp_tls]", kinds)
	}
}

func TestStartScanJobCancelsWhenTargetAuthorizationWasRevoked(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "revoked-target")
	rule, err := store.CreateScanTargetRule(ctx, ScanTargetRule{
		Kind: "ip", Value: "1.1.1.1", Action: "allow", ListName: "start-authorization-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.DeleteScanTargetRule(ctx, rule.ID) })

	jobID, created, err := store.CreateScanJob(ctx, reliabilityTestSpec(), agentID, "", "integration-test")
	if err != nil || !created {
		t.Fatalf("create authorized job: created=%v err=%v", created, err)
	}
	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || job == nil || job.ID != jobID {
		t.Fatalf("claim job = %#v, error = %v", job, err)
	}
	if err := store.DeleteScanTargetRule(ctx, rule.ID); err != nil {
		t.Fatal(err)
	}

	if err := store.StartScanJob(ctx, jobID, agentID, job.Attempt); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("start after authorization revocation = %v, want ErrScanTargetDenied", err)
	}
	var status, failureReason string
	var assignedAgent *string
	if err := store.pool.QueryRow(ctx, `
		SELECT status, failure_reason, assigned_agent_id::text
		FROM scan_jobs WHERE id = $1
	`, jobID).Scan(&status, &failureReason, &assignedAgent); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || failureReason != "target authorization revoked before start" || assignedAgent != nil {
		t.Fatalf("unauthorized job was not cancelled cleanly: status=%q reason=%q agent=%v",
			status, failureReason, assignedAgent)
	}
}

func TestStartScanJobCancelsWhenBulkTargetListIsDeactivated(t *testing.T) {
	store := newReliabilityTestStore(t)
	ctx := context.Background()
	agentID := newReliabilityTestAgent(t, store, "revoked-bulk-target")
	id, err := newUUID()
	if err != nil {
		t.Fatal(err)
	}
	listName := "start-bulk-authorization-" + id
	t.Cleanup(func() {
		_, _ = store.pool.Exec(context.Background(),
			"DELETE FROM scan_target_ip_lists WHERE list_name = $1", listName)
	})
	if _, err := store.ImportScanTargetIPList(ctx, strings.NewReader("1.1.1.1\n"),
		ScanTargetIPListImportOptions{ListName: listName, ConfirmedBy: "integration-test"}); err != nil {
		t.Fatal(err)
	}

	jobID, created, err := store.CreateScanJob(ctx, reliabilityTestSpec(), agentID, "", "integration-test")
	if err != nil || !created {
		t.Fatalf("create bulk-authorized job: created=%v err=%v", created, err)
	}
	job, err := store.ClaimNextScanJob(ctx, agentID)
	if err != nil || job == nil || job.ID != jobID {
		t.Fatalf("claim bulk-authorized job = %#v, error = %v", job, err)
	}
	if err := store.DeactivateScanTargetIPList(ctx, listName); err != nil {
		t.Fatal(err)
	}

	if err := store.StartScanJob(ctx, jobID, agentID, job.Attempt); !errors.Is(err, ErrScanTargetDenied) {
		t.Fatalf("start after bulk list deactivation = %v, want ErrScanTargetDenied", err)
	}
	var status, failureReason string
	var assignedAgent *string
	if err := store.pool.QueryRow(ctx, `
		SELECT status, failure_reason, assigned_agent_id::text
		FROM scan_jobs WHERE id = $1
	`, jobID).Scan(&status, &failureReason, &assignedAgent); err != nil {
		t.Fatal(err)
	}
	if status != "cancelled" || failureReason != "target authorization revoked before start" || assignedAgent != nil {
		t.Fatalf("bulk-unauthorized job was not cancelled cleanly: status=%q reason=%q agent=%v",
			status, failureReason, assignedAgent)
	}
}
