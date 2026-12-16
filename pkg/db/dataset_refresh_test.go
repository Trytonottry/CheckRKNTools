package db

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// ImportSnapshotForTest imports a tiny snapshot and returns its DB id.
func ImportSnapshotForTest(t *testing.T, store *TSDBStore, sourceID, body string) (int64, error) {
	t.Helper()
	result := makeDatasetResult(t, sourceID, body)
	snap, _, err := store.ImportDatasetSnapshot(context.Background(), result)
	if err != nil {
		return 0, err
	}
	return snap.ID, nil
}

func TestDatasetRefreshStateRoundTrip(t *testing.T) {
	url := os.Getenv("TEST_DB_URL")
	if url == "" {
		t.Skip("TEST_DB_URL is not set")
	}
	store, err := NewTSDBStore(url)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()

	source := fmt.Sprintf("test/refresh-%d", time.Now().UnixNano())
	path := "list.txt"

	// Failure first: no success recorded, error stored, next run set.
	next := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	if err := store.RecordDatasetRefreshAttempt(ctx, source, path, nil, false, "fetch failed", &next); err != nil {
		t.Fatal(err)
	}
	states, err := store.ListDatasetRefreshStates(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 {
		t.Fatalf("states = %+v", states)
	}
	st := states[0]
	if st.LastSuccessAt != nil || st.LastSnapshotID != nil {
		t.Fatalf("failure should not set success fields: %+v", st)
	}
	if st.LastError != "fetch failed" {
		t.Fatalf("last_error = %q", st.LastError)
	}
	if st.NextRunAt == nil || !st.NextRunAt.Equal(next) {
		t.Fatalf("next_run_at = %v, want %v", st.NextRunAt, next)
	}

	// Success preserves next_run and clears error; snapshot id recorded.
	// Use a real snapshot id (FK constraint).
	res, err := ImportSnapshotForTest(t, store, source+"/snap", "203.0.113.10\n")
	if err != nil {
		t.Fatal(err)
	}
	snapID := res
	if err := store.RecordDatasetRefreshAttempt(ctx, source, path, &snapID, true, "", &next); err != nil {
		t.Fatal(err)
	}
	states, _ = store.ListDatasetRefreshStates(ctx, source)
	st = states[0]
	if st.LastSuccessAt == nil || st.LastSnapshotID == nil || *st.LastSnapshotID != snapID {
		t.Fatalf("success fields wrong: %+v", st)
	}
	if st.LastError != "" {
		t.Fatalf("last_error = %q, want empty", st.LastError)
	}

	// Later failure preserves last_success_at and last_snapshot_id.
	prevSuccess := *st.LastSuccessAt
	if err := store.RecordDatasetRefreshAttempt(ctx, source, path, nil, false, "boom", &next); err != nil {
		t.Fatal(err)
	}
	states, _ = store.ListDatasetRefreshStates(ctx, source)
	st = states[0]
	if st.LastError != "boom" {
		t.Fatalf("last_error = %q", st.LastError)
	}
	if st.LastSuccessAt == nil || !st.LastSuccessAt.Equal(prevSuccess) {
		t.Fatalf("last_success_at changed on failure: %v vs %v", st.LastSuccessAt, prevSuccess)
	}
	if st.LastSnapshotID == nil || *st.LastSnapshotID != snapID {
		t.Fatalf("last_snapshot_id changed on failure: %+v", st.LastSnapshotID)
	}

	// Source filter works.
	all, err := store.ListDatasetRefreshStates(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 1 {
		t.Fatal("expected at least one state")
	}
}
