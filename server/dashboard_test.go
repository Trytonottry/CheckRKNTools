package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ip_checker/pkg/db"
)

type dashboardTestStore struct {
	*fakeRegistryStore
	overview db.PublicDashboardOverview
}

func (s *dashboardTestStore) PublicOverview(context.Context) (db.PublicDashboardOverview, error) {
	return s.overview, nil
}

func (s *dashboardTestStore) PublicTimeseries(context.Context, time.Time, string) ([]db.PublicDashboardBucket, error) {
	return []db.PublicDashboardBucket{{Time: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), Results: 12, Anomalies: 2}}, nil
}

func (s *dashboardTestStore) PublicVerdicts(context.Context, time.Time) ([]db.PublicDashboardVerdict, error) {
	return []db.PublicDashboardVerdict{{Verdict: "OK", Count: 10}, {Verdict: "SNI_BLOCK_SUSPECTED", Count: 2}}, nil
}

func (s *dashboardTestStore) PublicProviders(context.Context, time.Time) ([]db.PublicDashboardProvider, error) {
	return []db.PublicDashboardProvider{{Provider: "Example ISP", Scans: 4}}, nil
}

func (s *dashboardTestStore) PublicProviderComparison(context.Context, time.Time) ([]db.PublicDashboardComparison, error) {
	return []db.PublicDashboardComparison{{Provider: "Example ISP", Verdict: "OK", Agents: 4, Measurements: 20, Share: 80}}, nil
}

func (s *dashboardTestStore) PublicDashboardAnalytics(context.Context, time.Time, time.Time, string, string) (db.PublicDashboardAnalytics, error) {
	return db.PublicDashboardAnalytics{
		Items:     []db.PublicDashboardBucket{{Time: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), Results: 12, Anomalies: 2}},
		Providers: []string{"Example ISP", "Other ISP"},
	}, nil
}

func (s *dashboardTestStore) PublicDashboardVerdictsFiltered(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardVerdict, error) {
	return []db.PublicDashboardVerdict{{Verdict: "OK", Count: 10}}, nil
}

func (s *dashboardTestStore) PublicDashboardProvidersFiltered(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardProvider, error) {
	return []db.PublicDashboardProvider{{Provider: "Example ISP", Scans: 4}}, nil
}

func (s *dashboardTestStore) PublicDashboardHeatmap(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardHeatmapCell, error) {
	return []db.PublicDashboardHeatmapCell{{Weekday: 1, Hour: 13, Results: 10, Anomalies: 2}}, nil
}

func (s *dashboardTestStore) PublicDashboardProviderAnomalies(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardProviderAnomalies, error) {
	return []db.PublicDashboardProviderAnomalies{{Provider: "Example ISP", Measurements: 100, Anomalies: 12, AnomalyRate: 12, TopVerdict: "SNI_BLOCK_SUSPECTED", TopVerdictCount: 8}}, nil
}

func (s *dashboardTestStore) PublicDashboardMethodologyQuality(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardMethodologyQuality, error) {
	return []db.PublicDashboardMethodologyQuality{
		{MethodologyVersion: "v2", Measurements: 100, Suspected: 10, NetworkErrors: 25, Indeterminate: 30, PotentiallyUnreliable: 5, PortClosed: 8,
			ControlHealthy: 7, ControlDegraded: 2, ControlUnavailable: 1, ControlUnknown: 0,
			RepeatedMeasurements: 40, RepeatStable: 30, RepeatUnstable: 5, RepeatIndeterminate: 5,
			CrossVantageGroups: 12, CrossVantageSamples: 36, CrossVantageAgreement: 20,
			CrossVantageDisagreement: 4, CrossVantageIndeterminate: 12, CrossVantageAgreementRate: 83.3},
	}, nil
}

func (s *dashboardTestStore) PublicDashboardComparisonFiltered(context.Context, time.Time, time.Time, string) ([]db.PublicDashboardComparison, error) {
	return []db.PublicDashboardComparison{{Provider: "Example ISP", Verdict: "OK", Agents: 4, Measurements: 20, Share: 80}}, nil
}

func newDashboardTestAPI() (*api, *dashboardTestStore) {
	store := &dashboardTestStore{
		fakeRegistryStore: &fakeRegistryStore{},
		overview: db.PublicDashboardOverview{
			ScansTotal: 100, ResultsTotal: 2500, ActiveAgents: 4,
			CompletedJobs24h: 12, Anomalies24h: 37,
			UpdatedAt: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
		},
	}
	return &api{store: store}, store
}

func TestPublicDashboardOverviewReturnsAggregateOnly(t *testing.T) {
	app, _ := newDashboardTestAPI()
	mux := http.NewServeMux()
	registerPublicDashboard(mux, app)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/overview", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if response.Header().Get("Cache-Control") == "" {
		t.Fatal("public response must define a cache policy")
	}
	var got db.PublicDashboardOverview
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ScansTotal != 100 || got.ResultsTotal != 2500 || got.ActiveAgents != 4 {
		t.Fatalf("unexpected aggregate response: %+v", got)
	}
	for _, forbidden := range []string{"agent_id", "hostname", "source_ip", "token"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatalf("public overview unexpectedly contains %q", forbidden)
		}
	}
}

func TestPublicDashboardRejectsUnsupportedRange(t *testing.T) {
	app, _ := newDashboardTestAPI()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/timeseries?range=all", nil)
	response := httptest.NewRecorder()
	app.handlePublicTimeseries(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestPublicDashboardTimeseriesAcceptsBoundedRange(t *testing.T) {
	app, _ := newDashboardTestAPI()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/timeseries?range=7d", nil)
	response := httptest.NewRecorder()
	app.handlePublicTimeseries(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var got struct {
		Range string                     `json:"range"`
		Items []db.PublicDashboardBucket `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Range != "7d" || len(got.Items) != 1 || got.Items[0].Results != 12 {
		t.Fatalf("unexpected timeseries response: %+v", got)
	}
}

func TestPublicDashboardServesEmbeddedIndex(t *testing.T) {
	app, _ := newDashboardTestAPI()
	mux := http.NewServeMux()
	registerPublicDashboard(mux, app)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "CheckRKNTools") {
		t.Fatal("embedded dashboard index was not served")
	}
}

func TestPublicDashboardSecurityHeaders(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	response := httptest.NewRecorder()
	securityHeaders(mux).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))

	want := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "strict-origin-when-cross-origin",
		"Permissions-Policy":      "camera=(), microphone=(), geolocation=()",
		"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'",
	}
	for header, expected := range want {
		if got := response.Header().Get(header); got != expected {
			t.Errorf("%s = %q, want %q", header, got, expected)
		}
	}
}

func TestPublicDashboardProviderComparisonReturnsAggregatesOnly(t *testing.T) {
	app, _ := newDashboardTestAPI()
	response := httptest.NewRecorder()
	app.handlePublicProviderComparison(response, httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/comparison?range=7d", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	for _, forbidden := range []string{"agent_id", "hostname", "source_ip", "target_ip", "192.0.2.1"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("public comparison unexpectedly contains %q", forbidden)
		}
	}
	var got struct {
		Items []db.PublicDashboardComparison `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Agents != 4 || got.Items[0].Share != 80 {
		t.Fatalf("unexpected comparison response: %+v", got)
	}
}

func TestPublicDashboardAnalyticsAcceptsDateAndProviderFilters(t *testing.T) {
	app, _ := newDashboardTestAPI()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/analytics?from=2026-12-01&to=2026-12-22&bucket=6+hours&provider=Example+ISP", nil)
	response := httptest.NewRecorder()
	app.handlePublicAnalytics(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var got db.PublicDashboardAnalytics
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Results != 12 || len(got.Providers) != 2 {
		t.Fatalf("unexpected analytics response: %+v", got)
	}
}

func TestPublicDashboardAnalyticsAcceptsRFC3339Timestamps(t *testing.T) {
	app, _ := newDashboardTestAPI()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/analytics?from=2026-12-22T00:00:00Z&to=2026-12-22T12:00:00Z&bucket=1+hour", nil)
	response := httptest.NewRecorder()
	app.handlePublicAnalytics(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestPublicDashboardAnalyticsRejectsInvalidOrUnboundedFilters(t *testing.T) {
	cases := []string{
		"from=2026-12-22&to=2026-12-01",
		"from=2025-01-01&to=2026-12-22",
		"from=2026-12-01&to=2026-12-22&bucket=1+minute",
		"from=2026-01-01&to=2026-12-31&bucket=15+minutes",
		"from=not-a-date&to=2026-12-22",
	}
	for _, query := range cases {
		t.Run(query, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/analytics?"+query, nil)
			response := httptest.NewRecorder()
			app, _ := newDashboardTestAPI()
			app.handlePublicAnalytics(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, http.StatusBadRequest, response.Body.String())
			}
		})
	}
}

func TestPublicDashboardHeatmapReturnsAggregateCells(t *testing.T) {
	app, _ := newDashboardTestAPI()
	response := httptest.NewRecorder()
	app.handlePublicAnalyticsHeatmap(response, httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/analytics/heatmap?from=2026-12-01&to=2026-12-22&bucket=1+day", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	for _, forbidden := range []string{"agent_id", "hostname", "target_ip"} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Fatalf("heatmap unexpectedly contains %q", forbidden)
		}
	}
}

func TestPublicDashboardProviderAnomaliesReturnsAggregateMetrics(t *testing.T) {
	app, _ := newDashboardTestAPI()
	response := httptest.NewRecorder()
	app.handlePublicAnalyticsProviderAnomalies(response, httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/analytics/provider-anomalies?from=2026-12-01&to=2026-12-22&bucket=1+day", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var got struct {
		Items []db.PublicDashboardProviderAnomalies `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Anomalies != 12 || got.Items[0].AnomalyRate != 12 {
		t.Fatalf("unexpected provider anomaly response: %+v", got)
	}
}

func TestPublicDashboardMethodologyQualitySeparatesVersions(t *testing.T) {
	app, _ := newDashboardTestAPI()
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/public/dashboard/analytics/methodology-quality?from=2026-12-01&to=2026-12-22&bucket=1+day&provider=Example+ISP", nil)
	app.handlePublicAnalyticsMethodologyQuality(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var got struct {
		Items []db.PublicDashboardMethodologyQuality `json:"items"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].MethodologyVersion != "v2" ||
		got.Items[0].Suspected != 10 || got.Items[0].NetworkErrors != 25 ||
		got.Items[0].Indeterminate != 30 || got.Items[0].PotentiallyUnreliable != 5 ||
		got.Items[0].ControlDegraded != 2 || got.Items[0].RepeatedMeasurements != 40 ||
		got.Items[0].RepeatUnstable != 5 || got.Items[0].CrossVantageAgreement != 20 ||
		got.Items[0].CrossVantageDisagreement != 4 {
		t.Fatalf("unexpected methodology quality response: %+v", got)
	}
}
