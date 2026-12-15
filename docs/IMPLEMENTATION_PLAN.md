# Implementation plan

**Baseline:** `master` at `374b90ff3c7d8e6c0e0bed9c315fc3674585f0c1` (2026-12-15).

## Completed foundation

The initial distributed platform is implemented; it is not a future phase:

- database-backed agent registry, one-time enrollment, permanent credentials, heartbeat and revocation;
- server-side manual and scheduled jobs, per-agent replicated assignment, bounded batches;
- polling, expiring leases, attempt fencing, and start/complete/fail transitions;
- agent-side JSONL journal/spool, retry/redelivery, and resume after restart;
- atomic persistence of report data and job completion;
- selected raw observations, observation timestamps, methodology versioning;
- vantage comparison, Prometheus metrics, Grafana dashboards, and Telegram reporting;
- CI, database-backed integration coverage, and end-to-end recovery scenarios.

See [Architecture status](ARCHITECTURE_AUDIT.md) and [Module gap analysis](MODULE_GAP_ANALYSIS.md).

## Remaining work

| Priority | Work item | Deliverable / acceptance criteria |
|---|---|---|
| P0 | Reproducible release installation | Server and Agent archives contain all required binaries, matching config examples and systemd units; CI extracts archives, validates expected files and binary architectures, and verifies checksums |
| P1 | Agent process lifecycle | Agent cancellation terminates scanner process groups; tests cover shutdown, timeout, restart, and journal consistency |
| P1 | Observation envelope | Versioned common metadata plus probe-specific payloads; migrations preserve existing JSONB observations and old reports |
| P2 | Dataset provenance and snapshots | Source metadata, immutable snapshot identity, checksums, import history, deterministic export manifest |
| P2 | DNS probes | Forward DNS measurements across configured resolvers; structured RCODE, answers, TTL, latency, and errors |
| P2 | TLS/HTTP metadata | Structured TLS version, cipher, certificate, ALPN, HTTP redirect and response metadata |
| P3 | UDP and QUIC | Separate bounded probes with explicit configuration, capability detection, timeouts, and tests |
| P3 | Vantage analytics | Sample counts, median/percentiles, freshness, missing-vantage indicators, observation drill-down |
| P3 | Target policy and allowlists | Canonical IP/domain/CIDR model, authorization provenance, DNS pinning, immutable target snapshots and per-job limits |
| P3 | Operations | Retention/compression, backup/restore drills, queue/spool/agent alerting, production SLOs |

## Implementation constraints

- PostgreSQL + TimescaleDB remains the source of truth.
- Keep the agent pull model; no inbound agent listener is required.
- Preserve JSONL spool and idempotent result delivery.
- Keep observations separate from derived verdicts; do not treat a timeout as confirmed blocking.
- Do not add Kafka, Redis, or another infrastructure dependency without measured need.
- Keep the Telegram bot's local execution path separate unless a concrete use case justifies integration with the distributed queue.
- Add active network experiments only for explicitly authorized targets.

## Suggested sequence

1. Finish P0 release installation and verify it on a clean Linux host.
2. Fix process-group supervision before expanding scanner workload.
3. Design and test the observation envelope.
4. Implement dataset provenance and reproducible snapshots.
5. Add DNS probes and structured TLS/HTTP metadata.
6. Evaluate UDP and QUIC as independent features.
7. Improve analytics, target policy, and operational lifecycle based on actual usage.

This plan intentionally excludes unrestricted nmap/third-party network discovery. Traceroute can be considered later as a separately scoped diagnostic feature.
