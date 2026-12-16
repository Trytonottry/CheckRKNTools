-- Probe kinds an agent advertises it can execute. NULL or an empty array is
-- treated as the legacy single kind "tcp_tls" so pre-existing agents keep
-- receiving jobs without a capability handshake.
ALTER TABLE agents
    ADD COLUMN IF NOT EXISTS capabilities JSONB;
