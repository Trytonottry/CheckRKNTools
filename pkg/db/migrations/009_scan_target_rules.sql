-- Stage 3 target allowlists: explicit operator-approved scan targets.
-- Dataset membership NEVER implies scan permission. These rules are managed
-- separately and default-deny. action: 'allow' or 'deny' (deny wins).

CREATE TABLE IF NOT EXISTS scan_target_rules (
    id BIGSERIAL PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('ip', 'cidr', 'domain')),
    value TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('allow', 'deny')),
    list_name TEXT NOT NULL DEFAULT 'default',
    note TEXT NOT NULL DEFAULT '',
    provenance TEXT NOT NULL DEFAULT '',
    confirmed_by TEXT NOT NULL DEFAULT '',
    confirmed_at TIMESTAMPTZ,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (kind, value, action, list_name)
);

CREATE INDEX IF NOT EXISTS idx_scan_target_rules_lookup
    ON scan_target_rules (kind, active) WHERE active;
