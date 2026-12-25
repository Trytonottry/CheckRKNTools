-- Compare the latest result per agent and methodology version without
-- treating transport errors or unhealthy measurement windows as block evidence.
CREATE OR REPLACE VIEW vantage_comparison AS
WITH latest AS (
    SELECT DISTINCT ON (
        r.ip, r.port, s.agent_id,
        COALESCE(NULLIF(r.methodology_version, ''), 'legacy'),
        COALESCE(s.run_config->>'probe', 'legacy')
            || '|timeout=' || COALESCE(s.run_config->>'timeout', 'legacy')
            || '|workers=' || COALESCE(s.run_config->>'workers', 'legacy')
            || '|dpi=' || COALESCE(s.run_config->>'dpi', 'legacy')
            || '|throttle=' || COALESCE(s.run_config->>'throttle', 'legacy')
            || '|targetDomain=' || COALESCE(s.run_config->>'targetDomain', 'legacy')
            || '|control_domain=' || COALESCE(s.run_config->>'control_domain', 'legacy')
            || '|throttle_samples=' || COALESCE(s.run_config->>'throttle_samples', 'legacy')
            || '|throttle_interval=' || COALESCE(s.run_config->>'throttle_interval', 'legacy')
            || '|repeat_max_attempts=' || COALESCE(s.run_config->>'repeat_max_attempts', '1')
            || '|repeat_interval=' || COALESCE(s.run_config->>'repeat_interval', 'legacy')
            || '|repeat_rate_limit=' || COALESCE(s.run_config->>'repeat_rate_limit', 'legacy')
    )
        r.ip,
        r.port,
        s.agent_id,
        a.name AS agent,
        COALESCE(NULLIF(r.methodology_version, ''), 'legacy') AS methodology_version,
        COALESCE(s.run_config->>'probe', 'legacy')
            || '|timeout=' || COALESCE(s.run_config->>'timeout', 'legacy')
            || '|workers=' || COALESCE(s.run_config->>'workers', 'legacy')
            || '|dpi=' || COALESCE(s.run_config->>'dpi', 'legacy')
            || '|throttle=' || COALESCE(s.run_config->>'throttle', 'legacy')
            || '|targetDomain=' || COALESCE(s.run_config->>'targetDomain', 'legacy')
            || '|control_domain=' || COALESCE(s.run_config->>'control_domain', 'legacy')
            || '|throttle_samples=' || COALESCE(s.run_config->>'throttle_samples', 'legacy')
            || '|throttle_interval=' || COALESCE(s.run_config->>'throttle_interval', 'legacy')
            || '|repeat_max_attempts=' || COALESCE(s.run_config->>'repeat_max_attempts', '1')
            || '|repeat_interval=' || COALESCE(s.run_config->>'repeat_interval', 'legacy')
            || '|repeat_rate_limit=' || COALESCE(s.run_config->>'repeat_rate_limit', 'legacy') AS measurement_profile,
        r.verdict,
        COALESCE(NULLIF(s.source_provider_label, ''), 'unknown') AS provider_label,
        s.source_asn,
        COALESCE(NULLIF(s.measurement_quality, ''), 'unknown') AS measurement_quality,
        CASE
            WHEN s.measurement_quality = 'potentially_unreliable' THEN 'INDETERMINATE'
            WHEN r.verdict = 'OK' THEN 'NORMAL'
            WHEN r.verdict IN (
                'SNI_BLOCK_SUSPECTED',
                'TLS_FINGERPRINT_SUSPECTED',
                'TLS_BLOCK_SUSPECTED',
                'HTTP_BLOCKPAGE'
            ) THEN 'SUSPECTED'
            WHEN r.verdict = 'PORT_CLOSED' THEN 'PORT_CLOSED'
            ELSE 'INDETERMINATE'
        END AS outcome_class
    FROM results r
    JOIN scans s ON s.id = r.scan_id
    JOIN agents a ON a.id = s.agent_id
    WHERE r.time > NOW() - INTERVAL '24 hours'
      AND r.verdict <> ''
    ORDER BY
        r.ip, r.port, s.agent_id,
        COALESCE(NULLIF(r.methodology_version, ''), 'legacy'),
        COALESCE(s.run_config->>'probe', 'legacy')
            || '|timeout=' || COALESCE(s.run_config->>'timeout', 'legacy')
            || '|workers=' || COALESCE(s.run_config->>'workers', 'legacy')
            || '|dpi=' || COALESCE(s.run_config->>'dpi', 'legacy')
            || '|throttle=' || COALESCE(s.run_config->>'throttle', 'legacy')
            || '|targetDomain=' || COALESCE(s.run_config->>'targetDomain', 'legacy')
            || '|control_domain=' || COALESCE(s.run_config->>'control_domain', 'legacy')
            || '|throttle_samples=' || COALESCE(s.run_config->>'throttle_samples', 'legacy')
            || '|throttle_interval=' || COALESCE(s.run_config->>'throttle_interval', 'legacy')
            || '|repeat_max_attempts=' || COALESCE(s.run_config->>'repeat_max_attempts', '1')
            || '|repeat_interval=' || COALESCE(s.run_config->>'repeat_interval', 'legacy')
            || '|repeat_rate_limit=' || COALESCE(s.run_config->>'repeat_rate_limit', 'legacy'),
        r.time DESC,
        s.id DESC
),
counts AS (
    SELECT
        ip,
        port,
        methodology_version,
        measurement_profile,
        COUNT(*) AS vantages,
        COUNT(*) FILTER (WHERE outcome_class = 'NORMAL') AS ok_vantages,
        COUNT(*) FILTER (WHERE outcome_class = 'SUSPECTED') AS suspected_vantages,
        COUNT(*) FILTER (WHERE outcome_class = 'PORT_CLOSED') AS port_closed_vantages,
        COUNT(*) FILTER (WHERE outcome_class = 'INDETERMINATE') AS indeterminate_vantages,
        COUNT(*) FILTER (WHERE measurement_quality = 'unknown') AS quality_unknown_vantages,
        COUNT(*) FILTER (WHERE outcome_class IN ('NORMAL', 'SUSPECTED', 'PORT_CLOSED')) AS conclusive_vantages,
        COUNT(DISTINCT NULLIF(provider_label, 'unknown')) AS provider_diversity,
        COUNT(DISTINCT source_asn) AS asn_diversity,
        string_agg(
            agent || '=' || verdict || '[' || measurement_quality || ']',
            ', ' ORDER BY agent
        ) AS detail
    FROM latest
    GROUP BY ip, port, methodology_version, measurement_profile
),
agreement AS (
    SELECT *,
        GREATEST(ok_vantages, suspected_vantages, port_closed_vantages) AS agreement_vantages
    FROM counts
)
SELECT
    ip,
    port,
    vantages,
    ok_vantages,
    detail,
    methodology_version,
    measurement_profile,
    suspected_vantages,
    port_closed_vantages,
    indeterminate_vantages,
    quality_unknown_vantages,
    conclusive_vantages,
    agreement_vantages,
    conclusive_vantages - agreement_vantages AS disagreement_vantages,
    COALESCE((agreement_vantages * 100.0 / NULLIF(conclusive_vantages, 0))::double precision, 0) AS agreement_rate,
    provider_diversity,
    asn_diversity,
    CASE
        WHEN provider_diversity >= 2 AND asn_diversity >= 2 THEN 'multiple_providers_and_asns'
        WHEN provider_diversity >= 2 OR asn_diversity >= 2 THEN 'partial_network_diversity'
        ELSE 'shared_or_unknown_network'
    END AS independence_hint
FROM agreement
WHERE vantages >= 2
ORDER BY disagreement_vantages DESC, vantages DESC, ip, port, methodology_version, measurement_profile;
