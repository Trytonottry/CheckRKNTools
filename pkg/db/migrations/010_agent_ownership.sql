ALTER TABLE agents
    ADD COLUMN IF NOT EXISTS owner_telegram_id BIGINT;

ALTER TABLE agent_enrollment_tokens
    ADD COLUMN IF NOT EXISTS owner_telegram_id BIGINT;

CREATE INDEX IF NOT EXISTS idx_agents_owner_status_created
    ON agents (owner_telegram_id, status, created_at DESC)
    WHERE owner_telegram_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_agent_enrollment_owner_expiry
    ON agent_enrollment_tokens (owner_telegram_id, expires_at)
    WHERE owner_telegram_id IS NOT NULL AND used_at IS NULL;
