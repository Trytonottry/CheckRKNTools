# CheckRKNTools — implementation status

**Status snapshot:** 2026-12-16  
**Code baseline:** `master` at `438943c982960684b7a3ea35f892bc91fc560750`  
**Related roadmap:** [`../IMPLEMENTATION_PLAN.md`](../IMPLEMENTATION_PLAN.md)  
**Audit detail:** [`PROJECT-STATE.md`](PROJECT-STATE.md)

Status labels:
- **Implemented** — present in current source; relevant automated coverage exists where stated.
- **Partial** — core implementation exists, but acceptance or important behavior is incomplete.
- **Not implemented** — no complete implementation was found in the bounded review.
- **Not verified** — requires a deployment/database/environment test that static source review and CI do not establish.

## A. Existing platform foundation

| Component | Status | Evidence / qualification |
|---|---|---|
| Go scanner and TCP/TLS/HTTP measurements | Implemented | Root scanner code; TCP/TLS profiles, HTTP status/block-page handling and throughput heuristic |
| Telegram bot | Implemented | `bot/`; local scanner/reporting path, separate from distributed job execution |
| Control Plane HTTP API | Implemented | `server/main.go`; health, enrollment, heartbeat, job lifecycle and report endpoints |
| Agent enrollment and credentials | Implemented | `pkg/db/agent_registry.go`, `agent/main.go`; one-time enrollment and persisted agent state |
| Agent heartbeat/network observations | Implemented | Agent heartbeat loop and registry persistence |
| Job queue, leases and attempt fencing | Implemented | `pkg/db/scan_jobs.go`; transactional claim, per-agent advisory lock, leases and attempt numbers |
| Scheduler and bounded batches | Implemented | `server/scheduler.go`, `server/target_snapshot.go`; deterministic schedule slots, target snapshot validation and batching |
| JSONL journal and result spool | Implemented | `agent/jobs.go`; resume/replay and retryable delivery |
| Atomic result persistence and completion | Implemented | `CompleteScanJob` transaction in `pkg/db/scan_jobs.go` and result storage in `pkg/db/tsdb.go` |
| Linux scanner process supervision | Implemented | `agent/process_linux.go` and `agent/process_linux_test.go`; process-group cancellation and parent-death signal |
| Existing TCP/TLS raw observation JSONB | Implemented | `rawObservations` in `pkg/db/tsdb.go`; schema/probe metadata plus selected TCP/TLS fields |
| Effective run configuration | Implemented | Migration 005, agent sanitization, server validation and `scans.run_config` |
| Cross-vantage comparison | Implemented, basic | DB query and server/bot entry points exist; richer sample/freshness analytics remain |
| Prometheus/Grafana baseline | Implemented, basic | Metrics endpoint and deployment dashboards exist; operational alert acceptance remains |
| CI and tagged release packaging | Implemented | `.github/workflows/ci.yml` and `.github/workflows/release.yml`; current CI run 49750305579 passed |

## B. Production acceptance blockers and gaps

| Priority | Area | Status | Required acceptance |
|---|---|---|---|
| P0 | Clean-host Server/Agent installation | Not verified | Install the actual release archives on clean Linux hosts; verify ownership, permissions, config paths and systemd units; start services, enroll an agent and complete one authorized scan |
| P0 | Database upgrade compatibility | Not verified | Upgrade a representative database from the previous released schema; verify existing scans/results, agents, jobs and dashboards remain usable |
| P1 | Job reliability edge cases | Partial | Add/confirm DB-backed tests for duplicate completion, stale attempt fencing, lease expiry/reassignment, exhausted attempts, revoked agents and transient DB/API failures |
| P1 | Production-like multi-vantage operation | Not verified | Run at least two agents from independent networks through the intended TLS reverse proxy; validate enrollment, polling, result delivery and comparison over a sustained period |
| P1 | Operational observability | Partial | Validate real scrape health and actionable alerting for stale agents, queue age, lease expiry, spool growth and failed delivery |
| P1 | Typed observation persistence | Not implemented end-to-end | Persist `ProbeResult.Observations` without dropping typed payloads; add migration, round-trip tests and backward-compatible readers |
| P1 prerequisite | Agent probe capability negotiation | Not implemented | Define how agents declare supported probe kinds and how the server avoids leasing unsupported jobs before adding any non-`tcp_tls` probe |
| P1 | Server configuration strictness | Partial | Agent config rejects unknown YAML fields; server config currently uses permissive `yaml.Unmarshal`. Add strict decoding only with compatibility tests and clear error behavior |
| P2 | Dataset provenance and snapshots | Not implemented | Source registry, source revision/date, immutable snapshot identity, checksums, import history and deterministic export manifest |
| P2 | Forward DNS probes | Not implemented | Resolver selection/comparison and structured RCODE, answers, TTL, latency and error observations |
| P2 | Rich TLS/HTTP metadata | Partial | Existing handshake and HTTP checks exist; structured TLS version/cipher/certificate/ALPN and HTTP redirect/response metadata remain |
| P3 | UDP and QUIC/HTTP3 | Not implemented | Separate bounded probes with explicit configuration, capability detection, timeouts and tests |
| P3 | Vantage analytics | Partial | Add sample counts, median/percentiles, freshness, insufficient/missing vantage indicators and observation drill-down |
| P3 | Target policy and allowlists | Not implemented | Canonical target model, authorization provenance, DNS pinning where applicable, immutable target snapshots and per-job limits |
| P3 | Operations lifecycle | Partial / not verified | Define retention/compression, production SLOs and thresholds; document and execute backup/restore drills |

## C. Important implementation details

### Typed observations are not yet stored

The typed `Observation` model and validation exist under `pkg/models/`; observations are attached to each `ProbeResult`. However, `pkg/db/tsdb.go` currently serializes `results.observations` through `rawObservations`, which constructs a legacy object from DPI, throttle, HTTP status/block-page and error detail. It does not include the typed `ProbeResult.Observations` slice.

Do not implement DNS/UDP/QUIC as distributed job kinds until typed observation persistence and capability negotiation are complete. The current `knownProbeKinds` registry contains only `tcp_tls`.

### Linux process lifecycle documentation is stale

The current Linux agent code configures a dedicated scanner process group, cancellation via group kill, and `Pdeathsig`. The Linux test checks child-process exit after cancellation. Older `ARCHITECTURE_AUDIT.md` and `MODULE_GAP_ANALYSIS.md` still describe the child-process issue as unresolved. Do not reopen this as a new implementation task without new evidence. If non-Linux agents are in scope, review `agent/process_other.go` separately.

### CI is not production acceptance

The current successful CI run verifies the implemented automated suite. It does not execute clean-host installation, previous-release database upgrades, independent-network operation, real alert validation, or backup restoration. Keep those as explicit release gates.

## D. Recommended execution order

1. **P0 — Clean-host installation:** validate both actual release archives and complete one server/agent scan on clean hosts.
2. **P0 — Upgrade compatibility:** test migration from the prior released database schema with representative existing data.
3. **P1 — Reliability acceptance:** close DB-backed failure-path coverage for leases, retries, fencing, duplicate delivery/completion and revocation.
4. **P1 — Real multi-vantage run:** deploy at least two agents behind the intended network/TLS topology and observe sustained operation.
5. **P1 — Observability acceptance:** verify metrics and alert behavior against real failure conditions.
6. **P1 — Observation storage design/implementation:** persist typed observations and introduce probe capability negotiation before any new probe kind.
7. **P2/P3 — Product expansion:** dataset provenance, DNS, richer TLS/HTTP, UDP/QUIC, analytics, target policy and retention/SLO work as separate scoped increments.

## E. Working rules for updating this file

- Update status only after inspecting current source and relevant tests.
- A merged PR or successful build is not sufficient evidence for deployment acceptance.
- Record the tested commit and CI run when changing verification status.
- Do not mark `Not verified` items as complete based on documentation or assumptions.
- Keep this file as a concise current-state matrix; put detailed design decisions in the relevant component documentation.
