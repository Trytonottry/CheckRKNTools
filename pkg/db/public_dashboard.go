package db

import (
	"context"
	"fmt"
	"time"
)

// PublicDashboardOverview contains aggregate-only counters suitable for public
// display. It intentionally excludes agent identifiers, hostnames and IPs.
type PublicDashboardOverview struct {
	ScansTotal       int64     `json:"scans_total"`
	ResultsTotal     int64     `json:"results_total"`
	ActiveAgents     int64     `json:"active_agents"`
	CompletedJobs24h int64     `json:"completed_jobs_24h"`
	Anomalies24h     int64     `json:"anomalies_24h"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type PublicDashboardBucket struct {
	Time      time.Time `json:"time"`
	Results   int64     `json:"results"`
	Anomalies int64     `json:"anomalies"`
}

type PublicDashboardVerdict struct {
	Verdict string `json:"verdict"`
	Count   int64  `json:"count"`
}

type PublicDashboardProvider struct {
	Provider string `json:"provider"`
	Scans    int64  `json:"scans"`
}

// PublicOverview returns only coarse aggregate counters. No per-agent or
// per-target data is exposed through the public dashboard API.
func (s *TSDBStore) PublicOverview(ctx context.Context) (PublicDashboardOverview, error) {
	var out PublicDashboardOverview
	err := s.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*)
			 FROM scans WHERE agent_id IS NOT NULL),
			(SELECT COUNT(*)
			 FROM results r JOIN scans s ON s.id = r.scan_id WHERE s.agent_id IS NOT NULL),
			(SELECT COUNT(*)
			 FROM agents WHERE status = 'active' AND last_seen_at > NOW() - INTERVAL '24 hours'),
			(SELECT COUNT(*)
			 FROM scan_jobs
			 WHERE status = 'completed' AND completed_at > NOW() - INTERVAL '24 hours'
			   AND assigned_agent_id IS NOT NULL),
			(SELECT COUNT(*)
			 FROM results r JOIN scans s ON s.id = r.scan_id
			 WHERE r.time > NOW() - INTERVAL '24 hours'
			   AND r.verdict IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE') AND s.agent_id IS NOT NULL),
			COALESCE((SELECT MAX(time) FROM scans WHERE agent_id IS NOT NULL), NOW())
	`).Scan(&out.ScansTotal, &out.ResultsTotal, &out.ActiveAgents,
		&out.CompletedJobs24h, &out.Anomalies24h, &out.UpdatedAt)
	if err != nil {
		return out, fmt.Errorf("query public dashboard overview: %w", err)
	}
	return out, nil
}

// PublicTimeseries returns bounded time buckets. The caller must pass one of
// the server's fixed bucket intervals; this value is still a SQL parameter.
func (s *TSDBStore) PublicTimeseries(ctx context.Context, since time.Time, bucket string) ([]PublicDashboardBucket, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT time_bucket($1::interval, r.time) AS bucket,
		       COUNT(*) AS results,
		       COUNT(*) FILTER (WHERE r.verdict IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE')) AS anomalies
		FROM results r
		JOIN scans s ON s.id = r.scan_id
		WHERE r.time >= $2
		  AND s.agent_id IS NOT NULL
		GROUP BY bucket
		ORDER BY bucket
		LIMIT 1000
	`, bucket, since)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard timeseries: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardBucket, 0)
	for rows.Next() {
		var item PublicDashboardBucket
		if err := rows.Scan(&item.Time, &item.Results, &item.Anomalies); err != nil {
			return nil, fmt.Errorf("scan public dashboard timeseries: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public dashboard timeseries: %w", err)
	}
	return out, nil
}

func (s *TSDBStore) PublicVerdicts(ctx context.Context, since time.Time) ([]PublicDashboardVerdict, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.verdict, COUNT(*)
		FROM results r
		JOIN scans s ON s.id = r.scan_id
		WHERE r.time >= $1
		  AND r.verdict <> ''
		  AND s.agent_id IS NOT NULL
		GROUP BY r.verdict
		ORDER BY COUNT(*) DESC, r.verdict
		LIMIT 20
	`, since)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard verdicts: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardVerdict, 0)
	for rows.Next() {
		var item PublicDashboardVerdict
		if err := rows.Scan(&item.Verdict, &item.Count); err != nil {
			return nil, fmt.Errorf("scan public dashboard verdict: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public dashboard verdicts: %w", err)
	}
	return out, nil
}

// PublicProviders returns provider groups with measurements from registered agents.
func (s *TSDBStore) PublicProviders(ctx context.Context, since time.Time) ([]PublicDashboardProvider, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT source_provider_label, COUNT(*)
		FROM scans
		WHERE time >= $1
		  AND source_provider_label <> ''
		  AND agent_id IS NOT NULL
		GROUP BY source_provider_label
		ORDER BY COUNT(*) DESC, source_provider_label
		LIMIT 10
	`, since)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard providers: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardProvider, 0)
	for rows.Next() {
		var item PublicDashboardProvider
		if err := rows.Scan(&item.Provider, &item.Scans); err != nil {
			return nil, fmt.Errorf("scan public dashboard provider: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public dashboard providers: %w", err)
	}
	return out, nil
}

// PublicDashboardComparison describes provider-level verdict aggregates. A
// provider/verdict pair is returned when at least one registered agent
// contributed measurements to that pair.
type PublicDashboardComparison struct {
	Provider     string  `json:"provider"`
	Verdict      string  `json:"verdict"`
	Agents       int64   `json:"agents"`
	Measurements int64   `json:"measurements"`
	Share        float64 `json:"share_percent"`
}

// PublicProviderComparison compares classified outcomes across provider
// cohorts without exposing agent identifiers, source addresses or targets.
func (s *TSDBStore) PublicProviderComparison(ctx context.Context, since time.Time) ([]PublicDashboardComparison, error) {
	rows, err := s.pool.Query(ctx, `
		WITH eligible_providers AS (
			SELECT source_provider_label AS provider
			FROM scans
			WHERE time >= $1
			  AND source_provider_label <> ''
			  AND agent_id IS NOT NULL
			GROUP BY source_provider_label
		),
		provider_totals AS (
			SELECT s.source_provider_label AS provider, COUNT(*) AS total
			FROM scans s
			JOIN eligible_providers ep ON ep.provider = s.source_provider_label
			JOIN results r ON r.scan_id = s.id
			WHERE s.time >= $1 AND s.agent_id IS NOT NULL AND r.verdict <> ''
			GROUP BY s.source_provider_label
		),
		provider_verdicts AS (
			SELECT s.source_provider_label AS provider, r.verdict,
			       COUNT(DISTINCT s.agent_id) AS agents, COUNT(*) AS measurements
			FROM scans s
			JOIN eligible_providers ep ON ep.provider = s.source_provider_label
			JOIN results r ON r.scan_id = s.id
			WHERE s.time >= $1
			  AND s.agent_id IS NOT NULL
			  AND r.verdict <> ''
			GROUP BY s.source_provider_label, r.verdict
		)
		SELECT pv.provider, pv.verdict, pv.agents, pv.measurements,
		       ROUND(pv.measurements * 100.0 / NULLIF(pt.total, 0), 1)
		FROM provider_verdicts pv
		JOIN provider_totals pt ON pt.provider = pv.provider
		ORDER BY pv.provider, pv.measurements DESC, pv.verdict
		LIMIT 100
	`, since)
	if err != nil {
		return nil, fmt.Errorf("query public provider comparison: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardComparison, 0)
	for rows.Next() {
		var item PublicDashboardComparison
		if err := rows.Scan(&item.Provider, &item.Verdict, &item.Agents, &item.Measurements, &item.Share); err != nil {
			return nil, fmt.Errorf("scan public provider comparison: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public provider comparison: %w", err)
	}
	return out, nil
}

// PublicDashboardHeatmapCell is an aggregate count for a UTC weekday/hour cell.
type PublicDashboardHeatmapCell struct {
	Weekday   int   `json:"weekday"`
	Hour      int   `json:"hour"`
	Results   int64 `json:"results"`
	Anomalies int64 `json:"anomalies"`
}

// PublicDashboardProviderAnomalies summarizes anomaly volume and its leading
// non-OK verdict for each provider, without exposing agent or target details.
type PublicDashboardProviderAnomalies struct {
	Provider        string  `json:"provider"`
	Measurements    int64   `json:"measurements"`
	Anomalies       int64   `json:"anomalies"`
	AnomalyRate     float64 `json:"anomaly_rate_percent"`
	TopVerdict      string  `json:"top_verdict"`
	TopVerdictCount int64   `json:"top_verdict_count"`
}

func (s *TSDBStore) PublicDashboardHeatmap(ctx context.Context, from, to time.Time, provider string) ([]PublicDashboardHeatmapCell, error) {
	rows, err := s.pool.Query(ctx, `
		WITH slots AS (
			SELECT d.weekday, h.hour
			FROM generate_series(0, 6) AS d(weekday)
			CROSS JOIN generate_series(0, 23) AS h(hour)
		),
		measurements AS (
			SELECT EXTRACT(DOW FROM r.time AT TIME ZONE 'UTC')::int AS weekday,
			       EXTRACT(HOUR FROM r.time AT TIME ZONE 'UTC')::int AS hour,
			       COUNT(*) AS results,
			       COUNT(*) FILTER (WHERE r.verdict IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE')) AS anomalies
			FROM results r
			JOIN scans s ON s.id = r.scan_id
			WHERE r.time >= $1 AND r.time < $2
			  AND s.agent_id IS NOT NULL
			  AND ($3 = '' OR s.source_provider_label = $3)
			GROUP BY weekday, hour
		)
		SELECT slots.weekday, slots.hour,
		       COALESCE(measurements.results, 0),
		       COALESCE(measurements.anomalies, 0)
		FROM slots
		LEFT JOIN measurements USING (weekday, hour)
		ORDER BY slots.weekday, slots.hour
	`, from, to, provider)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard activity heatmap: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardHeatmapCell, 0, 168)
	for rows.Next() {
		var item PublicDashboardHeatmapCell
		if err := rows.Scan(&item.Weekday, &item.Hour, &item.Results, &item.Anomalies); err != nil {
			return nil, fmt.Errorf("scan public dashboard activity heatmap: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public dashboard activity heatmap: %w", err)
	}
	return out, nil
}

func (s *TSDBStore) PublicDashboardProviderAnomalies(ctx context.Context, from, to time.Time, provider string) ([]PublicDashboardProviderAnomalies, error) {
	rows, err := s.pool.Query(ctx, `
		WITH provider_totals AS (
			SELECT s.source_provider_label AS provider,
			       COUNT(*) AS measurements,
			       COUNT(*) FILTER (WHERE r.verdict IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE')) AS anomalies
			FROM results r
			JOIN scans s ON s.id = r.scan_id
			WHERE r.time >= $1 AND r.time < $2
			  AND s.agent_id IS NOT NULL
			  AND s.source_provider_label <> ''
			  AND ($3 = '' OR s.source_provider_label = $3)
			GROUP BY s.source_provider_label
		),
		anomaly_verdicts AS (
			SELECT s.source_provider_label AS provider, r.verdict, COUNT(*) AS count
			FROM results r
			JOIN scans s ON s.id = r.scan_id
			WHERE r.time >= $1 AND r.time < $2
			  AND s.agent_id IS NOT NULL
			  AND s.source_provider_label <> ''
			  AND r.verdict IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE')
			  AND ($3 = '' OR s.source_provider_label = $3)
			GROUP BY s.source_provider_label, r.verdict
		),
		ranked_verdicts AS (
			SELECT provider, verdict, count,
			       ROW_NUMBER() OVER (PARTITION BY provider ORDER BY count DESC, verdict) AS rank
			FROM anomaly_verdicts
		)
		SELECT totals.provider, totals.measurements, totals.anomalies,
		       ROUND(totals.anomalies * 100.0 / NULLIF(totals.measurements, 0), 2),
		       COALESCE(ranked.verdict, ''),
		       COALESCE(ranked.count, 0)
		FROM provider_totals totals
		LEFT JOIN ranked_verdicts ranked
		  ON ranked.provider = totals.provider AND ranked.rank = 1
		ORDER BY totals.anomalies DESC, totals.provider
		LIMIT 100
	`, from, to, provider)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard provider anomalies: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardProviderAnomalies, 0)
	for rows.Next() {
		var item PublicDashboardProviderAnomalies
		if err := rows.Scan(&item.Provider, &item.Measurements, &item.Anomalies, &item.AnomalyRate, &item.TopVerdict, &item.TopVerdictCount); err != nil {
			return nil, fmt.Errorf("scan public dashboard provider anomalies: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public dashboard provider anomalies: %w", err)
	}
	return out, nil
}

// PublicDashboardAnalytics contains only aggregate values and provider labels.
// It is bounded by the requested time interval and never returns agent or target identifiers.
type PublicDashboardAnalytics struct {
	Items     []PublicDashboardBucket `json:"items"`
	Providers []string                `json:"providers"`
}

func (s *TSDBStore) PublicDashboardAnalytics(ctx context.Context, from, to time.Time, bucket, provider string) (PublicDashboardAnalytics, error) {
	var out PublicDashboardAnalytics
	providerRows, err := s.pool.Query(ctx, `
		SELECT source_provider_label
		FROM scans
		WHERE time >= $1 AND time < $2
		  AND agent_id IS NOT NULL
		  AND source_provider_label <> ''
		GROUP BY source_provider_label
		ORDER BY source_provider_label
		LIMIT 100
	`, from, to)
	if err != nil {
		return out, fmt.Errorf("query public dashboard provider options: %w", err)
	}
	out.Providers = make([]string, 0)
	for providerRows.Next() {
		var name string
		if err := providerRows.Scan(&name); err != nil {
			providerRows.Close()
			return out, fmt.Errorf("scan public dashboard provider option: %w", err)
		}
		out.Providers = append(out.Providers, name)
	}
	if err := providerRows.Err(); err != nil {
		providerRows.Close()
		return out, fmt.Errorf("iterate public dashboard provider options: %w", err)
	}
	providerRows.Close()

	rows, err := s.pool.Query(ctx, `
		WITH buckets AS (
			SELECT generate_series(
				time_bucket($1::interval, $2::timestamptz),
				time_bucket($1::interval, $3::timestamptz - INTERVAL '1 microsecond'),
				$1::interval
			) AS bucket
		),
		measurements AS (
			SELECT time_bucket($1::interval, r.time) AS bucket,
			       COUNT(*) AS results,
			       COUNT(*) FILTER (WHERE r.verdict IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE')) AS anomalies
			FROM results r
			JOIN scans s ON s.id = r.scan_id
			WHERE r.time >= $2 AND r.time < $3
			  AND s.agent_id IS NOT NULL
			  AND ($4 = '' OR s.source_provider_label = $4)
			GROUP BY bucket
		)
		SELECT b.bucket,
		       COALESCE(m.results, 0),
		       COALESCE(m.anomalies, 0)
		FROM buckets b
		LEFT JOIN measurements m ON m.bucket = b.bucket
		ORDER BY b.bucket
		LIMIT 2000
	`, bucket, from, to, provider)
	if err != nil {
		return out, fmt.Errorf("query public dashboard analytics: %w", err)
	}
	defer rows.Close()
	out.Items = make([]PublicDashboardBucket, 0)
	for rows.Next() {
		var item PublicDashboardBucket
		if err := rows.Scan(&item.Time, &item.Results, &item.Anomalies); err != nil {
			return out, fmt.Errorf("scan public dashboard analytics: %w", err)
		}
		out.Items = append(out.Items, item)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("iterate public dashboard analytics: %w", err)
	}
	return out, nil
}

func (s *TSDBStore) PublicDashboardVerdictsFiltered(ctx context.Context, from, to time.Time, provider string) ([]PublicDashboardVerdict, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.verdict, COUNT(*)
		FROM results r
		JOIN scans s ON s.id = r.scan_id
		WHERE r.time >= $1 AND r.time < $2
		  AND r.verdict <> ''
		  AND s.agent_id IS NOT NULL
		  AND ($3 = '' OR s.source_provider_label = $3)
		GROUP BY r.verdict
		ORDER BY COUNT(*) DESC, r.verdict
		LIMIT 20
	`, from, to, provider)
	if err != nil {
		return nil, fmt.Errorf("query filtered public dashboard verdicts: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardVerdict, 0)
	for rows.Next() {
		var item PublicDashboardVerdict
		if err := rows.Scan(&item.Verdict, &item.Count); err != nil {
			return nil, fmt.Errorf("scan filtered public dashboard verdict: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate filtered public dashboard verdicts: %w", err)
	}
	return out, nil
}

func (s *TSDBStore) PublicDashboardProvidersFiltered(ctx context.Context, from, to time.Time, provider string) ([]PublicDashboardProvider, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT source_provider_label, COUNT(*)
		FROM scans
		WHERE time >= $1 AND time < $2
		  AND source_provider_label <> ''
		  AND agent_id IS NOT NULL
		  AND ($3 = '' OR source_provider_label = $3)
		GROUP BY source_provider_label
		ORDER BY COUNT(*) DESC, source_provider_label
		LIMIT 100
	`, from, to, provider)
	if err != nil {
		return nil, fmt.Errorf("query filtered public dashboard providers: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardProvider, 0)
	for rows.Next() {
		var item PublicDashboardProvider
		if err := rows.Scan(&item.Provider, &item.Scans); err != nil {
			return nil, fmt.Errorf("scan filtered public dashboard provider: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate filtered public dashboard providers: %w", err)
	}
	return out, nil
}

func (s *TSDBStore) PublicDashboardComparisonFiltered(ctx context.Context, from, to time.Time, provider string) ([]PublicDashboardComparison, error) {
	rows, err := s.pool.Query(ctx, `
		WITH provider_totals AS (
			SELECT s.source_provider_label AS provider, COUNT(*) AS total
			FROM scans s
			JOIN results r ON r.scan_id = s.id
			WHERE s.time >= $1 AND s.time < $2
			  AND s.agent_id IS NOT NULL
			  AND s.source_provider_label <> ''
			  AND r.verdict <> ''
			  AND ($3 = '' OR s.source_provider_label = $3)
			GROUP BY s.source_provider_label
		),
		provider_verdicts AS (
			SELECT s.source_provider_label AS provider, r.verdict,
			       COUNT(DISTINCT s.agent_id) AS agents, COUNT(*) AS measurements
			FROM scans s
			JOIN results r ON r.scan_id = s.id
			WHERE s.time >= $1 AND s.time < $2
			  AND s.agent_id IS NOT NULL
			  AND s.source_provider_label <> ''
			  AND r.verdict <> ''
			  AND ($3 = '' OR s.source_provider_label = $3)
			GROUP BY s.source_provider_label, r.verdict
		)
		SELECT pv.provider, pv.verdict, pv.agents, pv.measurements,
		       ROUND(pv.measurements * 100.0 / NULLIF(pt.total, 0), 1)
		FROM provider_verdicts pv
		JOIN provider_totals pt ON pt.provider = pv.provider
		ORDER BY pv.provider, pv.measurements DESC, pv.verdict
		LIMIT 500
	`, from, to, provider)
	if err != nil {
		return nil, fmt.Errorf("query filtered public provider comparison: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardComparison, 0)
	for rows.Next() {
		var item PublicDashboardComparison
		if err := rows.Scan(&item.Provider, &item.Verdict, &item.Agents, &item.Measurements, &item.Share); err != nil {
			return nil, fmt.Errorf("scan filtered public provider comparison: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate filtered public provider comparison: %w", err)
	}
	return out, nil
}

type PublicDashboardMethodologyQuality struct {
	MethodologyVersion          string  `json:"methodology_version"`
	Measurements                int64   `json:"measurements"`
	Suspected                   int64   `json:"suspected"`
	NetworkErrors               int64   `json:"network_errors"`
	Indeterminate               int64   `json:"indeterminate"`
	PotentiallyUnreliable       int64   `json:"potentially_unreliable"`
	PortClosed                  int64   `json:"port_closed"`
	ControlHealthy              int64   `json:"control_healthy"`
	ControlDegraded             int64   `json:"control_degraded"`
	ControlUnavailable          int64   `json:"control_unavailable"`
	ControlUnknown              int64   `json:"control_unknown"`
	RepeatedMeasurements        int64   `json:"repeated_measurements"`
	RepeatStable                int64   `json:"repeat_stable"`
	RepeatUnstable              int64   `json:"repeat_unstable"`
	RepeatIndeterminate         int64   `json:"repeat_indeterminate"`
	CrossVantageGroups          int64   `json:"cross_vantage_groups"`
	CrossVantageSamples         int64   `json:"cross_vantage_samples"`
	CrossVantageAgreement       int64   `json:"cross_vantage_agreement"`
	CrossVantageDisagreement    int64   `json:"cross_vantage_disagreement"`
	CrossVantageIndeterminate   int64   `json:"cross_vantage_indeterminate"`
	CrossVantageAgreementRate   float64 `json:"cross_vantage_agreement_rate"`
}

// PublicDashboardMethodologyQuality keeps aggregates separated by the
// methodology version that produced each observation.
func (s *TSDBStore) PublicDashboardMethodologyQuality(ctx context.Context, from, to time.Time, provider string) ([]PublicDashboardMethodologyQuality, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(NULLIF(r.methodology_version, ''), 'legacy') AS methodology_version,
			COUNT(*) AS measurements,
			COUNT(*) FILTER (WHERE r.verdict IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE')) AS suspected,
			COUNT(*) FILTER (
				WHERE COALESCE(s.measurement_quality, '') <> 'potentially_unreliable'
				  AND COALESCE(r.verdict, '') NOT IN ('SNI_BLOCK_SUSPECTED', 'TLS_FINGERPRINT_SUSPECTED', 'TLS_BLOCK_SUSPECTED', 'HTTP_BLOCKPAGE', 'INDETERMINATE', 'UNSTABLE', 'PORT_CLOSED', 'OK')
				  AND (COALESCE(r.error_type, '') <> '' OR r.verdict IN ('UNREACHABLE', 'TLS_UNAVAILABLE', 'DOWN', 'TIMEOUT', 'DNS_ERROR'))
			) AS network_errors,
			COUNT(*) FILTER (WHERE r.verdict IN ('INDETERMINATE', 'UNSTABLE') OR s.measurement_quality = 'potentially_unreliable') AS indeterminate,
			COUNT(*) FILTER (WHERE s.measurement_quality = 'potentially_unreliable') AS potentially_unreliable,
			COUNT(*) FILTER (WHERE r.verdict = 'PORT_CLOSED') AS port_closed
		FROM results r
		JOIN scans s ON s.id = r.scan_id
		WHERE r.time >= $1 AND r.time < $2
		  AND s.agent_id IS NOT NULL
		  AND ($3 = '' OR s.source_provider_label = $3)
		GROUP BY 1
		ORDER BY 1
	`, from, to, provider)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard methodology quality: %w", err)
	}
	defer rows.Close()
	out := make([]PublicDashboardMethodologyQuality, 0)
	index := make(map[string]int)
	for rows.Next() {
		var item PublicDashboardMethodologyQuality
		if err := rows.Scan(&item.MethodologyVersion, &item.Measurements, &item.Suspected,
			&item.NetworkErrors, &item.Indeterminate, &item.PotentiallyUnreliable, &item.PortClosed); err != nil {
			return nil, fmt.Errorf("scan public dashboard methodology quality: %w", err)
		}
		index[item.MethodologyVersion] = len(out)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate public dashboard methodology quality: %w", err)
	}
	rows.Close()

	controlRows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(NULLIF(r.methodology_version, ''), 'legacy') AS methodology_version,
			COUNT(DISTINCT s.id) FILTER (WHERE s.control_health = 'healthy') AS control_healthy,
			COUNT(DISTINCT s.id) FILTER (WHERE s.control_health = 'degraded') AS control_degraded,
			COUNT(DISTINCT s.id) FILTER (WHERE s.control_health = 'unavailable') AS control_unavailable,
			COUNT(DISTINCT s.id) FILTER (WHERE COALESCE(s.control_health, 'unknown') NOT IN ('healthy', 'degraded', 'unavailable')) AS control_unknown
		FROM results r
		JOIN scans s ON s.id = r.scan_id
		WHERE r.time >= $1 AND r.time < $2
		  AND s.agent_id IS NOT NULL
		  AND ($3 = '' OR s.source_provider_label = $3)
		GROUP BY 1
	`, from, to, provider)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard control health: %w", err)
	}
	for controlRows.Next() {
		var version string
		var item PublicDashboardMethodologyQuality
		if err := controlRows.Scan(&version, &item.ControlHealthy, &item.ControlDegraded,
			&item.ControlUnavailable, &item.ControlUnknown); err != nil {
			controlRows.Close()
			return nil, fmt.Errorf("scan public dashboard control health: %w", err)
		}
		if i, ok := index[version]; ok {
			out[i].ControlHealthy = item.ControlHealthy
			out[i].ControlDegraded = item.ControlDegraded
			out[i].ControlUnavailable = item.ControlUnavailable
			out[i].ControlUnknown = item.ControlUnknown
		}
	}
	if err := controlRows.Err(); err != nil {
		controlRows.Close()
		return nil, fmt.Errorf("iterate public dashboard control health: %w", err)
	}
	controlRows.Close()

	// Repeat stability is sampled over the latest 24 hours to keep JSONB
	// inspection bounded even when the dashboard date filter spans a year.
	repeatRows, err := s.pool.Query(ctx, `
		SELECT
			COALESCE(NULLIF(r.methodology_version, ''), 'legacy') AS methodology_version,
			COUNT(*) FILTER (WHERE repeated.attempts > 1) AS repeated_measurements,
			COUNT(*) FILTER (WHERE repeated.attempts > 1 AND (repeated.successes = 0 OR repeated.successes = repeated.attempts)) AS repeat_stable,
			COUNT(*) FILTER (WHERE repeated.attempts > 1 AND repeated.successes > 0 AND repeated.successes < repeated.attempts) AS repeat_unstable,
			COUNT(*) FILTER (WHERE repeated.attempts > 1 AND r.verdict = 'INDETERMINATE') AS repeat_indeterminate
		FROM results r
		JOIN scans s ON s.id = r.scan_id
		CROSS JOIN LATERAL (
			SELECT
				COUNT(*) AS attempts,
				COUNT(*) FILTER (WHERE COALESCE((observation.value->'tcp'->>'success')::boolean, FALSE)) AS successes
			FROM jsonb_array_elements(COALESCE(r.observations->'observations', '[]'::jsonb)) AS observation(value)
			WHERE observation.value->>'protocol' = 'tcp'
			  AND CASE
				WHEN COALESCE(observation.value->'tcp'->>'attempt', '0') ~ '^[0-9]+
		WHERE r.time >= NOW() - INTERVAL '24 hours'
		  AND r.time < NOW()
		  AND s.agent_id IS NOT NULL
		GROUP BY 1
	`)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard repeat stability: %w", err)
	}
	for repeatRows.Next() {
		var version string
		var item PublicDashboardMethodologyQuality
		if err := repeatRows.Scan(&version, &item.RepeatedMeasurements, &item.RepeatStable,
			&item.RepeatUnstable, &item.RepeatIndeterminate); err != nil {
			repeatRows.Close()
			return nil, fmt.Errorf("scan public dashboard repeat stability: %w", err)
		}
		if i, ok := index[version]; ok {
			out[i].RepeatedMeasurements = item.RepeatedMeasurements
			out[i].RepeatStable = item.RepeatStable
			out[i].RepeatUnstable = item.RepeatUnstable
			out[i].RepeatIndeterminate = item.RepeatIndeterminate
		}
	}
	if err := repeatRows.Err(); err != nil {
		repeatRows.Close()
		return nil, fmt.Errorf("iterate public dashboard repeat stability: %w", err)
	}
	repeatRows.Close()

	vantageRows, err := s.pool.Query(ctx, `
		SELECT methodology_version, COUNT(*), COALESCE(SUM(vantages), 0),
		       COALESCE(SUM(agreement_vantages), 0), COALESCE(SUM(disagreement_vantages), 0),
		       COALESCE(SUM(indeterminate_vantages), 0)
		FROM vantage_comparison
		GROUP BY methodology_version
	`)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard cross-vantage quality: %w", err)
	}
	for vantageRows.Next() {
		var version string
		var item PublicDashboardMethodologyQuality
		if err := vantageRows.Scan(&version, &item.CrossVantageGroups, &item.CrossVantageSamples,
			&item.CrossVantageAgreement, &item.CrossVantageDisagreement,
			&item.CrossVantageIndeterminate); err != nil {
			vantageRows.Close()
			return nil, fmt.Errorf("scan public dashboard cross-vantage quality: %w", err)
		}
		if i, ok := index[version]; ok {
			out[i].CrossVantageGroups = item.CrossVantageGroups
			out[i].CrossVantageSamples = item.CrossVantageSamples
			out[i].CrossVantageAgreement = item.CrossVantageAgreement
			out[i].CrossVantageDisagreement = item.CrossVantageDisagreement
			out[i].CrossVantageIndeterminate = item.CrossVantageIndeterminate
			total := item.CrossVantageAgreement + item.CrossVantageDisagreement
			if total > 0 {
				out[i].CrossVantageAgreementRate = float64(item.CrossVantageAgreement) * 100 / float64(total)
			}
		}
	}
	if err := vantageRows.Err(); err != nil {
		vantageRows.Close()
		return nil, fmt.Errorf("iterate public dashboard cross-vantage quality: %w", err)
	}
	vantageRows.Close()
	return out, nil
}

				THEN COALESCE(observation.value->'tcp'->>'attempt', '0')::int >= 1
				ELSE FALSE
			  END
		) repeated
		WHERE r.time >= NOW() - INTERVAL '24 hours'
		  AND r.time < NOW()
		  AND s.agent_id IS NOT NULL
		GROUP BY 1
	`)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard repeat stability: %w", err)
	}
	for repeatRows.Next() {
		var version string
		var item PublicDashboardMethodologyQuality
		if err := repeatRows.Scan(&version, &item.RepeatedMeasurements, &item.RepeatStable,
			&item.RepeatUnstable, &item.RepeatIndeterminate); err != nil {
			repeatRows.Close()
			return nil, fmt.Errorf("scan public dashboard repeat stability: %w", err)
		}
		if i, ok := index[version]; ok {
			out[i].RepeatedMeasurements = item.RepeatedMeasurements
			out[i].RepeatStable = item.RepeatStable
			out[i].RepeatUnstable = item.RepeatUnstable
			out[i].RepeatIndeterminate = item.RepeatIndeterminate
		}
	}
	if err := repeatRows.Err(); err != nil {
		repeatRows.Close()
		return nil, fmt.Errorf("iterate public dashboard repeat stability: %w", err)
	}
	repeatRows.Close()

	vantageRows, err := s.pool.Query(ctx, `
		SELECT methodology_version, COUNT(*), COALESCE(SUM(vantages), 0),
		       COALESCE(SUM(agreement_vantages), 0), COALESCE(SUM(disagreement_vantages), 0),
		       COALESCE(SUM(indeterminate_vantages), 0)
		FROM vantage_comparison
		GROUP BY methodology_version
	`)
	if err != nil {
		return nil, fmt.Errorf("query public dashboard cross-vantage quality: %w", err)
	}
	for vantageRows.Next() {
		var version string
		var item PublicDashboardMethodologyQuality
		if err := vantageRows.Scan(&version, &item.CrossVantageGroups, &item.CrossVantageSamples,
			&item.CrossVantageAgreement, &item.CrossVantageDisagreement,
			&item.CrossVantageIndeterminate); err != nil {
			vantageRows.Close()
			return nil, fmt.Errorf("scan public dashboard cross-vantage quality: %w", err)
		}
		if i, ok := index[version]; ok {
			out[i].CrossVantageGroups = item.CrossVantageGroups
			out[i].CrossVantageSamples = item.CrossVantageSamples
			out[i].CrossVantageAgreement = item.CrossVantageAgreement
			out[i].CrossVantageDisagreement = item.CrossVantageDisagreement
			out[i].CrossVantageIndeterminate = item.CrossVantageIndeterminate
			total := item.CrossVantageAgreement + item.CrossVantageDisagreement
			if total > 0 {
				out[i].CrossVantageAgreementRate = float64(item.CrossVantageAgreement) * 100 / float64(total)
			}
		}
	}
	if err := vantageRows.Err(); err != nil {
		vantageRows.Close()
		return nil, fmt.Errorf("iterate public dashboard cross-vantage quality: %w", err)
	}
	vantageRows.Close()
	return out, nil
}
