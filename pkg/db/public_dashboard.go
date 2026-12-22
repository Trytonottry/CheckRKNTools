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
			(SELECT COUNT(*) FROM scans),
			(SELECT COUNT(*) FROM results),
			(SELECT COUNT(*) FROM agents WHERE status = 'active' AND last_seen_at > NOW() - INTERVAL '24 hours'),
			(SELECT COUNT(*) FROM scan_jobs WHERE status = 'completed' AND completed_at > NOW() - INTERVAL '24 hours'),
			(SELECT COUNT(*) FROM results WHERE time > NOW() - INTERVAL '24 hours' AND verdict <> '' AND verdict <> 'OK'),
			COALESCE((SELECT MAX(time) FROM scans), NOW())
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
		SELECT time_bucket($1::interval, time) AS bucket,
		       COUNT(*) AS results,
		       COUNT(*) FILTER (WHERE verdict <> '' AND verdict <> 'OK') AS anomalies
		FROM results
		WHERE time >= $2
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
		SELECT verdict, COUNT(*)
		FROM results
		WHERE time >= $1 AND verdict <> ''
		GROUP BY verdict
		ORDER BY COUNT(*) DESC, verdict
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

// PublicProviders suppresses small groups to reduce the chance of identifying
// a single measurement vantage point from its provider label.
func (s *TSDBStore) PublicProviders(ctx context.Context, since time.Time) ([]PublicDashboardProvider, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT source_provider_label, COUNT(*)
		FROM scans
		WHERE time >= $1 AND source_provider_label <> ''
		GROUP BY source_provider_label
		HAVING COUNT(*) >= 3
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
