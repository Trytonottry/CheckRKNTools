CREATE TABLE IF NOT EXISTS agents (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    token_hash BYTEA NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
    hostname TEXT NOT NULL DEFAULT '',
    operating_system TEXT NOT NULL DEFAULT '',
    architecture TEXT NOT NULL DEFAULT '',
    agent_version TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    current_public_ipv4 INET,
    current_public_ipv6 INET,
    current_asn BIGINT,
    current_asn_org TEXT NOT NULL DEFAULT '',
    current_provider_label TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_agents_status_last_seen
    ON agents (status, last_seen_at DESC);

CREATE TABLE IF NOT EXISTS agent_enrollment_tokens (
    id UUID PRIMARY KEY,
    agent_name TEXT NOT NULL,
    token_hash BYTEA NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    used_instance_id UUID,
    used_agent_id UUID REFERENCES agents(id) ON DELETE SET NULL,
    created_by TEXT NOT NULL DEFAULT 'local-admin'
);

CREATE INDEX IF NOT EXISTS idx_agent_enrollment_expiry
    ON agent_enrollment_tokens (expires_at)
    WHERE used_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_enrollment_pending_name
    ON agent_enrollment_tokens (agent_name)
    WHERE used_at IS NULL;

CREATE TABLE IF NOT EXISTS agent_network_observations (
    id BIGSERIAL NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    agent_id UUID NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    public_ipv4 INET,
    public_ipv6 INET,
    asn BIGINT,
    asn_org TEXT NOT NULL DEFAULT '',
    provider_label TEXT NOT NULL DEFAULT '',
    discovery_source TEXT NOT NULL DEFAULT 'agent',
    client_observed_at TIMESTAMPTZ,
    PRIMARY KEY (observed_at, id)
);

ALTER TABLE agent_network_observations
    ADD COLUMN IF NOT EXISTS client_observed_at TIMESTAMPTZ;

SELECT create_hypertable(
    'agent_network_observations',
    'observed_at',
    if_not_exists => TRUE
);

CREATE INDEX IF NOT EXISTS idx_agent_network_agent_time
    ON agent_network_observations (agent_id, observed_at DESC);

ALTER TABLE scans
    ADD COLUMN IF NOT EXISTS agent_id UUID REFERENCES agents(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS source_asn BIGINT,
    ADD COLUMN IF NOT EXISTS source_asn_org TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS source_provider_label TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_scans_agent_time
    ON scans (agent_id, time DESC);


-- Persist detailed measurements needed for provider/time-series analytics.
ALTER TABLE results
    ADD COLUMN IF NOT EXISTS tcp_handshake_ms DOUBLE PRECISION,
    ADD COLUMN IF NOT EXISTS error_detail TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS reverse_dns TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS whois_net_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS whois_org TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS is_rkn_infra BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE results
    ALTER COLUMN asn TYPE BIGINT USING asn::BIGINT;
