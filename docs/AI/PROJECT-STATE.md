# CheckRKNTools — project state

**Audit date:** 2026-12-22  
**Branch:** master  
**Audited code commit:** [f29e2c2200e63e206f1911c72043dab7c83f6a58](https://github.com/Trytonottry/CheckRKNTools/commit/f29e2c2200e63e206f1911c72043dab7c83f6a58)  
**Latest published release:** [v0.2.1](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.1), published 2026-12-22 (tag SHA not captured in this snapshot)  
**Review type:** source/documentation reconciliation against the current repository and CI metadata. This is not a production deployment audit.

## Executive summary

CheckRKNTools is a Go-based distributed network-measurement platform. Current master contains the Server/Agent execution foundation, job reliability mechanisms, PostgreSQL/TimescaleDB persistence, typed TCP/HTTP/DNS observations, dataset ingestion and snapshots, target allowlist enforcement, a distributed DNS measurement job, and an embedded public aggregate research dashboard.

The latest published release is v0.2.1. It includes distributed DNS measurements and the Grafana startup-race fix. CI #217 for f29e2c2200e63e206f1911c72043dab7c83f6a58 completed successfully on 2026-12-22, including Go checks, database integration/E2E scenarios and Compose/deployment-stack validation. Publication was confirmed by the project maintainer; operator acceptance of the published archives remains outstanding.

The project is not yet production-accepted. Clean-VM installation from actual release archives, operation across independent networks, sustained-load alerting, and WAL/PITR remain unverified or operator-dependent.

## Repository shape

| Area | Paths | Responsibility |
|---|---|---|
| Scanner | root Go files | TCP/TLS/HTTP measurements, verdicts, throughput and JSONL journal |
| Control Plane | server/ | API, agent registry, jobs, scheduler, allowlist CLI, metrics |
| Agent | agent/ | Enrollment, heartbeat, polling, server-authorized start, execution and spool |
| Bot | bot/ | Local scanner/reporting path, separate from distributed queue |
| Models | pkg/models/ | API/job models, validation, run config and typed observations |
| Persistence | pkg/db/ | PostgreSQL/TimescaleDB schema, migrations and job/report persistence |
| Dataset | pkg/dataset/, cmd/dataset-import/ | Sources, normalization, manifests, snapshots and diff |
| Authorization | pkg/allowlist/ | IP/CIDR/domain rules and matching |
| Deployment | deploy/ | Compose, monitoring and systemd examples |
| CI/release | .github/workflows/ | CI and tagged release packaging/publication |

## Implemented behavior verified in source

### Server, agent and jobs
- One-time enrollment, permanent agent credentials, heartbeat and revocation.
- Poll-based job delivery; agents initiate outbound requests.
- Manual and scheduled jobs, per-agent replicated assignment and bounded batches.
- Leases, attempt fencing, retry and idempotent completion.
- Atomic persistence of report data and job completion.
- JSONL journal/spool, restart resume and result redelivery.

### Target allowlist
- Manual IP, CIDR and domain rules plus versioned bulk exact-IP lists (migration 011).
- Bulk imports stream through PostgreSQL COPY, reject invalid input, deduplicate in SQL, retain prior versions and atomically activate only after successful import.
- Default-deny and deny-wins matching; manual deny rules override bulk IP allows.
- Scheduler streams a pinned active bulk-list version into existing bounded jobs; it does not load the full list into Go memory.
- Server checks authorization at enqueue and rechecks the persisted job immediately before transitioning it to running. A revoked target cancels the job.
- Current agents no longer fetch the global allowlist. The legacy endpoint remains for older agents and returns manual rules only; bulk scheduling requires every eligible active agent to report version 0.3.2 or newer and fails closed otherwise.
- DNS jobs authorize the queried DNS name through the target allowlist. The configured resolver is treated as measurement infrastructure and is not itself checked as a scan target.
- Domain rules authorize hostnames; this is not DNS pinning and does not guarantee protection against DNS rebinding.

### Datasets
- Pinned source adapters, normalization, provenance manifest and checksums.
- PostgreSQL snapshot/record/import-error persistence.
- Idempotent import, automatic per-source refresh and snapshot diff.
- Dataset membership is not scan authorization.

### Measurements and observations
- Distributed TCP/TLS/HTTP scanner jobs remain supported.
- Distributed DNS jobs are implemented in agent/dns.go: one query to a configured resolver over UDP or TCP, with UDP-to-TCP fallback when the response is truncated.
- DNS observations preserve query type/name, resolver, transport, response code, answers/TTL, timing and raw question/answer data in the typed observation payload.
- DNS results pass job-specific validation and use the existing report/spool/delivery path. They are stored in the existing result observation JSONB envelope; no separate DNS table or migration was added.
- DNS query types accepted by job validation: A, AAAA, CNAME, NS, MX, TXT and SOA.
- Typed TLS handshake metadata (version/cipher/ALPN) remains incomplete.
- A timeout, NXDOMAIN or heuristic verdict is not proof of intentional filtering.

### Process lifecycle and monitoring
- Linux agent launches scanner in its own process group; cancellation kills the group and parent-death signaling covers abrupt parent death.
- Linux unit and E2E tests cover process-group cleanup.
- Prometheus/Grafana monitoring is present. Grafana's preinstalled-plugin auto-update is disabled in Compose to avoid datasource readiness races during startup.

### Public research dashboard

- The existing server serves embedded static assets at `/`; no separate frontend runtime or datastore is used.
- Read-only aggregate endpoints expose overview, time series, verdict distribution, provider aggregates and provider comparison for fixed ranges.
- Frontend polling interval is 30 seconds.
- Public API responses are designed not to include agent IDs/names, hostnames, source/target IPs, raw observations, job specifications or credentials.
- Time buckets, verdict groups and provider cohorts use a three-distinct-agent suppression threshold; this is not formal anonymity.
- Security headers are applied by the server; internet exposure still requires TLS reverse proxy and rate limiting.
- Automated handler tests, DB query/suppression tests and CI #217 pass. Operator DB preview, real-data privacy review, SQL performance validation and public deployment remain outstanding.

## CI and release evidence

- Current audited code commit: f29e2c2200e63e206f1911c72043dab7c83f6a58.
- PR #21 merged DNS measurements into master.
- PR #22 merged the Grafana startup-race fix into master.
- The latest master CI run completed successfully, including Go checks, integration/E2E scenarios and Compose/deployment-stack validation.
- Latest published release at this update: v0.2.1. Distributed DNS and the Grafana startup-race fix are included.
- Release workflow builds Server and Agent archives for Linux amd64/arm64 and publishes SHA256SUMS after the CI gate.

## Remaining work

1. Public dashboard operator acceptance: preview against a disposable/backup DB clone, inspect aggregate privacy and empty/sparse states, and measure query latency.
2. Stage 7: correlate dataset records/snapshots with scan measurements, preserving provenance and time-window semantics.
2. DNS end-to-end operator acceptance against a real PostgreSQL database: create job, execute through an agent, persist the typed observation, and retrieve it. The code path is integrated; a dedicated operator acceptance run remains to be recorded.
3. Clean-VM install from actual Server/Agent release archives.
4. Multi-network validation through the intended TLS reverse proxy.
5. Sustained-load metrics, actionable alerts and operational SLOs.
6. WAL/PITR setup and recurring restore drills.
7. Typed TLS handshake metadata and later protocol probes.
8. Nmap service inspection remains unimplemented and explicitly gated to authorized targets.

## Audit limitations

This review did not deploy the system to independent networks, perform a clean-VM installation of the latest release, configure WAL/PITR, run sustained-load tests or perform a penetration test. CI success is not production acceptance.

Use docs/AI/IMPLEMENTATION-STATUS.md for the acceptance matrix, docs/AI/IMPLEMENTATION-QUEUE.md for the next engineering work, and docs/AI/WORK-LOG.md for dated verification history.
