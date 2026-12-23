-- Versioned bulk IP target lists.
-- Entries are exact public IPs and active versions participate in the
-- existing global allowlist semantics. Manual deny rules continue to win.

CREATE TABLE IF NOT EXISTS scan_target_ip_lists (
    id BIGSERIAL PRIMARY KEY,
    list_name TEXT NOT NULL,
    version BIGINT NOT NULL CHECK (version > 0),
    status TEXT NOT NULL CHECK (status IN ('staging', 'active', 'retired')),
    source TEXT NOT NULL DEFAULT '',
    source_sha256 TEXT NOT NULL CHECK (source_sha256 ~ '^[0-9a-f]{64}$'),
    record_count BIGINT NOT NULL DEFAULT 0 CHECK (record_count >= 0),
    duplicate_count BIGINT NOT NULL DEFAULT 0 CHECK (duplicate_count >= 0),
    provenance TEXT NOT NULL DEFAULT '',
    confirmed_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    activated_at TIMESTAMPTZ,
    retired_at TIMESTAMPTZ,
    UNIQUE (list_name, version)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_scan_target_ip_lists_one_active
    ON scan_target_ip_lists (list_name)
    WHERE status = 'active';

CREATE INDEX IF NOT EXISTS idx_scan_target_ip_lists_active
    ON scan_target_ip_lists (id)
    WHERE status = 'active';

CREATE TABLE IF NOT EXISTS scan_target_ip_entries (
    list_id BIGINT NOT NULL REFERENCES scan_target_ip_lists(id) ON DELETE CASCADE,
    ip INET NOT NULL CHECK (masklen(ip) = CASE WHEN family(ip) = 4 THEN 32 ELSE 128 END),
    PRIMARY KEY (list_id, ip)
);

CREATE INDEX IF NOT EXISTS idx_scan_target_ip_entries_lookup
    ON scan_target_ip_entries (ip, list_id);

-- Exact manual IP rules are queried by canonical value alongside bulk entries.
CREATE INDEX IF NOT EXISTS idx_scan_target_rules_active_ip_value
    ON scan_target_rules (value)
    WHERE active AND kind = 'ip';
