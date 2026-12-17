package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"ip_checker/pkg/dataset"
)

// DatasetSnapshotRecord mirrors a dataset_snapshots row for read APIs.
type DatasetSnapshotRecord struct {
	ID               int64     `json:"id"`
	SourceID         string    `json:"source_id"`
	SourceRepo       string    `json:"source_repo"`
	SourceCommit     string    `json:"source_commit"`
	SourcePath       string    `json:"source_path"`
	SourceDeclaredAt string    `json:"source_declared_at"`
	RetrievalTime    time.Time `json:"retrieval_time"`
	License          string    `json:"license"`
	RawSHA256        string    `json:"raw_sha256"`
	NormalizedSHA256 string    `json:"normalized_sha256"`
	RecordCount      int       `json:"record_count"`
	DomainCount      int       `json:"domain_count"`
	IPCount          int       `json:"ip_count"`
	CIDRCount        int       `json:"cidr_count"`
	DuplicateCount   int       `json:"duplicate_count"`
	ErrorCount       int       `json:"error_count"`
	ImportedAt       time.Time `json:"imported_at"`
}

// DatasetRecordRow mirrors a dataset_records row.
type DatasetRecordRow struct {
	ID          int64  `json:"id"`
	SnapshotID  int64  `json:"snapshot_id"`
	Kind        string `json:"kind"`
	Value       string `json:"value"`
	SourceValue string `json:"source_value"`
	SourceLine  int    `json:"source_line"`
}

// DatasetImportErrorRow mirrors a dataset_import_errors row.
type DatasetImportErrorRow struct {
	ID         int64  `json:"id"`
	SnapshotID int64  `json:"snapshot_id"`
	LineNo     int    `json:"line_no"`
	Raw        string `json:"raw"`
	Message    string `json:"message"`
}

var datasetSnapshotColumns = `id, source_id, source_repo, source_commit, source_path,
	source_declared_at, retrieval_time, license, raw_sha256, normalized_sha256,
	record_count, domain_count, ip_count, cidr_count, duplicate_count, error_count,
	imported_at`

func scanDatasetSnapshot(row pgx.Row) (*DatasetSnapshotRecord, error) {
	var s DatasetSnapshotRecord
	err := row.Scan(&s.ID, &s.SourceID, &s.SourceRepo, &s.SourceCommit, &s.SourcePath,
		&s.SourceDeclaredAt, &s.RetrievalTime, &s.License, &s.RawSHA256,
		&s.NormalizedSHA256, &s.RecordCount, &s.DomainCount, &s.IPCount,
		&s.CIDRCount, &s.DuplicateCount, &s.ErrorCount, &s.ImportedAt)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// ImportDatasetSnapshot persists a normalized import result in one
// transaction. Re-importing a snapshot whose normalized content is identical
// (same source_id + normalized_sha256) is idempotent: the existing snapshot
// is returned with created=false and no duplicate rows are written. A changed
// snapshot for the same source produces a new row, preserving history.
func (s *TSDBStore) ImportDatasetSnapshot(ctx context.Context, result *dataset.ImportResult) (*DatasetSnapshotRecord, bool, error) {
	if result == nil {
		return nil, false, fmt.Errorf("import result is nil")
	}
	if err := result.ValidateRecordKinds(); err != nil {
		return nil, false, err
	}
	m := result.Manifest
	retrieval, err := time.Parse(time.RFC3339, m.RetrievalTime)
	if err != nil {
		return nil, false, fmt.Errorf("invalid retrieval_time %q: %w", m.RetrievalTime, err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("begin dataset import: %w", err)
	}
	defer tx.Rollback(ctx)

	var snapshotID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO dataset_snapshots (
			source_id, source_repo, source_commit, source_path, source_declared_at,
			retrieval_time, license, raw_sha256, normalized_sha256,
			record_count, domain_count, ip_count, cidr_count,
			duplicate_count, error_count
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (source_id, normalized_sha256) DO NOTHING
		RETURNING id
	`, m.SourceID, bounded(m.SourceRepo, 500), bounded(m.SourceCommit, 200),
		bounded(m.SourcePath, 500), bounded(m.SourceDeclaredAt, 100),
		retrieval, bounded(m.License, 200), m.RawSHA256, m.SnapshotSHA256,
		m.RecordCount, m.DomainCount, m.IPCount, m.CIDRCount,
		m.DuplicateCount, m.ErrorCount).Scan(&snapshotID)
	if errors.Is(err, pgx.ErrNoRows) {
		// Identical snapshot already stored: load and return it.
		snap, lerr := scanDatasetSnapshot(tx.QueryRow(ctx,
			`SELECT `+datasetSnapshotColumns+` FROM dataset_snapshots
			 WHERE source_id = $1 AND normalized_sha256 = $2`,
			m.SourceID, m.SnapshotSHA256))
		if lerr != nil {
			return nil, false, fmt.Errorf("load existing dataset snapshot: %w", lerr)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, false, fmt.Errorf("commit dataset import lookup: %w", err)
		}
		return snap, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("insert dataset snapshot: %w", err)
	}

	if len(result.Records) > 0 {
		rows := make([][]any, 0, len(result.Records))
		for _, rec := range result.Records {
			rows = append(rows, []any{
				snapshotID, string(rec.Kind), rec.Value,
				bounded(rec.SourceValue, 2000), rec.SourceLine,
			})
		}
		_, err = tx.CopyFrom(ctx,
			pgx.Identifier{"dataset_records"},
			[]string{"snapshot_id", "kind", "value", "source_value", "source_line"},
			pgx.CopyFromRows(rows),
		)
		if err != nil {
			return nil, false, fmt.Errorf("bulk insert dataset records: %w", err)
		}
	}

	if len(result.Errors) > 0 {
		batch := &pgx.Batch{}
		for _, e := range result.Errors {
			batch.Queue(`INSERT INTO dataset_import_errors (snapshot_id, line_no, raw, message)
				VALUES ($1, $2, $3, $4)`,
				snapshotID, e.Line, bounded(e.Raw, 2000), bounded(e.Message, 1000))
		}
		br := tx.SendBatch(ctx, batch)
		for range result.Errors {
			if _, err := br.Exec(); err != nil {
				br.Close()
				return nil, false, fmt.Errorf("insert dataset import error: %w", err)
			}
		}
		if err := br.Close(); err != nil {
			return nil, false, fmt.Errorf("close dataset import errors batch: %w", err)
		}
	}

	snap, err := scanDatasetSnapshot(tx.QueryRow(ctx,
		`SELECT `+datasetSnapshotColumns+` FROM dataset_snapshots WHERE id = $1`, snapshotID))
	if err != nil {
		return nil, false, fmt.Errorf("read back dataset snapshot: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, false, fmt.Errorf("commit dataset import: %w", err)
	}
	return snap, true, nil
}

// GetDatasetSnapshot returns a snapshot by ID, or nil if not found.
func (s *TSDBStore) GetDatasetSnapshot(ctx context.Context, id int64) (*DatasetSnapshotRecord, error) {
	snap, err := scanDatasetSnapshot(s.pool.QueryRow(ctx,
		`SELECT `+datasetSnapshotColumns+` FROM dataset_snapshots WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get dataset snapshot: %w", err)
	}
	return snap, nil
}

// ListDatasetSnapshots returns snapshots for a source, newest first.
// An empty sourceID lists all sources.
func (s *TSDBStore) ListDatasetSnapshots(ctx context.Context, sourceID string, limit int) ([]DatasetSnapshotRecord, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	query := `SELECT ` + datasetSnapshotColumns + ` FROM dataset_snapshots`
	args := []any{}
	if sourceID != "" {
		query += ` WHERE source_id = $1`
		args = append(args, sourceID)
	}
	query += ` ORDER BY imported_at DESC, id DESC LIMIT $` + fmt.Sprint(len(args)+1)
	args = append(args, limit)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list dataset snapshots: %w", err)
	}
	defer rows.Close()
	var out []DatasetSnapshotRecord
	for rows.Next() {
		var snap DatasetSnapshotRecord
		if err := rows.Scan(&snap.ID, &snap.SourceID, &snap.SourceRepo, &snap.SourceCommit,
			&snap.SourcePath, &snap.SourceDeclaredAt, &snap.RetrievalTime, &snap.License,
			&snap.RawSHA256, &snap.NormalizedSHA256, &snap.RecordCount, &snap.DomainCount,
			&snap.IPCount, &snap.CIDRCount, &snap.DuplicateCount, &snap.ErrorCount,
			&snap.ImportedAt); err != nil {
			return nil, fmt.Errorf("scan dataset snapshot: %w", err)
		}
		out = append(out, snap)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list dataset snapshots rows: %w", err)
	}
	return out, nil
}

// ListDatasetRecords returns normalized records of one snapshot, optionally
// filtered by kind ("" returns all kinds).
func (s *TSDBStore) ListDatasetRecords(ctx context.Context, snapshotID int64, kind string, limit int) ([]DatasetRecordRow, error) {
	if limit <= 0 || limit > 100000 {
		limit = 10000
	}
	query := `SELECT id, snapshot_id, kind, value, source_value, source_line
		FROM dataset_records WHERE snapshot_id = $1`
	args := []any{snapshotID}
	if kind != "" {
		query += ` AND kind = $2`
		args = append(args, kind)
	}
	query += ` ORDER BY kind, value LIMIT $` + fmt.Sprint(len(args)+1)
	args = append(args, limit)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list dataset records: %w", err)
	}
	defer rows.Close()
	var out []DatasetRecordRow
	for rows.Next() {
		var r DatasetRecordRow
		if err := rows.Scan(&r.ID, &r.SnapshotID, &r.Kind, &r.Value, &r.SourceValue, &r.SourceLine); err != nil {
			return nil, fmt.Errorf("scan dataset record: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list dataset records rows: %w", err)
	}
	return out, nil
}

// ListDatasetImportErrors returns the recorded malformed lines of a snapshot.
func (s *TSDBStore) ListDatasetImportErrors(ctx context.Context, snapshotID int64) ([]DatasetImportErrorRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, snapshot_id, line_no, raw, message
		FROM dataset_import_errors WHERE snapshot_id = $1 ORDER BY line_no`, snapshotID)
	if err != nil {
		return nil, fmt.Errorf("list dataset import errors: %w", err)
	}
	defer rows.Close()
	var out []DatasetImportErrorRow
	for rows.Next() {
		var e DatasetImportErrorRow
		if err := rows.Scan(&e.ID, &e.SnapshotID, &e.LineNo, &e.Raw, &e.Message); err != nil {
			return nil, fmt.Errorf("scan dataset import error: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list dataset import errors rows: %w", err)
	}
	return out, nil
}

// DatasetDiff is the result of comparing two snapshots of records.
// Added/Removed/Unchanged are counts; the per-value lists are available via
// ListDatasetDiffValues for paginated access.
type DatasetDiff struct {
	FromSnapshotID int64 `json:"from_snapshot_id"`
	ToSnapshotID   int64 `json:"to_snapshot_id"`
	Added          int   `json:"added"`
	Removed        int   `json:"removed"`
	Unchanged      int   `json:"unchanged"`
}

// DiffDatasetSnapshots compares the normalized record sets of two snapshots
// entirely in SQL (EXCEPT/INTERSECT) so large snapshots are not loaded into
// memory. Kinds are compared independently; a record counts as unchanged only
// when (kind, value) exists in both.
func (s *TSDBStore) DiffDatasetSnapshots(ctx context.Context, fromID, toID int64) (*DatasetDiff, error) {
	if fromID == toID {
		return nil, fmt.Errorf("cannot diff a snapshot with itself")
	}
	for _, id := range []int64{fromID, toID} {
		snap, err := s.GetDatasetSnapshot(ctx, id)
		if err != nil {
			return nil, err
		}
		if snap == nil {
			return nil, fmt.Errorf("snapshot %d not found", id)
		}
	}

	var added, removed, unchanged int
	err := s.pool.QueryRow(ctx, `
		WITH a AS (SELECT kind, value FROM dataset_records WHERE snapshot_id = $1),
		     b AS (SELECT kind, value FROM dataset_records WHERE snapshot_id = $2)
		SELECT
			(SELECT COUNT(*) FROM (SELECT kind, value FROM b EXCEPT SELECT kind, value FROM a) d),
			(SELECT COUNT(*) FROM (SELECT kind, value FROM a EXCEPT SELECT kind, value FROM b) d),
			(SELECT COUNT(*) FROM (SELECT kind, value FROM a INTERSECT SELECT kind, value FROM b) d)`,
		fromID, toID).Scan(&added, &removed, &unchanged)
	if err != nil {
		return nil, fmt.Errorf("diff dataset snapshots: %w", err)
	}
	return &DatasetDiff{FromSnapshotID: fromID, ToSnapshotID: toID,
		Added: added, Removed: removed, Unchanged: unchanged}, nil
}

// DatasetDiffEntry is one changed record in a snapshot diff.
type DatasetDiffEntry struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// ListDatasetDiffValues returns the actual added or removed (kind, value)
// pairs between two snapshots, paginated. direction must be "added" or
// "removed".
func (s *TSDBStore) ListDatasetDiffValues(ctx context.Context, fromID, toID int64, direction string, limit, offset int) ([]DatasetDiffEntry, error) {
	if direction != "added" && direction != "removed" {
		return nil, fmt.Errorf("direction must be added or removed")
	}
	if limit <= 0 || limit > 10000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	// added = in `to` not in `from`; removed = in `from` not in `to`.
	query := `
		WITH a AS (SELECT kind, value FROM dataset_records WHERE snapshot_id = $1),
		     b AS (SELECT kind, value FROM dataset_records WHERE snapshot_id = $2)
		SELECT kind, value FROM `
	if direction == "added" {
		query += `(SELECT kind, value FROM b EXCEPT SELECT kind, value FROM a) d`
	} else {
		query += `(SELECT kind, value FROM a EXCEPT SELECT kind, value FROM b) d`
	}
	query += ` ORDER BY kind, value LIMIT $3 OFFSET $4`
	rows, err := s.pool.Query(ctx, query, fromID, toID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list dataset diff values: %w", err)
	}
	defer rows.Close()
	var out []DatasetDiffEntry
	for rows.Next() {
		var e DatasetDiffEntry
		if err := rows.Scan(&e.Kind, &e.Value); err != nil {
			return nil, fmt.Errorf("scan dataset diff entry: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list dataset diff values rows: %w", err)
	}
	return out, nil
}

// DatasetRecordCounts returns per-kind counts for one snapshot, for callers
// that need a summary without loading all records.
func (s *TSDBStore) DatasetRecordCounts(ctx context.Context, snapshotID int64) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT kind, COUNT(*) FROM dataset_records
		WHERE snapshot_id = $1 GROUP BY kind`, snapshotID)
	if err != nil {
		return nil, fmt.Errorf("count dataset records: %w", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return nil, fmt.Errorf("scan dataset record count: %w", err)
		}
		counts[kind] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count dataset records rows: %w", err)
	}
	return counts, nil
}
