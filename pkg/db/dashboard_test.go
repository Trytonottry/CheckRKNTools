package db

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

func TestGrafanaQueriesRun(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	data, err := os.ReadFile("../../deploy/grafana/dashboards/checkrkn.json")
	if err != nil {
		t.Fatal(err)
	}
	var dashboard struct {
		Panels []struct {
			Title   string
			Targets []struct{ RawSQL string }
		}
	}
	if err := json.Unmarshal(data, &dashboard); err != nil {
		t.Fatal(err)
	}
	filter := regexp.MustCompile(`\$__timeFilter\(([^)]*)\)`)
	for _, panel := range dashboard.Panels {
		for _, target := range panel.Targets {
			query := filter.ReplaceAllString(target.RawSQL, "$1 > NOW() - INTERVAL '1 day'")
			if _, err := store.pool.Exec(context.Background(), query); err != nil {
				t.Errorf("%s: %v", panel.Title, err)
			}
		}
	}
}
