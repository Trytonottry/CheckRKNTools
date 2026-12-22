# Implementation plan

**Reviewed baseline:** master at f29e2c2200e63e206f1911c72043dab7c83f6a58 (2026-12-22).  
**Latest published release:** v0.2.0. Current master also contains post-v0.2.0 DNS and Grafana fixes; next intended release is v0.2.1.

## Current position

The distributed platform foundation, dataset ingestion/snapshots/diff, target allowlists, distributed DNS job and embedded public research dashboard are present in master. CI #217 passed on 2026-12-22 after a formatting and test-cleanup fix. The dashboard is not yet operator-accepted: it still needs a local preview against a disposable/backup database, real-data privacy review and SQL performance validation. The next work is dashboard operator acceptance, then DNS acceptance and Stage 7 dataset-to-measurement correlation. Several production acceptance items still require clean hosts and independent networks.

| Workstream | Status | Evidence / remaining acceptance |
|---|---|---|
| Server/Agent foundation | Implemented | Registry, enrollment, queue, scheduler, leases/fencing, retries, JSONL recovery, atomic result persistence |
| Linux agent process lifecycle | Implemented; CI-verified | Process-group cancellation and parent-death signal; Linux unit/E2E coverage |
| Typed observation persistence | Implemented for TCP/HTTP/DNS | Typed observations stored in existing results JSONB envelope; typed TLS handshake metadata remains |
| Capability negotiation | Implemented | Enrollment/heartbeat capabilities and server claim filtering |
| Dataset ingestion (Stage 2) | Implemented | Pinned adapters, provenance, PostgreSQL snapshots, refresh state and snapshot diff |
| Target allowlists (Stage 3) | Implemented | Migration 009, IP/CIDR/domain rules, default-deny, deny-wins, server and agent enforcement |
| Distributed DNS jobs | Implemented in source | UDP/TCP, TC fallback, typed DNS result, validation, CLI and scheduler; operator DB-path acceptance pending |
| Grafana startup readiness | Fixed; CI-verified | Disabled preinstalled plugin auto-updates; datasource health check passes in Compose CI |
| Public research dashboard | Implemented; CI-verified, operator acceptance pending | Embedded frontend, aggregate read-only API, privacy suppression, security headers and handler/DB integration tests |
| v0.2.0 release | Published | Server/Agent archives for Linux amd64/arm64 plus SHA256SUMS |
| v0.2.1 release | Planned | Must be built from a CI-green master commit after documentation reconciliation |
| Clean-VM release installation | Not verified | Actual v0.2.1 archives need installation on clean Linux hosts |
| Independent-network operation | Not verified | Needs agents on separate networks through TLS reverse proxy |
| Sustained-load alerting | Partial | Metrics exist; alert firing/response not validated |
| WAL/PITR | Not configured | Requires operator RPO/RTO and storage infrastructure |
| Dataset↔measurement correlation (Stage 7) | Not implemented | Next feature milestone after lab acceptance |

## Immediate operator acceptance: public dashboard

Validate the dashboard locally before public exposure:
1. Use a disposable clone or verified backup of the intended PostgreSQL/TimescaleDB database; server startup applies pending migrations.
2. Build `checkrkn-server` from the CI-green master and bind it to loopback.
3. Open `/` locally or through an SSH tunnel.
4. Call all five `/api/v1/public/dashboard/` endpoints for `24h`, `7d` and `30d`; verify invalid ranges return 400.
5. Inspect JSON and browser network requests for accidental agent, hostname, source/target IP, raw observation, job or credential disclosure.
6. Confirm sparse cohorts are suppressed and that zero/empty data states render correctly.
7. Record DB version, commit, test output, query latency and representative aggregate counts.
8. Review SQL plans and index use before increasing polling frequency or expected public traffic.

Do not expose the service publicly during this acceptance. TLS reverse proxy, rate limiting and PostgreSQL network isolation are prerequisites for publication.

## Immediate operator acceptance: DNS and release artifacts

Use the current lab to validate the actual release binaries, not only go run or locally built development binaries:
1. Deploy one server and one agent using the v0.2.1 archives.
2. Confirm agent enrollment, heartbeat, capability advertisement and job polling.
3. Create an authorized DNS job and confirm it completes.
4. Inspect the stored typed DNS observation in PostgreSQL.
5. Repeat with TCP transport and verify the query/result metadata.
6. Verify allowlist behavior for the DNS query name; document resolver treatment separately.
7. Run one existing TCP/TLS job as a regression check.
8. Capture versions, commit/tag, logs, job IDs, SQL output and resource usage.

Do not expose a production DNS test resolver or scan targets outside explicit authorization.

## Stage 7 — dataset-to-measurement correlation

Implement a minimal, explainable correlation layer over the existing dataset and measurement stores.

Acceptance requirements:
1. Define canonical matching for IP and domain records; specify CIDR containment and IPv4/IPv6 behavior.
2. Define which snapshot applies to a measurement, including stale, missing and undated source timestamps.
3. Preserve provenance in every match: source, snapshot, record, upstream revision and normalized value.
4. Keep dataset match, observed availability and confidence as separate concepts.
5. Link a match to the relevant scan/result/observation IDs and methodology version.
6. Add PostgreSQL integration tests for exact match, no match, CIDR boundaries, multiple snapshots/sources, stale data and duplicates.
7. Keep queries bounded and indexed based on measured query plans. Reuse PostgreSQL/TimescaleDB; do not introduce a second datastore.
8. Dataset membership must never create or modify target allowlist permissions.

Do not add dashboards, ML scoring or a generalized rules engine as part of this stage.

## Operational acceptance

These are necessary before claiming production acceptance:
1. Install the actual v0.2.1 Server and Agent archives on clean Linux VMs.
2. Verify service users, ownership, file modes, configuration paths, systemd startup and one authorized end-to-end scan.
3. Deploy at least two agents on independent networks behind the intended TLS reverse proxy; validate enrollment, polling, result delivery and vantage comparison over time.
4. Exercise alerts for stale agents, queue age, lease expiry, spool growth and failed delivery.
5. Define RPO/RTO, configure WAL archiving/PITR if required, and perform a restore drill.

## Later work

- Typed TLS handshake metadata (version, cipher, certificate and ALPN).
- UDP and QUIC/HTTP3 as separately scoped distributed probe kinds.
- Richer vantage analytics: sample counts, freshness, percentiles and insufficient-data indicators.
- Traceroute/path diagnostics.
- Nmap service inspection only as an opt-in, narrow, auditable operation on explicitly authorized targets.

## Constraints

- PostgreSQL + TimescaleDB remains the source of truth.
- Preserve the outbound agent pull model, JSONL spool, idempotency and lease fencing.
- Keep observations separate from derived verdicts; a timeout is not proof of blocking.
- No Kafka, Redis, ClickHouse, Kubernetes migration or additional database without measured need.
- Do not start multiple roadmap workstreams in parallel.
- A feature is done only when implementation, persistence (where applicable), tests, documentation and a working scenario agree.
