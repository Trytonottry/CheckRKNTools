-- Stage 2 dataset ingestion: immutable snapshots with full provenance,
-- normalized records and per-line import errors. See
-- docs/AI/DATASET-PERSISTENCE.md for the schema rationale.

CREATE TABLE IF NOT EXISTS dataset_snapshots (
    id BIGSERIAL PRIMARY KEY,
    source_id TEXT NOT NULL,
    source_repo TEXT NOT NULL DEFAULT '',
    source_commit TEXT NOT NULL DEFAULT '',
    source_path TEXT NOT NULL DEFAULT '',
    source_declared_at TEXT NOT NULL DEFAULT '',
    retrieval_time TIMESTAMPTZ NOT NULL,
    license TEXT NOT NULL,
    raw_sha256 TEXT NOT NULL,
    normalized_sha256 TEXT NOT NULL,
    record_count INTEGER NOT NULL DEFAULT 0 CHECK (record_count >= 0),
    domain_count INTEGER NOT NULL DEFAULT 0 CHECK (domain_count >= 0),
    ip_count INTEGER NOT NULL DEFAULT 0 CHECK (ip_count >= 0),
    cidr_count INTEGER NOT NULL DEFAULT 0 CHECK (cidr_count >= 0),
    duplicate_count INTEGER NOT NULL DEFAULT 0 CHECK (duplicate_count >= 0),
    error_count INTEGER NOT NULL DEFAULT 0 CHECK (error_count >= 0),
    imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, normalized_sha256)
);

CREATE INDEX IF NOT EXISTS idx_dataset_snapshots_source
    ON dataset_snapshots (source_id, imported_at DESC);

CREATE TABLE IF NOT EXISTS dataset_records (
    id BIGSERIAL PRIMARY KEY,
    snapshot_id BIGINT NOT NULL REFERENCES dataset_snapshots(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('ip', 'cidr', 'domain')),
    value TEXT NOT NULL,
    source_value TEXT NOT NULL DEFAULT '',
    source_line INTEGER NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_dataset_records_unique
    ON dataset_records (snapshot_id, kind, value);

CREATE INDEX IF NOT EXISTS idx_dataset_records_value
    ON dataset_records (kind, value);

CREATE INDEX IF NOT EXISTS idx_dataset_records_snapshot
    ON dataset_records (snapshot_id);

CREATE TABLE IF NOT EXISTS dataset_import_errors (
    id BIGSERIAL PRIMARY KEY,
    snapshot_id BIGINT NOT NULL REFERENCES dataset_snapshots(id) ON DELETE CASCADE,
    line_no INTEGER NOT NULL,
    raw TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_dataset_import_errors_snapshot
    ON dataset_import_errors (snapshot_id);
