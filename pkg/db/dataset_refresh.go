package db

import (
	"context"
	"fmt"
	"time"
)

// DatasetRefreshState mirrors a dataset_refresh_state row.
type DatasetRefreshState struct {
	SourceID       string     `json:"source_id"`
	SourcePath     string     `json:"source_path"`
	LastAttemptAt  *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt  *time.Time `json:"last_success_at,omitempty"`
	LastSnapshotID *int64     `json:"last_snapshot_id,omitempty"`
	LastError      string     `json:"last_error"`
	NextRunAt      *time.Time `json:"next_run_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// ListDatasetRefreshStates returns refresh status for all tracked
// (source, path) pairs, or only those matching sourceID when non-empty.
func (s *TSDBStore) ListDatasetRefreshStates(ctx context.Context, sourceID string) ([]DatasetRefreshState, error) {
	query := `SELECT source_id, source_path, last_attempt_at, last_success_at,
		last_snapshot_id, last_error, next_run_at, updated_at
		FROM dataset_refresh_state`
	args := []any{}
	if sourceID != "" {
		query += ` WHERE source_id = $1`
		args = append(args, sourceID)
	}
	query += ` ORDER BY source_id, source_path`
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list dataset refresh states: %w", err)
	}
	defer rows.Close()
	var out []DatasetRefreshState
	for rows.Next() {
		var st DatasetRefreshState
		if err := rows.Scan(&st.SourceID, &st.SourcePath, &st.LastAttemptAt,
			&st.LastSuccessAt, &st.LastSnapshotID, &st.LastError,
			&st.NextRunAt, &st.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan dataset refresh state: %w", err)
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list dataset refresh states rows: %w", err)
	}
	return out, nil
}

// RecordDatasetRefreshAttempt marks an import attempt for (source, path).
// On success pass snapshotID of the stored snapshot, success=true and empty
// errText; on failure pass success=false and the error text — last_success_at
// and last_snapshot_id are preserved from the previous successful run.
// nextRunAt schedules the next attempt; nil leaves it unset.
func (s *TSDBStore) RecordDatasetRefreshAttempt(ctx context.Context, sourceID, sourcePath string, snapshotID *int64, success bool, errText string, nextRunAt *time.Time) error {
	now := time.Now().UTC()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO dataset_refresh_state
			(source_id, source_path, last_attempt_at, last_success_at,
			 last_snapshot_id, last_error, next_run_at, updated_at)
		VALUES ($1, $2, $3::timestamptz,
		        CASE WHEN $4 THEN $3::timestamptz ELSE NULL END,
		        CASE WHEN $4 THEN $5::bigint ELSE NULL END,
		        CASE WHEN $4 THEN '' ELSE $6 END,
		        $7, $3::timestamptz)
		ON CONFLICT (source_id, source_path) DO UPDATE SET
			last_attempt_at = EXCLUDED.last_attempt_at,
			last_success_at = CASE WHEN $4 THEN EXCLUDED.last_attempt_at
			                      ELSE dataset_refresh_state.last_success_at END,
			last_snapshot_id = CASE WHEN $4 THEN EXCLUDED.last_snapshot_id
			                       ELSE dataset_refresh_state.last_snapshot_id END,
			last_error = CASE WHEN $4 THEN '' ELSE EXCLUDED.last_error END,
			next_run_at = EXCLUDED.next_run_at,
			updated_at = EXCLUDED.updated_at`,
		sourceID, sourcePath, now, success, snapshotID,
		bounded(errText, 2000), nextRunAt)
	if err != nil {
		return fmt.Errorf("record dataset refresh attempt: %w", err)
	}
	return nil
}
