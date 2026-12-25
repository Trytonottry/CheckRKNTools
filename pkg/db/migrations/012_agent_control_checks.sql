-- Persist one bounded control-check bundle per agent heartbeat interval.
CREATE TABLE IF NOT EXISTS agent_control_checks (
    id BIGSERIAL PRIMARY KEY,
    agent_id UUID NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    client_observed_at TIMESTAMPTZ,
    status TEXT NOT NULL CHECK (status IN ('healthy', 'degraded', 'unavailable')),
    configured_endpoints SMALLINT NOT NULL CHECK (configured_endpoints BETWEEN 1 AND 5),
    healthy_endpoints SMALLINT NOT NULL CHECK (healthy_endpoints BETWEEN 0 AND configured_endpoints),
    observations JSONB NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_control_checks_agent_time
    ON agent_control_checks (agent_id, observed_at DESC);

ALTER TABLE scans ADD COLUMN IF NOT EXISTS control_health TEXT;
ALTER TABLE scans ADD COLUMN IF NOT EXISTS control_observed_at TIMESTAMPTZ;
ALTER TABLE scans ADD COLUMN IF NOT EXISTS measurement_quality TEXT;
