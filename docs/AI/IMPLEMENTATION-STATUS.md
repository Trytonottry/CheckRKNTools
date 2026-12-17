# CheckRKNTools — implementation and acceptance status

**Status snapshot:** 2026-12-17  
**Code baseline:** `master` at `4eaaf63c34351acacb6a0f11930fb9b6989110fc`  
**Release:** `v0.2.0` at `9bf4b5840e91ca48b74f1a3ff64706c079aa527f`  
**Related plan:** [`../IMPLEMENTATION_PLAN.md`](../IMPLEMENTATION_PLAN.md)  
**Architecture facts:** [`PROJECT-STATE.md`](PROJECT-STATE.md)  
**Release acceptance:** [`../RELEASE-READINESS.md`](../RELEASE-READINESS.md)

Status labels:
- **Implemented** — present in current source; automated coverage exists where stated.
- **Partial** — core implementation exists, but important behavior/acceptance is incomplete.
- **Not implemented** — no complete implementation is present.
- **Not verified** — requires an environment/deployment test not established by source or CI.

## A. Implemented platform

| Component | Status | Evidence / qualification |
|---|---|---|
| TCP/TLS/HTTP scanner | Implemented | Root scanner; repeated probes, verdicts, throughput heuristic and JSONL journal |
| Telegram bot | Implemented | Local scanner/reporting path; separate from distributed queue |
| Control Plane API | Implemented | Health, enrollment, heartbeat, job lifecycle, report and allowlist endpoints |
| Agent registry | Implemented | One-time enrollment, permanent credentials, heartbeat and revocation |
| Distributed jobs | Implemented | Polling, scheduler, bounded batches, leases, attempt fencing, retries |
| Result delivery | Implemented | JSONL journal/spool, resume/redelivery, atomic DB completion |
| Linux process supervision | Implemented | Dedicated process group, cancellation and parent-death signal; unit/E2E coverage |
| Run configuration | Implemented | Migration 005, sanitized agent metadata and `scans.run_config` |
| Agent capability negotiation | Implemented | Enrollment/heartbeat capabilities and server-side claim filtering |
| Typed observation persistence | Implemented for TCP/HTTP | Scanner emits TCP and conditional HTTP observations; persisted under legacy JSONB envelope |
| Dataset ingestion | Implemented | Pinned adapters, normalization, manifests and export |
| Dataset persistence/refresh/diff | Implemented | Migrations 007–008, idempotent imports, refresh state and snapshot diff |
| Target allowlists | Implemented | Migration 009, IP/CIDR/domain rules, default-deny, deny-wins, server and agent enforcement |
| Monitoring baseline | Implemented, basic | Prometheus metrics and Grafana dashboards; alert acceptance remains |
| CI/release | Implemented | GitHub Actions CI and release workflow; v0.2.0 published with five assets |

Only `tcp_tls` is currently registered as a distributed probe kind. TLS handshake version/cipher/ALPN is not yet emitted as a typed TLS observation. DNS, UDP and QUIC/HTTP3 probes are not implemented as distributed job kinds.

## B. Release v0.2.0 verification

| Check | Status | Evidence |
|---|---|---|
| Release publication | Verified | GitHub Release v0.2.0; Server/Agent × amd64/arm64 plus SHA256SUMS |
| Tag CI | Passed | Release workflow completed successfully |
| Master CI | Passed | Run 50011504314 on master commit 4eaaf63 |
| Unit/race tests | Passed | CI and operator local run |
| E2E and recovery E2E | Passed | `scripts/e2e.sh`, `scripts/e2e_resume.sh` |
| PostgreSQL 15 compatibility | Passed for CI suite | CI TimescaleDB service is PostgreSQL 15; prior SQL alias failure fixed |
| v0.1.6 → v0.2.0 upgrade | Verified locally | Migrations 005–009 applied; seeded rows preserved |
| Logical backup/restore | Verified locally | pg_dump/pg_restore to fresh DB; row counts checked |
| Release checksums/archive contents | Verified locally | SHA256SUMS matched; five assets and role-specific archive contents checked |
| Packaged server clean-DB smoke test | Verified locally | Server booted and applied all nine migrations; allowlist exercised |

The above does not establish production acceptance or compatibility with every PostgreSQL/TimescaleDB major version.

## C. Remaining acceptance and engineering work

| Priority | Area | Status | Required evidence |
|---|---|---|---|
| P0 | Clean-VM installation | Not verified | Install actual GitHub Release archives on clean Linux hosts; validate ownership, permissions, systemd and a completed scan |
| P1 | Independent-network operation | Not verified | At least two agents on independent networks through intended TLS reverse proxy; sustained enrollment, jobs and result delivery |
| P1 | Sustained-load alerting | Partial | Exercise stale-agent, queue-age, lease-expiry, spool-growth and delivery-failure alerts |
| P1 | WAL/PITR | Not configured | Define RPO/RTO, configure WAL archiving, perform point-in-time restore drill |
| P2 / Stage 7 | Dataset↔measurement correlation | Not implemented | Match by canonical IP/domain and defined CIDR/time-window semantics; preserve snapshot/record provenance |
| P2 | Typed TLS metadata | Partial | Extract version, cipher, certificate and ALPN into persisted typed observations |
| P2 | DNS probes | Not implemented | Forward DNS probes with resolver identity, RCODE, answers, TTL, latency and errors |
| P3 | UDP/QUIC | Not implemented | Bounded protocol-specific probes and typed observations |
| P3 | Vantage analytics | Partial | Sample sufficiency, freshness, percentiles and raw-observation drill-down |
| Gated | Nmap inspection | Not implemented | Only after explicit authorization workflow, narrow profiles, auditability and operator confirmation |

## D. Target allowlist behavior

- Rule kinds: IP, CIDR and domain.
- Policy: default-deny; explicit deny overrides allow.
- Server checks the complete job specification before enqueue.
- Agent fetches active rules per job and re-checks before executing.
- Domain rules authorize the hostname. CDN-resolved IPs do not each require separate IP rules.
- DNS answers are resolved during verification but are not pinned through the subsequent connection; do not claim DNS-rebinding protection.
- Dataset membership never grants scan permission.

## E. Current execution order

1. Stage 7 dataset↔measurement correlation — bounded implementation and integration tests.
2. Clean-VM installation of v0.2.0 Server and Agent archives.
3. Independent-network validation through the intended TLS proxy.
4. Sustained-load monitoring/alert validation and SLO definition.
5. WAL/PITR design and drill when operator infrastructure is available.
6. Only then evaluate further probe expansion. Keep Nmap gated.

## F. Maintenance rules

- Update status only after inspecting source and relevant tests.
- Record exact commit, CI run and environment for verification claims.
- Distinguish automated CI, local operator checks and production acceptance.
- Never mark an infrastructure-dependent item complete based only on documentation or a successful build.
- Keep this matrix concise; put detailed design in the component documents.
