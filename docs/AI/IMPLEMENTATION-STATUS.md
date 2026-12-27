## Current master update — 2026-12-27 (safe update tooling requested)

- Operator requested one-shot `--update` workflows for both CheckRKN Server and Agent to install the latest stable release without repeating manual download/replacement steps.
- Added a dedicated top-level roadmap workstream, prioritized immediately after Methodology v2 and before Shared dispatch. Operator clarified the release order: implement and publish this workstream as **v0.3.6 before publishing Methodology v2 v0.4.0**. v0.3.6 is a mandatory prerequisite, not a later roadmap task.
- Required behavior: resolve the latest non-prerelease GitHub Release; select an exact OS/architecture asset; verify the archive against `SHA256SUMS`; preserve configuration and credentials; create a timestamped server backup covering PostgreSQL/TimescaleDB data and application secrets/tokens; replace binaries atomically; restart and verify service health; retain a rollback path.
- Initial implementation target: Linux/systemd Server (amd64/arm64) and Agent (amd64/arm64). Windows and OpenWrt update adapters are explicitly out of initial scope; their existing release artifacts remain build outputs, not proof of updater support.
- Server update must not silently claim database rollback safety. Before implementation, define migration compatibility and recovery behavior: a pre-update DB backup is mandatory, and automatic DB restore after the new server has accepted writes must be guarded against data loss.
- Current source has no `--update` command. Agent identity is stored separately in its state file (default `/var/lib/checkrkntools-agent/state.json`, permissions 0600); updater must preserve it byte-for-byte. The current agent binary version constant also requires reconciliation with release version metadata before updater implementation.

## Release sequencing decision — 2026-12-27

- Mandatory order: finish the Methodology v2 code and hardware acceptance, implement and accept the self-update workstream, publish it as **v0.3.6**, then publish Methodology v2 as **v0.4.0**. The v0.4.0 tag must not be created before v0.3.6 is released.

## Current master update — 2026-12-26 (Methodology v2 completion)

- Methodology v2 implementation is merged to `master` at `9f7a11023c4ba496be7c9c78ae2b5195f3100ba7` (merge of PR #37). Master CI #810 passed all seven jobs: main test/integration/deployment validation, Windows amd64 cross-build and five OpenWrt architecture cross-builds.
- DNS observations now persist `observed_at` and `methodology_version`; every agent job report includes `config_schema`, `methodology_version`, probe kind and job kind in `run_config`. Regression coverage verifies the DNS contract.
- Methodology v2 implementation scope is complete for the current release: structured TCP/DNS/TLS failure observations; independent connectivity controls; bounded retries/backoff; cross-agent comparison; conservative adaptive parameters; methodology-aware dashboard analytics; persisted versioning and uncertainty; and observational completed-job throughput profiles with p50/p95 analysis.
- Performance benchmark limitations are explicit: samples are observational, only methodology-v2 scans with normal measurement quality are aggregated, fewer than five samples are LOW_SAMPLE, and no throughput-driven adaptive feedback loop exists. The controlled 5,000-vs-10,000-target hardware experiment has not been run; no batch-size default change is justified.
- No new database migration was introduced by PR #37; DNS metadata uses the existing result JSONB envelope and `scans.run_config`.
- Roadmap decision: Stage 0 production acceptance is deferred by explicit operator decision. Methodology v2 is the active release workstream; Shared dispatch (Stage 16) is next. Stage 0's clean install/upgrade, independent-network, alerting and WAL/PITR evidence remains outstanding.
- Methodology v2 code and CI acceptance are complete, but the single roadmap release remains gated on the controlled ARM 5,000-vs-10,000-target hardware experiment documented in `docs/roadmap/arm-performance.md`. The release tag has not been created; do not infer publication from merge or CI success.

## Current master update — 2026-12-26

- Published release: v0.3.5. Its release workflow completed successfully and includes Linux Server/Agent amd64+arm64, Windows amd64 Agent and generic OpenWrt Linux Agent archives for x86-64, aarch64, armv7, mipsel-24kc and mips-24kc, plus SHA256SUMS. OpenWrt assets are not .ipk packages.
- Methodology v2 implementation is being completed as one roadmap workstream and one release. The v0.3.5 tag is not to be reused or moved.
- Performance telemetry now records versioned completed-job target throughput and a comparable profile key in private scan run_config. Profile dimensions include OS/architecture, CPU count, probe/workload settings, effective workers/timeout, provider and ASN.
- `checkrkn-server analyze performance` aggregates methodology-v2 samples with healthy control measurements and reports sample count, distinct agents, p50/p95 targets per second, and a LOW_SAMPLE/READY indicator. Unknown or potentially unreliable measurement-quality samples are excluded.
- The current CI runs for the performance benchmark implementation are pending; do not treat the feature as accepted until the latest master CI is green.
- No hardware validation has been run for this increment. Hardware batch-size experiments remain operator acceptance work and must not be inferred from CI.

## Current master update — 2026-12-23

- Final authorization is performed by the server immediately before the job transitions to running. Current agents no longer fetch the global allowlist; the old GET endpoint remains for compatibility and returns manual rules only.
- Migration 011 adds versioned bulk exact-IP lists with streaming COPY import, strict validation, SQL deduplication, source SHA-256/provenance, atomic activation, deactivation and rollback.
- Bulk and exact manual IP authorization use indexed SQL. CIDR/domain rules remain in the Go matcher. Deny precedence and default-deny are preserved.
- Scheduler streams a pinned active list in existing bounded batches and removes individually denied/inactive IPs from each batch.
- The full 4-million-entry benchmark has not yet been run; import time, peak RSS, table/index growth, WAL and membership-query latency remain to be measured on the operator's hardware.

# CheckRKNTools — implementation and acceptance status

**Status snapshot:** 2026-12-22  
**Code baseline:** master at f29e2c2200e63e206f1911c72043dab7c83f6a58  
**Latest published release:** [v0.2.1](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.1) (published 2026-12-22; exact tag SHA not recorded in this snapshot)  
**Related plan:** ../IMPLEMENTATION_PLAN.md  
**Architecture facts:** PROJECT-STATE.md  
**Release acceptance:** ../RELEASE-READINESS.md

Status labels:
- **Implemented** — present in current source; automated coverage exists where stated.
- **Partial** — core implementation exists, but important behavior/acceptance is incomplete.
- **Not implemented** — no complete implementation is present.
- **Not verified** — requires an environment/deployment test not established by source or CI.

## A. Implemented platform

| Component | Status | Evidence / qualification |
|---|---|---|
| TCP/TLS/HTTP scanner | Implemented | Root scanner; repeated probes, verdicts, throughput heuristic and JSONL journal |
| Distributed DNS jobs | Implemented in source; operator acceptance pending | DNS executor, UDP/TCP transport, TC fallback, typed DNS observation, job validation, CLI and scheduler integration |
| Telegram bot | Implemented | Local scanner/reporting path; separate from distributed queue |
| Control Plane API | Implemented | Health, enrollment, heartbeat, job lifecycle, report and allowlist endpoints |
| Agent registry | Implemented | One-time enrollment, permanent credentials, heartbeat and revocation |
| Distributed jobs | Implemented | Polling, scheduler, bounded batches, leases, attempt fencing, retries |
| Result delivery | Implemented | JSONL journal/spool, resume/redelivery, atomic DB completion |
| Linux process supervision | Implemented | Dedicated process group, cancellation and parent-death signal; unit/E2E coverage |
| Run configuration | Implemented | Sanitized agent metadata and scans.run_config persistence |
| Agent capability negotiation | Implemented | Enrollment/heartbeat capabilities and server-side claim filtering |
| Typed observation persistence | Implemented for TCP/HTTP/DNS | Typed observations stored in the existing result JSONB envelope; TLS handshake metadata remains incomplete |
| Dataset ingestion | Implemented | Pinned adapters, normalization, manifests and export |
| Dataset persistence/refresh/diff | Implemented | Migrations 007–008, idempotent imports, refresh state and snapshot diff |
| Target allowlists | Implemented | Migration 009, IP/CIDR/domain rules, default-deny, deny-wins, server and agent enforcement |
| Monitoring baseline | Implemented, basic | Prometheus metrics, Grafana dashboards and Compose startup validation; alert acceptance remains |
| Public research dashboard | Implemented; CI-verified, operator acceptance pending | Embedded static frontend, aggregate API, privacy suppression, security headers and handler/DB integration tests; not deployed publicly |
| CI/release | Implemented | GitHub Actions CI and release workflow; v0.2.1 published with role/architecture archives and checksums |

DNS job behavior:
- Job kind: dns; one query name, query type and explicit resolver IP.
- Query types accepted by job validation: A, AAAA, CNAME, NS, MX, TXT, SOA.
- UDP is the default transport; TCP can be selected. A truncated UDP reply triggers TCP fallback.
- DNS query name is checked against the target allowlist. The resolver is treated as measurement infrastructure, not as the queried target.
- Result validation checks resolver:53, query name/type, response/error and answer bounds.
- DNS observations use the existing ProbeResult.Observations → results.observations JSONB persistence path. No new table/migration was introduced.
- DNS is not a liveness probe; IsAlive remains false. Do not infer blocking from timeout, NXDOMAIN or RCODE alone.

## B. Current CI and release state

| Check | Status | Evidence |
|---|---|---|
| Current master CI | Passed | CI #217 for f29e2c2 completed successfully on 2026-12-22 |
| Go formatting, vet, unit/race tests and builds | Passed | Included in master CI |
| DB integration and E2E/recovery scenarios | Passed | Included in master CI |
| Compose/deployment-stack validation | Passed | Grafana datasource readiness passed after auto-update was disabled |
| Latest published release | v0.2.1 | Published; includes distributed DNS and Grafana startup-race fix |
| v0.2.1 | Published | Tag-triggered release published; operator acceptance remains outstanding |

CI success validates the automated workflow, not clean-VM installation or production operation.

## C. Remaining acceptance and engineering work

| Priority | Area | Status | Required evidence |
|---|---|---|---|
| P0 | Public dashboard operator acceptance | Not verified | Preview on a disposable/backup DB clone; inspect real aggregates, privacy, sparse/empty states and query latency |
| P0 | DNS operator acceptance | Not verified | Real DB path: create DNS job → agent execution → persisted observation → retrieval; verify UDP/TCP and allowlist |
| P0 | Clean-VM installation | Not verified | Install actual release archives on clean Linux hosts; validate ownership, permissions, systemd and completed scan |
| P1 | Independent-network operation | Not verified | At least two agents on independent networks through intended TLS reverse proxy; sustained enrollment, jobs and result delivery |
| P1 | Sustained-load alerting | Partial | Exercise stale-agent, queue-age, lease-expiry, spool-growth and delivery-failure alerts |
| P1 | WAL/PITR | Not configured | Define RPO/RTO, configure WAL archiving, perform point-in-time restore drill |
| P2 / Stage 7 | Dataset↔measurement correlation | Not implemented | Match canonical IP/domain and defined CIDR/time-window semantics; preserve snapshot/record provenance |
| P2 | Typed TLS metadata | Partial | Extract version, cipher, certificate and ALPN into persisted typed observations |
| P3 | UDP/QUIC | Not implemented | Bounded protocol-specific probes and typed observations |
| P3 | Vantage analytics | Partial | Sample sufficiency, freshness, percentiles and raw-observation drill-down |
| Gated | Nmap inspection | Not implemented | Only after explicit authorization workflow, narrow profiles, auditability and operator confirmation |

## D. Target allowlist behavior

- Rule kinds: IP, CIDR and domain.
- Policy: default-deny; explicit deny overrides allow.
- Server checks the complete job specification before enqueue.
- Current agents call the server-side job-start authorization endpoint; the legacy rules endpoint remains for older clients and returns manual rules only.
- DNS jobs authorize the queried DNS name; resolver IP is measurement infrastructure and is not itself allowlist-checked.
- Domain rules authorize the hostname. Resolved CDN addresses are not each required to have separate IP rules; DNS answers are not pinned through subsequent connection establishment.
- Dataset membership never grants scan permission.

## E. Current execution order

1. Preview and accept the public dashboard against a disposable/backup copy of the operator's database; do not expose it publicly yet.
2. Record a dedicated DNS operator acceptance run on the operator's lab hardware.
3. Stage 7 dataset↔measurement correlation — bounded implementation and integration tests.
4. Clean-VM installation of the v0.2.1 Server and Agent archives.
5. Independent-network validation through the intended TLS proxy.
6. Sustained-load monitoring/alert validation and SLO definition.
7. WAL/PITR design and drill when operator infrastructure is available.
8. Only then evaluate further probe expansion. Keep Nmap gated.

## F. Maintenance rules

- Update status only after inspecting source and relevant tests.
- Record exact commit, CI run and environment for verification claims.
- Distinguish automated CI, local operator checks and production acceptance.
- Never mark an infrastructure-dependent item complete based only on documentation or a successful build.
- Keep this matrix concise; put detailed design in the component documents.
