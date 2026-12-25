# Portal and research analytics

**Priority:** P1/P2  
**Parent:** [CheckRKNTools roadmap](../ROADMAP.md)

## Product goal

Make the portal useful for both operations and research. A user should be able to move from a fleet/system overview to a specific measurement and inspect the evidence behind any derived conclusion.

## Operator views

1. **System overview:** server/API health, queue state, scheduler activity, active agents, recent failures and data freshness.
2. **Agent fleet:** heartbeat, version, architecture, capabilities, uptime, progress and recent job history.
3. **Job operations:** queued/running/completed/failed counts, oldest queue age, lease expiry, retries and execution duration.
4. **Measurement analytics:** availability, latency distributions, timeout/error classes, time trends and cross-vantage comparisons.
5. **Anomaly detail:** source result, raw/typed observations, related jobs, diagnostic runs, timeline and provenance.
6. **Dataset/ML status:** imported snapshots, processing runs, dataset versions, quality checks and model evaluation metadata when implemented.

## UX and query requirements

- Filters for time range, agent/vantage, destination, protocol and result category.
- Comparison between time windows and independent vantage points.
- Drill-down from aggregate → group → individual result.
- Pagination and bounded server-side queries for large tables.
- Export of selected data as CSV/JSON where appropriate.
- Show sample count, freshness, time zone and metric units.
- Explain error classes and distinguish missing data from a negative result.
- Show confidence/limitations; do not present heuristic classifications as ground truth.
- Separate confirmed blocking evidence, network/transport errors and indeterminate results; never present raw `UNREACHABLE` share as a blocking percentage.
- Display control-measurement health, repeat stability, cross-vantage agreement/disagreement, sample counts and `methodology_version`.
- Do not aggregate results from different methodology versions without an explicit version filter or comparison label.

## Public/private boundary

The existing public research dashboard is aggregate-only. Preserve its privacy suppression and avoid exposing agent identifiers, hostnames, raw target addresses, raw observations, job specifications or credentials.

Privileged operator views must use an explicit authorization boundary. Do not simply add sensitive fields to public aggregate endpoints. Validate privacy against representative data and test sparse-cohort behavior.

## Performance and acceptance

- Review query plans and indexes against realistic data volume.
- Use pre-aggregated queries or bounded time buckets where needed.
- Avoid loading full result histories into browser memory.
- Verify empty, sparse and high-volume states.
- Measure API latency for supported time ranges.
- Confirm every detail view links to the source observation and methodology/version.
