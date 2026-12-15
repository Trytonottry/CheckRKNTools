ALTER TABLE results
    ADD COLUMN IF NOT EXISTS verdict TEXT NOT NULL DEFAULT '';

ALTER TABLE scans
    ADD COLUMN IF NOT EXISTS speed_target_kbps DOUBLE PRECISION,
    ADD COLUMN IF NOT EXISTS speed_control_kbps DOUBLE PRECISION,
    ADD COLUMN IF NOT EXISTS speed_throttled BOOLEAN;

-- Targets that some agents reach normally while others do not
CREATE OR REPLACE VIEW vantage_comparison AS
WITH latest AS (
    SELECT DISTINCT ON (r.ip, r.port, s.agent_id)
        r.ip, r.port, a.name AS agent, r.verdict
    FROM results r
    JOIN scans s ON s.id = r.scan_id
    JOIN agents a ON a.id = s.agent_id
    WHERE r.time > NOW() - INTERVAL '24 hours' AND r.verdict <> ''
    ORDER BY r.ip, r.port, s.agent_id, r.time DESC
)
SELECT ip, port,
    COUNT(*) AS vantages,
    COUNT(*) FILTER (WHERE verdict = 'OK') AS ok_vantages,
    string_agg(agent || '=' || verdict, ', ' ORDER BY agent) AS detail
FROM latest
GROUP BY ip, port
HAVING COUNT(*) FILTER (WHERE verdict = 'OK') > 0
   AND COUNT(*) FILTER (WHERE verdict <> 'OK') > 0;
