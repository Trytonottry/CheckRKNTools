package db

import (
	"context"
	"os"
	"testing"
	"time"

	"ip_checker/pkg/models"
)

func TestVantageComparisonAndStoredObservations(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	ctx := context.Background()
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	const ip = "198.51.100.77"
	samples := []struct {
		name, verdict, provider string
		asn                     uint64
	}{
		{name: "vantage-a", verdict: "OK", provider: "Provider A", asn: 64501},
		{name: "vantage-b", verdict: "SNI_BLOCK_SUSPECTED", provider: "Provider B", asn: 64502},
		{name: "vantage-c", verdict: "INDETERMINATE", provider: "Provider C", asn: 64503},
	}
	for _, sample := range samples {
		id, err := newUUID()
		if err != nil {
			t.Fatal(err)
		}
		hash := hashSecret(id)
		if _, err := store.pool.Exec(ctx, `INSERT INTO agents (id, name, token_hash) VALUES ($1, $2, $3)`,
			id, sample.name+"-"+id, hash[:]); err != nil {
			t.Fatal(err)
		}
		agentID := id
		t.Cleanup(func() {
			_, _ = store.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, agentID)
		})
		report := &models.Report{Results: []models.ProbeResult{{
			IP: ip, Port: 443, IsAlive: sample.verdict != "INDETERMINATE",
			Verdict: sample.verdict, MethodologyVersion: "test-v2",
			ErrorType: "TIMEOUT", DPI: models.DPIAnalysis{StdOutcome: "reset"},
		}}}
		source := &models.SourceInfo{AgentID: id, ProviderLabel: sample.provider, ASN: sample.asn}
		if err := store.SaveReport(report, source); err != nil {
			t.Fatal(err)
		}
	}

	diffs, err := store.CompareVantages(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range diffs {
		if d.IP == ip {
			if d.Vantages != 3 || d.OKVantages != 1 || d.SuspectedVantages != 1 ||
				d.IndeterminateVantages != 1 || d.QualityUnknownVantages != 3 || d.ConclusiveVantages != 2 ||
				d.AgreementVantages != 1 || d.DisagreementVantages != 1 ||
				d.AgreementRate != 50 || d.ProviderDiversity != 3 || d.ASNDiversity != 3 ||
				d.IndependenceHint != "multiple_providers_and_asns" || d.MethodologyVersion != "test-v2" ||
				d.MeasurementProfile != "legacy|timeout=legacy|workers=legacy|dpi=legacy|throttle=legacy|targetDomain=legacy|control_domain=legacy|throttle_samples=legacy|throttle_interval=legacy|repeat_max_attempts=1|repeat_interval=legacy|repeat_rate_limit=legacy" {
				t.Fatalf("unexpected cross-agent comparison: %+v", d)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("difference not reported: %+v", diffs)
	}
	var outcome string
	if err := store.pool.QueryRow(ctx,
		`SELECT observations->'dpi'->>'std_outcome' FROM results WHERE ip = $1 LIMIT 1`, ip).Scan(&outcome); err != nil {
		t.Fatal(err)
	}
	if outcome != "reset" {
		t.Fatalf("stored outcome = %q", outcome)
	}
}

func TestAgentPerformanceProfilesAggregateComparableV2Samples(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	ctx := context.Background()
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	const profileKey = "v1|linux/arm64|cpu=4|kind=tcp_tls|profile=quick|dpi=false|throttle=false|workers=4|timeout=3s|provider=isp|asn=64501"
	for i, rate := range []string{"10.000", "20.000", "30.000", "40.000", "50.000", "60.000"} {
		id, err := newUUID()
		if err != nil {
			t.Fatal(err)
		}
		hash := hashSecret(id)
		if _, err := store.pool.Exec(ctx, `INSERT INTO agents (id, name, token_hash) VALUES ($1, $2, $3)`,
			id, "performance-"+id, hash[:]); err != nil {
			t.Fatal(err)
		}
		agentID := id
		t.Cleanup(func() {
			_, _ = store.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, agentID)
		})
		if _, err := store.pool.Exec(ctx, `
			INSERT INTO agent_control_checks
				(agent_id, observed_at, client_observed_at, status, configured_endpoints, healthy_endpoints, observations)
			VALUES ($1, NOW(), NOW(), 'healthy', 1, 1, '[]'::jsonb)
		`, id); err != nil {
			t.Fatalf("insert healthy control sample %d: %v", i, err)
		}
		report := &models.Report{
			Metadata: models.ReportMetadata{
				Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
				Targets:   100, DurationMs: 1000,
				Config: map[string]string{
					"performance_sample_version":     "1",
					"performance_profile_key":        profileKey,
					"performance_targets_per_second": rate,
				},
			},
			Results: []models.ProbeResult{{
				IP: "198.51.100.90", Port: 443, Verdict: "OK",
				MethodologyVersion: "methodology-v2",
			}},
		}
		if err := store.SaveReport(report, &models.SourceInfo{AgentID: id}); err != nil {
			t.Fatalf("save sample %d: %v", i, err)
		}
	}

	profiles, err := store.AgentPerformanceProfiles(ctx, time.Now().UTC().Add(-time.Hour), 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range profiles {
		if profile.ProfileKey != profileKey {
			continue
		}
		if profile.Samples != 6 || profile.Agents != 6 {
			t.Fatalf("unexpected sample/agent counts: %+v", profile)
		}
		if profile.P50TargetsPerSec != 35 || profile.P95TargetsPerSec < 57 || profile.P95TargetsPerSec > 58 {
			t.Fatalf("unexpected throughput percentiles: %+v", profile)
		}
		return
	}
	t.Fatalf("performance profile %q not returned: %+v", profileKey, profiles)
}
