package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"ip_checker/pkg/dataset"
	"ip_checker/pkg/db"
)

func refreshTestStore(t *testing.T) *db.TSDBStore {
	t.Helper()
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := db.NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

func fakeTargets(ids ...string) []dataset.SourceFileRef {
	var out []dataset.SourceFileRef
	for _, id := range ids {
		out = append(out, dataset.SourceFileRef{
			Source: dataset.Source{
				ID: id, Repo: "https://github.com/test/" + id,
				Commit: "deadbeef", License: "MIT",
			},
			File: dataset.SourceFile{Path: "list.txt"},
		})
	}
	return out
}

// TestRefreshDueDatasets verifies: per-source independence (one fetch fails,
// others still succeed), state rows recorded with success/failure, and that
// a second run inside the interval does not re-fetch (next_run_at honored).
func TestRefreshDueDatasets(t *testing.T) {
	store := refreshTestStore(t)
	ctx := context.Background()

	oldTargets := datasetRefreshTargets
	oldFetcher := datasetFetcher
	defer func() {
		datasetRefreshTargets = oldTargets
		datasetFetcher = oldFetcher
	}()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	targets := fakeTargets("test/ok-src-"+suffix, "test/fail-src-"+suffix)
	datasetRefreshTargets = func(cfg serverConfig) []dataset.SourceFileRef { return targets }

	fetchCalls := map[string]int{}
	datasetFetcher = func(client *http.Client, src dataset.Source, f dataset.SourceFile, at time.Time) (*dataset.ImportResult, error) {
		fetchCalls[src.ID]++
		if strings.HasPrefix(src.ID, "test/fail-src") {
			return nil, errors.New("simulated upstream failure")
		}
		return dataset.ImportSnapshot(strings.NewReader("203.0.113.10\n"), dataset.SnapshotMeta{
			SourceID: src.ID, SourceRepo: src.Repo, SourceCommit: src.Commit,
			SourcePath: f.Path, RetrievalTime: at.UTC().Format(time.RFC3339),
			License: src.License,
		})
	}

	cfg := serverConfig{}
	cfg.DatasetRefresh.Enabled = true
	cfg.DatasetRefresh.Interval = "1h"

	now := time.Now().UTC()
	if err := refreshDueDatasets(ctx, store, cfg, &http.Client{}, now); err != nil {
		t.Fatal(err)
	}
	if fetchCalls[targets[0].Source.ID] != 1 || fetchCalls[targets[1].Source.ID] != 1 {
		t.Fatalf("fetch calls = %v", fetchCalls)
	}

	states, err := store.ListDatasetRefreshStates(ctx, targets[0].Source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 {
		t.Fatalf("ok-src states = %+v", states)
	}
	ok := states[0]
	if ok.LastSuccessAt == nil || ok.LastSnapshotID == nil || ok.LastError != "" {
		t.Fatalf("ok-src state wrong: %+v", ok)
	}
	if ok.NextRunAt == nil || !ok.NextRunAt.After(now) {
		t.Fatalf("next_run_at not scheduled: %+v", ok.NextRunAt)
	}

	failStates, err := store.ListDatasetRefreshStates(ctx, targets[1].Source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(failStates) != 1 {
		t.Fatalf("fail-src states = %+v", failStates)
	}
	fs := failStates[0]
	if fs.LastSuccessAt != nil || fs.LastError == "" {
		t.Fatalf("fail-src state wrong: %+v", fs)
	}

	// Second run before next_run_at: no new fetches.
	if err := refreshDueDatasets(ctx, store, cfg, &http.Client{}, now.Add(30*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if fetchCalls[targets[0].Source.ID] != 1 || fetchCalls[targets[1].Source.ID] != 1 {
		t.Fatalf("due-check failed, fetch calls = %v", fetchCalls)
	}

	// After next_run_at: fetches happen again (idempotent import).
	if err := refreshDueDatasets(ctx, store, cfg, &http.Client{}, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if fetchCalls[targets[0].Source.ID] != 2 {
		t.Fatalf("expected re-fetch after interval, calls = %v", fetchCalls)
	}
}
