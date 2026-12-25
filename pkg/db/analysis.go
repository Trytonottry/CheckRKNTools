package db

import (
	"context"
	"fmt"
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
