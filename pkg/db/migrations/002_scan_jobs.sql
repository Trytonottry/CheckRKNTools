CREATE TABLE IF NOT EXISTS scan_jobs (
    id UUID PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    scheduled_for TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by TEXT NOT NULL DEFAULT 'local-admin',
    schedule_key TEXT,
    spec JSONB NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'leased', 'running', 'completed', 'failed', 'cancelled')),
    target_agent_id UUID REFERENCES agents(id) ON DELETE SET NULL,
    assigned_agent_id UUID REFERENCES agents(id) ON DELETE SET NULL,
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 3 CHECK (max_attempts BETWEEN 1 AND 10),
    lease_expires_at TIMESTAMPTZ,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    scan_id BIGINT REFERENCES scans(id) ON DELETE SET NULL,
    failure_reason TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_scan_jobs_claim
    ON scan_jobs (status, scheduled_for, created_at)
    WHERE status IN ('queued', 'leased', 'running');

CREATE INDEX IF NOT EXISTS idx_scan_jobs_agent_status
    ON scan_jobs (assigned_agent_id, status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_scan_jobs_target_agent
    ON scan_jobs (target_agent_id, status, scheduled_for);

CREATE UNIQUE INDEX IF NOT EXISTS idx_scan_jobs_schedule_agent
    ON scan_jobs (schedule_key, target_agent_id)
    WHERE schedule_key IS NOT NULL AND target_agent_id IS NOT NULL;


-- Preserve new DPI observations without mislabelling them as confirmed blocks.
ALTER TABLE results
    ADD COLUMN IF NOT EXISTS dpi_std_tls_no_sni_success BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS dpi_tls_client_behavior_diff BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS dpi_sni_behavior_diff BOOLEAN NOT NULL DEFAULT FALSE;

-- Hypertable time uses server receive time, while the agent clock is retained separately.
ALTER TABLE scans
    ADD COLUMN IF NOT EXISTS client_timestamp TIMESTAMPTZ;


-- Preserve the time of the source-network snapshot used by each scan.
ALTER TABLE scans
    ADD COLUMN IF NOT EXISTS source_network_observed_at TIMESTAMPTZ;
