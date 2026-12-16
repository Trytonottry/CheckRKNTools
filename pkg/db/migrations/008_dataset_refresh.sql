-- Stage 2 automatic dataset refresh state: one row per (source, file)
-- tracking last success, last imported snapshot, last error and next run.

CREATE TABLE IF NOT EXISTS dataset_refresh_state (
    source_id TEXT NOT NULL,
    source_path TEXT NOT NULL,
    last_attempt_at TIMESTAMPTZ,
    last_success_at TIMESTAMPTZ,
    last_snapshot_id BIGINT REFERENCES dataset_snapshots(id) ON DELETE SET NULL,
    last_error TEXT NOT NULL DEFAULT '',
    next_run_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (source_id, source_path)
);
