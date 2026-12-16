package db

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ip_checker/pkg/dataset"
)

func newDatasetTestStore(t *testing.T) *TSDBStore {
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

func uniqueDatasetSource(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("test/dataset-%d", time.Now().UnixNano())
}

func makeDatasetResult(t *testing.T, sourceID, body string) *dataset.ImportResult {
	t.Helper()
	res, err := dataset.ImportSnapshot(strings.NewReader(body), dataset.SnapshotMeta{
		SourceID:      sourceID,
		SourceRepo:    "https://example.com/repo",
		SourceCommit:  "deadbeef",
		SourcePath:    "data/list.txt",
		RetrievalTime: time.Now().UTC().Format(time.RFC3339),
		License:       "MIT",
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestDatasetImportRoundTrip(t *testing.T) {
	store := newDatasetTestStore(t)
	ctx := context.Background()
	source := uniqueDatasetSource(t)

	body := "203.0.113.10\n2001:db8::1\nExample.COM\n203.0.113.0/24\n203.0.113.10\nbad!!\n"
	result := makeDatasetResult(t, source, body)

	snap, created, err := store.ImportDatasetSnapshot(ctx, result)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("expected created=true on first import")
	}
	if snap.SourceID != source || snap.SourceCommit != "deadbeef" || snap.License != "MIT" {
		t.Fatalf("provenance not preserved: %+v", snap)
	}
	if snap.RecordCount != 4 || snap.IPCount != 2 || snap.CIDRCount != 1 || snap.DomainCount != 1 {
		t.Fatalf("counts wrong: %+v", snap)
	}
	if snap.DuplicateCount != 1 || snap.ErrorCount != 1 {
		t.Fatalf("dup/error counts wrong: %+v", snap)
	}
	if snap.RawSHA256 == "" || snap.NormalizedSHA256 == "" {
		t.Fatal("checksums missing")
	}

	got, err := store.GetDatasetSnapshot(ctx, snap.ID)
	if err != nil || got == nil {
		t.Fatalf("get snapshot: %v %v", got, err)
	}
	if got.NormalizedSHA256 != snap.NormalizedSHA256 {
		t.Fatal("checksum mismatch on read")
	}

	records, err := store.ListDatasetRecords(ctx, snap.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("records = %d, want 4", len(records))
	}
	var sawDomain, sawCIDR bool
	for _, r := range records {
		if r.SnapshotID != snap.ID {
			t.Fatalf("record snapshot_id = %d, want %d", r.SnapshotID, snap.ID)
		}
		if r.Kind == "domain" && r.Value == "example.com" {
			sawDomain = true
		}
		if r.Kind == "cidr" && r.Value == "203.0.113.0/24" {
			sawCIDR = true
		}
	}
	if !sawDomain || !sawCIDR {
		t.Fatalf("missing kinds: %+v", records)
	}

	ips, err := store.ListDatasetRecords(ctx, snap.ID, "ip", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ips) != 2 {
		t.Fatalf("ip records = %d, want 2", len(ips))
	}

	errs, err := store.ListDatasetImportErrors(ctx, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 1 || errs[0].LineNo != 6 {
		t.Fatalf("import errors = %+v", errs)
	}

	counts, err := store.DatasetRecordCounts(ctx, snap.ID)
	if err != nil {
		t.Fatal(err)
	}
	if counts["ip"] != 2 || counts["cidr"] != 1 || counts["domain"] != 1 {
		t.Fatalf("counts = %v", counts)
	}

	list, err := store.ListDatasetSnapshots(ctx, source, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != snap.ID {
		t.Fatalf("list snapshots = %+v", list)
	}
}

func TestDatasetImportIdempotentReimport(t *testing.T) {
	store := newDatasetTestStore(t)
	ctx := context.Background()
	source := uniqueDatasetSource(t)
	body := "203.0.113.10\nexample.com\n"

	first, c1, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, source, body))
	if err != nil || !c1 {
		t.Fatalf("first import: %v created=%v", err, c1)
	}
	second, c2, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, source, body))
	if err != nil {
		t.Fatal(err)
	}
	if c2 {
		t.Fatal("re-import of identical snapshot must not create a new row")
	}
	if second.ID != first.ID {
		t.Fatalf("re-import returned different snapshot id %d vs %d", second.ID, first.ID)
	}
	records, err := store.ListDatasetRecords(ctx, first.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %d, want 2 (no duplicates)", len(records))
	}
}

func TestDatasetImportChangedSnapshotNewVersion(t *testing.T) {
	store := newDatasetTestStore(t)
	ctx := context.Background()
	source := uniqueDatasetSource(t)

	s1, _, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, source, "203.0.113.10\n"))
	if err != nil {
		t.Fatal(err)
	}
	s2, created, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, source, "203.0.113.10\n198.51.100.7\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("changed snapshot must create a new version")
	}
	if s2.ID == s1.ID {
		t.Fatal("new version must have a new id")
	}
	list, err := store.ListDatasetSnapshots(ctx, source, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("snapshots for source = %d, want 2", len(list))
	}
}

func TestDatasetImportEmptySnapshot(t *testing.T) {
	store := newDatasetTestStore(t)
	ctx := context.Background()
	source := uniqueDatasetSource(t)

	result := makeDatasetResult(t, source, "# only comments\n\n")
	snap, created, err := store.ImportDatasetSnapshot(ctx, result)
	if err != nil {
		t.Fatal(err)
	}
	if !created || snap.RecordCount != 0 {
		t.Fatalf("empty snapshot: created=%v count=%d", created, snap.RecordCount)
	}
	records, err := store.ListDatasetRecords(ctx, snap.ID, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 0 {
		t.Fatalf("empty snapshot has %d records", len(records))
	}
}

func TestDatasetImportConcurrentIdentical(t *testing.T) {
	store := newDatasetTestStore(t)
	ctx := context.Background()
	source := uniqueDatasetSource(t)
	body := "203.0.113.10\nexample.com\n198.51.100.0/24\n"

	const n = 4
	ids := make([]int64, n)
	created := make([]bool, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			snap, c, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, source, body))
			ids[i], created[i], errs[i] = snap.ID, c, err
		}(i)
	}
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("import %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("concurrent imports got different ids: %v", ids)
		}
	}
	createdCount := 0
	for _, c := range created {
		if c {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("created=true count = %d, want exactly 1", createdCount)
	}
	records, err := store.ListDatasetRecords(ctx, ids[0], "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("records = %d, want 3 (no dup rows from races)", len(records))
	}
}

func TestDatasetDiffSnapshots(t *testing.T) {
	store := newDatasetTestStore(t)
	ctx := context.Background()
	source := uniqueDatasetSource(t)

	s1, _, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, source,
		"203.0.113.10\n198.51.100.7\nexample.com\n"))
	if err != nil {
		t.Fatal(err)
	}
	s2, _, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, source,
		"203.0.113.10\n198.51.100.8\nnewdomain.org\n"))
	if err != nil {
		t.Fatal(err)
	}

	diff, err := store.DiffDatasetSnapshots(ctx, s1.ID, s2.ID)
	if err != nil {
		t.Fatal(err)
	}
	// s1: ip 203.0.113.10, ip 198.51.100.7, domain example.com
	// s2: ip 203.0.113.10, ip 198.51.100.8, domain newdomain.org
	// added: 198.51.100.8, newdomain.org = 2; removed: 198.51.100.7, example.com = 2; unchanged: 1
	if diff.Added != 2 || diff.Removed != 2 || diff.Unchanged != 1 {
		t.Fatalf("diff = %+v", diff)
	}

	added, err := store.ListDatasetDiffValues(ctx, s1.ID, s2.ID, "added", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 2 {
		t.Fatalf("added entries = %d", len(added))
	}
	removed, err := store.ListDatasetDiffValues(ctx, s1.ID, s2.ID, "removed", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 2 {
		t.Fatalf("removed entries = %d", len(removed))
	}

	// Empty snapshot edge: diff against empty.
	emptySrc := uniqueDatasetSource(t)
	se, _, err := store.ImportDatasetSnapshot(ctx, makeDatasetResult(t, emptySrc, "# nothing\n"))
	if err != nil {
		t.Fatal(err)
	}
	d2, err := store.DiffDatasetSnapshots(ctx, se.ID, s1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d2.Added != 3 || d2.Removed != 0 || d2.Unchanged != 0 {
		t.Fatalf("empty→full diff = %+v", d2)
	}

	// Same snapshot rejected.
	if _, err := store.DiffDatasetSnapshots(ctx, s1.ID, s1.ID); err == nil {
		t.Fatal("expected error diffing snapshot with itself")
	}
	// Missing snapshot rejected.
	if _, err := store.DiffDatasetSnapshots(ctx, s1.ID, 999999999); err == nil {
		t.Fatal("expected error for missing snapshot")
	}
	if _, err := store.ListDatasetDiffValues(ctx, s1.ID, s2.ID, "bogus", 0, 0); err == nil {
		t.Fatal("expected error for bad direction")
	}
}

func TestDatasetImportRollbackOnRecordError(t *testing.T) {
	store := newDatasetTestStore(t)
	ctx := context.Background()
	source := uniqueDatasetSource(t)

	// Two records with identical (kind, value) violate the unique index during
	// CopyFrom; the whole transaction must roll back, leaving no snapshot row.
	result := &dataset.ImportResult{
		Manifest: dataset.Manifest{
			SourceID: source, SourceRepo: "r", RetrievalTime: time.Now().UTC().Format(time.RFC3339),
			License: "MIT", RawSHA256: "x", SnapshotSHA256: "dup-" + source,
			RecordCount: 2,
		},
		Records: []dataset.Record{
			{Kind: dataset.KindIP, Value: "203.0.113.10", SourceValue: "203.0.113.10", SourceLine: 1},
			{Kind: dataset.KindIP, Value: "203.0.113.10", SourceValue: "203.0.113.10", SourceLine: 2},
		},
	}
	if _, _, err := store.ImportDatasetSnapshot(ctx, result); err == nil {
		t.Fatal("expected error for duplicate records")
	}
	list, err := store.ListDatasetSnapshots(ctx, source, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("snapshot rows leaked after rollback: %+v", list)
	}
}

func TestDatasetMigrationRegistered(t *testing.T) {
	for _, required := range []string{
		"CREATE TABLE IF NOT EXISTS dataset_snapshots",
		"CREATE TABLE IF NOT EXISTS dataset_records",
		"CREATE TABLE IF NOT EXISTS dataset_import_errors",
		"UNIQUE (source_id, normalized_sha256)",
	} {
		if !strings.Contains(datasetSnapshotsMigration, required) {
			t.Errorf("migration missing %q", required)
		}
	}
	if strings.Contains(datasetSnapshotsMigration, "jsonb") || strings.Contains(datasetSnapshotsMigration, "JSONB") {
		t.Error("dataset migration must not store normalized payloads as JSONB")
	}
}
