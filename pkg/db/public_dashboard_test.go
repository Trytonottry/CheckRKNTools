package db

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestPublicDashboardQueries(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := store.PublicOverview(ctx); err != nil {
		t.Fatalf("PublicOverview: %v", err)
	}
	if _, err := store.PublicTimeseries(ctx, time.Now().Add(-24*time.Hour), "1 hour"); err != nil {
		t.Fatalf("PublicTimeseries: %v", err)
	}
	if _, err := store.PublicVerdicts(ctx, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatalf("PublicVerdicts: %v", err)
	}
	if _, err := store.PublicProviders(ctx, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatalf("PublicProviders: %v", err)
	}
	if _, err := store.PublicProviderComparison(ctx, time.Now().Add(-24*time.Hour)); err != nil {
		t.Fatalf("PublicProviderComparison: %v", err)
	}
	if _, err := store.PublicDashboardMethodologyQuality(ctx, time.Now().Add(-24*time.Hour), time.Now(), ""); err != nil {
		t.Fatalf("PublicDashboardMethodologyQuality: %v", err)
	}
}

// TestPublicDashboardIncludesSingleAgentCohorts verifies that aggregate
// dashboard queries include measurements contributed by a single registered
// agent. It runs only against the dedicated TEST_DB_URL.
func TestPublicDashboardIncludesSingleAgentCohorts(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	fixtureTime := time.Now().UTC().Add(24 * time.Hour)
	provider := fmt.Sprintf("dashboard-privacy-test-%d", time.Now().UnixNano())
	agentIDs := make([]string, 0, 5)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = store.pool.Exec(cleanupCtx, `DELETE FROM scans WHERE source_provider_label = $1`, provider)
		for _, id := range agentIDs {
			_, _ = store.pool.Exec(cleanupCtx, `DELETE FROM agents WHERE id = $1`, id)
		}
	})

	insertMeasurement := func(verdict string, at time.Time) {
		t.Helper()
		id, err := newUUID()
		if err != nil {
			t.Fatal(err)
		}
		hash := hashSecret(id)
		if _, err := store.pool.Exec(ctx,
			`INSERT INTO agents (id, name, token_hash) VALUES ($1, $2, $3)`,
			id, "dashboard-privacy-"+id, hash[:]); err != nil {
			t.Fatal(err)
		}
		agentIDs = append(agentIDs, id)

		var scanID int64
		if err := store.pool.QueryRow(ctx, `
			INSERT INTO scans (time, agent_id, source_provider_label)
			VALUES ($1, $2, $3) RETURNING id
		`, at, id, provider).Scan(&scanID); err != nil {
			t.Fatal(err)
		}
		if _, err := store.pool.Exec(ctx, `
			INSERT INTO results (time, scan_id, ip, port, verdict)
			VALUES ($1, $2, '198.51.100.250', 443, $3)
		`, at, scanID, verdict); err != nil {
			t.Fatal(err)
		}
	}

	insertMeasurement("TEST_PUBLIC_SINGLE_AGENT", fixtureTime)
	insertMeasurement("TEST_PUBLIC_SECOND_SINGLE_AGENT", fixtureTime.Add(2*time.Hour))

	since := fixtureTime.Add(-time.Minute)
	buckets, err := store.PublicTimeseries(ctx, since, "1 hour")
	if err != nil {
		t.Fatalf("PublicTimeseries: %v", err)
	}
	if len(buckets) != 2 || buckets[0].Results != 1 || buckets[1].Results != 1 {
		t.Fatalf("expected both single-agent time buckets, got: %+v", buckets)
	}

	verdicts, err := store.PublicVerdicts(ctx, since)
	if err != nil {
		t.Fatalf("PublicVerdicts: %v", err)
	}
	if len(verdicts) != 2 || verdicts[0].Count != 1 || verdicts[1].Count != 1 {
		t.Fatalf("expected both single-agent verdict groups, got: %+v", verdicts)
	}
	providers, err := store.PublicProviders(ctx, since)
	if err != nil {
		t.Fatalf("PublicProviders: %v", err)
	}
	if len(providers) != 1 || providers[0].Scans != 2 {
		t.Fatalf("expected provider aggregate from single-agent cohorts, got: %+v", providers)
	}
	comparison, err := store.PublicProviderComparison(ctx, since)
	if err != nil {
		t.Fatalf("PublicProviderComparison: %v", err)
	}
	if len(comparison) != 2 || comparison[0].Agents != 1 || comparison[1].Agents != 1 {
		t.Fatalf("expected provider/verdict groups with one contributing agent, got: %+v", comparison)
	}
}
