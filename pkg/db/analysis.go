package db

import (
	"context"
	"fmt"
	"time"
)

// VantageDiff is a target that only some agents can reach normally.
type VantageDiff struct {
	IP                     string
	Port                   int
	Vantages               int64
	OKVantages             int64
	Detail                 string
	MethodologyVersion     string
	MeasurementProfile     string
	SuspectedVantages      int64
	PortClosedVantages     int64
	IndeterminateVantages  int64
	QualityUnknownVantages int64
	ConclusiveVantages     int64
	AgreementVantages      int64
	DisagreementVantages   int64
	AgreementRate          float64
	ProviderDiversity      int64
	ASNDiversity           int64
	IndependenceHint       string
}

func (s *TSDBStore) CompareVantages(ctx context.Context, limit int) ([]VantageDiff, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT ip, port, vantages, ok_vantages, detail,
			methodology_version, measurement_profile, suspected_vantages, port_closed_vantages,
			indeterminate_vantages, quality_unknown_vantages, conclusive_vantages,
			agreement_vantages, disagreement_vantages, agreement_rate,
			provider_diversity, asn_diversity, independence_hint
		FROM vantage_comparison
		ORDER BY disagreement_vantages DESC, vantages DESC, ip, port, methodology_version, measurement_profile
		LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("compare vantages: %w", err)
	}
	defer rows.Close()
	var result []VantageDiff
	for rows.Next() {
		var d VantageDiff
		if err := rows.Scan(
			&d.IP, &d.Port, &d.Vantages, &d.OKVantages, &d.Detail,
			&d.MethodologyVersion, &d.MeasurementProfile, &d.SuspectedVantages, &d.PortClosedVantages,
			&d.IndeterminateVantages, &d.QualityUnknownVantages, &d.ConclusiveVantages,
			&d.AgreementVantages, &d.DisagreementVantages, &d.AgreementRate,
			&d.ProviderDiversity, &d.ASNDiversity, &d.IndependenceHint,
		); err != nil {
			return nil, fmt.Errorf("scan vantage row: %w", err)
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

// Metric is one labelled gauge.
type Metric struct {
	Name, Label, Value string
	Count              int64
}

func (s *TSDBStore) Metrics(ctx context.Context) ([]Metric, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT 'checkrkn_agents', 'status', status, COUNT(*) FROM agents GROUP BY status
		UNION ALL
		SELECT 'checkrkn_jobs', 'status', status, COUNT(*) FROM scan_jobs GROUP BY status
		UNION ALL
		SELECT 'checkrkn_results_last_hour', 'verdict', verdict, COUNT(*) FROM results
		WHERE time > NOW() - INTERVAL '1 hour' AND verdict <> '' GROUP BY verdict`)
	if err != nil {
		return nil, fmt.Errorf("query metrics: %w", err)
	}
	defer rows.Close()
	var result []Metric
	for rows.Next() {
		var m Metric
		if err := rows.Scan(&m.Name, &m.Label, &m.Value, &m.Count); err != nil {
			return nil, fmt.Errorf("scan metric: %w", err)
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

// AgentPerformanceProfile summarizes completed methodology-v2 scan throughput
// for a comparable hardware, workload and network profile.
type AgentPerformanceProfile struct {
	ProfileKey        string
	Samples           int64
	Agents            int64
	P50TargetsPerSec  float64
	P95TargetsPerSec  float64
	LastObservedAt    time.Time
	SufficientSamples bool
}

// AgentPerformanceProfiles returns bounded, aggregate benchmark observations.
// Potentially unreliable measurement intervals and non-v2 scans are excluded.
func (s *TSDBStore) AgentPerformanceProfiles(ctx context.Context, since time.Time, limit int) ([]AgentPerformanceProfile, error) {
	if since.IsZero() {
		since = time.Now().UTC().Add(-30 * 24 * time.Hour)
	}
	if limit < 1 || limit > 500 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		SELECT
			s.run_config->>'performance_profile_key' AS profile_key,
			COUNT(*) AS samples,
			COUNT(DISTINCT s.agent_id) AS agents,
			percentile_cont(0.50) WITHIN GROUP (
				ORDER BY (s.run_config->>'performance_targets_per_second')::double precision
			) AS p50_targets_per_second,
			percentile_cont(0.95) WITHIN GROUP (
				ORDER BY (s.run_config->>'performance_targets_per_second')::double precision
			) AS p95_targets_per_second,
			MAX(s.time) AS last_observed_at
		FROM scans s
		WHERE s.agent_id IS NOT NULL
		  AND s.time >= $1
		  AND s.measurement_quality = 'normal'
		  AND s.run_config->>'performance_sample_version' = '1'
		  AND s.run_config->>'performance_profile_key' <> ''
		  AND s.run_config->>'performance_targets_per_second' ~ '^[0-9]+(\\.[0-9]+)?$'
		  AND (s.run_config->>'performance_targets_per_second')::double precision > 0
		  AND EXISTS (
			SELECT 1 FROM results r
			WHERE r.scan_id = s.id AND r.methodology_version = 'methodology-v2'
		  )
		GROUP BY s.run_config->>'performance_profile_key'
		ORDER BY samples DESC, profile_key
		LIMIT $2
	`, since.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("query agent performance profiles: %w", err)
	}
	defer rows.Close()
	profiles := make([]AgentPerformanceProfile, 0)
	for rows.Next() {
		var profile AgentPerformanceProfile
		if err := rows.Scan(
			&profile.ProfileKey, &profile.Samples, &profile.Agents,
			&profile.P50TargetsPerSec, &profile.P95TargetsPerSec, &profile.LastObservedAt,
		); err != nil {
			return nil, fmt.Errorf("scan agent performance profile: %w", err)
		}
		profile.SufficientSamples = profile.Samples >= 5
		profiles = append(profiles, profile)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate agent performance profiles: %w", err)
	}
	return profiles, nil
}
