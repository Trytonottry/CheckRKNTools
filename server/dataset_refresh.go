package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"ip_checker/pkg/dataset"
	"ip_checker/pkg/db"
)

const datasetRefreshTick = time.Minute

// datasetRefreshTargets expands the configured source filter into concrete
// (source, file) pairs to refresh. Empty filter means all verified sources.
// It is a variable so tests can inject fake targets.
var datasetRefreshTargets = func(cfg serverConfig) []dataset.SourceFileRef {
	var out []dataset.SourceFileRef
	for _, src := range dataset.VerifiedSources() {
		if len(cfg.DatasetRefresh.Sources) > 0 && !contains(cfg.DatasetRefresh.Sources, src.ID) {
			continue
		}
		for _, f := range src.Files {
			out = append(out, dataset.SourceFileRef{Source: src, File: f})
		}
	}
	return out
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// runDatasetRefresh periodically re-imports registered dataset sources whose
// next_run_at is due (or unset). Each (source, file) is refreshed
// independently: one failure never blocks the others, and a failed refresh
// keeps the previously stored snapshot as last_snapshot_id.
func runDatasetRefresh(ctx context.Context, store *db.TSDBStore, cfg serverConfig) {
	// interval validity is enforced by loadServerConfig; refreshDueDatasets
	// re-parses it each tick.
	ticker := time.NewTicker(datasetRefreshTick)
	defer ticker.Stop()
	client := &http.Client{Timeout: 120 * time.Second}

	for {
		if err := refreshDueDatasets(ctx, store, cfg, client, time.Now().UTC()); err != nil && ctx.Err() == nil {
			log.Printf("dataset refresh: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// datasetFetcher fetches and imports one source file. It is a variable so
// tests can substitute a stub without network access.
var datasetFetcher = func(client *http.Client, src dataset.Source, f dataset.SourceFile, at time.Time) (*dataset.ImportResult, error) {
	return dataset.FetchSourceFile(client, src, f, at)
}

func refreshDueDatasets(ctx context.Context, store *db.TSDBStore, cfg serverConfig, client *http.Client, now time.Time) error {
	interval, err := datasetRefreshInterval(cfg)
	if err != nil {
		return err
	}
	targets := datasetRefreshTargets(cfg)
	if len(targets) == 0 {
		return nil
	}
	states, err := store.ListDatasetRefreshStates(ctx, "")
	if err != nil {
		return fmt.Errorf("list refresh states: %w", err)
	}
	stateByKey := map[string]db.DatasetRefreshState{}
	for _, st := range states {
		stateByKey[st.SourceID+"/"+st.SourcePath] = st
	}

	nextRun := now.Add(interval)
	for _, t := range targets {
		key := t.Source.ID + "/" + t.File.Path
		st, tracked := stateByKey[key]
		if tracked && st.NextRunAt != nil && st.NextRunAt.After(now) {
			continue // not due yet
		}
		if err := refreshOneDataset(ctx, store, client, t, nextRun); err != nil {
			log.Printf("dataset refresh %s: %v", key, err)
		}
	}
	return nil
}

func refreshOneDataset(ctx context.Context, store *db.TSDBStore, client *http.Client, t dataset.SourceFileRef, nextRun time.Time) error {
	sourceID, path := t.Source.ID, t.File.Path
	result, err := datasetFetcher(client, t.Source, t.File, time.Now())
	if err != nil {
		return store.RecordDatasetRefreshAttempt(ctx, sourceID, path, nil, false, err.Error(), &nextRun)
	}
	snap, _, err := store.ImportDatasetSnapshot(ctx, result)
	if err != nil {
		return store.RecordDatasetRefreshAttempt(ctx, sourceID, path, nil, false, err.Error(), &nextRun)
	}
	if err := store.RecordDatasetRefreshAttempt(ctx, sourceID, path, &snap.ID, true, "", &nextRun); err != nil {
		return fmt.Errorf("record refresh success: %w", err)
	}
	log.Printf("dataset refresh %s/%s: snapshot %d (%d records, %d errors)",
		sourceID, path, snap.ID, snap.RecordCount, snap.ErrorCount)
	return nil
}
