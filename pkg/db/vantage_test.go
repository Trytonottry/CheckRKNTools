package db

import (
	"context"
	"os"
	"testing"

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
	for name, verdict := range map[string]string{"vantage-a": "OK", "vantage-b": "SNI_BLOCK_SUSPECTED"} {
		id, err := newUUID()
		if err != nil {
			t.Fatal(err)
		}
		hash := hashSecret(id)
		if _, err := store.pool.Exec(ctx, `INSERT INTO agents (id, name, token_hash) VALUES ($1, $2, $3)`,
			id, name+"-"+id, hash[:]); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			// Runs before store.Close: cleanups are last in, first out.
			_, _ = store.pool.Exec(context.Background(), `DELETE FROM agents WHERE id = $1`, id)
		})
		report := &models.Report{Results: []models.ProbeResult{{
			IP: ip, Port: 443, IsAlive: true, Verdict: verdict, MethodologyVersion: "test",
			DPI: models.DPIAnalysis{StdOutcome: "reset"},
		}}}
		if err := store.SaveReport(report, &models.SourceInfo{AgentID: id}); err != nil {
			t.Fatal(err)
		}
	}

	diffs, err := store.CompareVantages(ctx, 500)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range diffs {
		if d.IP == ip && d.Vantages == 2 && d.OKVantages == 1 {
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
