# CheckRKNTools — implementation status

**Status snapshot:** 2026-12-16  
**Code baseline:** `0571fd38b0680f5b77f8925ddbad86270336fcd3` (`ai/typed-observations-persistence`; typed observation persistence + capability negotiation)  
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
| P0 | Clean-host Server/Agent installation | Partially verified | Release archives build and validate in CI; local binary smoke + e2e verified on dev host. Still needs clean-VM run of actual GitHub Release archives |
| P0 | Database upgrade compatibility | Verified locally | v0.1.6 schema (migrations 001–004) + seeded data → v0.2.0 binary applied 005–009 cleanly; all rows preserved |
| P1 | Job reliability edge cases | Partial | Add/confirm DB-backed tests for duplicate completion, stale attempt fencing, lease expiry/reassignment, exhausted attempts, revoked agents and transient DB/API failures |
| P1 | Production-like multi-vantage operation | Not verified | Run at least two agents from independent networks through the intended TLS reverse proxy; validate enrollment, polling, result delivery and comparison over a sustained period |
| P1 | Operational observability | Partial | Validate real scrape health and actionable alerting for stale agents, queue age, lease expiry, spool growth and failed delivery |
| P1 | Typed observation persistence | Implemented; automated tests added | `ProbeResult.Observations` (tcp, http) is emitted by the scanner, validated on job completion, and persisted inside `results.observations` JSONB under the `observations` key alongside the legacy envelope; round-trip unit tests and a DB-backed test added. TLS handshake details (version/cipher/ALPN) are not yet extracted into `tls` observations; DNS/UDP/stream/ICMP payloads exist in the model but no probe emits them |
| P1 prerequisite | Agent probe capability negotiation | Implemented; automated tests added | Agents advertise capabilities at enrollment/heartbeat; server persists normalized known kinds and filters job claims. Missing/empty/unknown-only heartbeat capability lists preserve the previously stored value; a never-advertised agent defaults to `tcp_tls`. Only `tcp_tls` is currently a registered probe kind. |
| P1 | Server configuration strictness | Partial | Agent config rejects unknown YAML fields; server config currently uses permissive `yaml.Unmarshal`. Add strict decoding only with compatibility tests and clear error behavior |
| P2 | Dataset provenance and snapshots | Implemented; integration-tested | `pkg/dataset` import pipeline + manifest; migrations 007 (`dataset_snapshots`, `dataset_records`, `dataset_import_errors`) + 008 (`dataset_refresh_state`); registry adapters (hxehex, kort0881) with pinned commits; `TSDBStore.ImportDatasetSnapshot` transactional + idempotent; diff API (`DiffDatasetSnapshots`, `ListDatasetDiffValues`); `server` refresh loop + `dataset_refresh` config; `cmd/dataset-import -db`/`-preset`. More upstream sources optional |
| P2 | Forward DNS probes | Not implemented | Resolver selection/comparison and structured RCODE, answers, TTL, latency and error observations |
| P2 | Rich TLS/HTTP metadata | Partial | Existing handshake and HTTP checks exist; structured TLS version/cipher/certificate/ALPN and HTTP redirect/response metadata remain |
| P3 | UDP and QUIC/HTTP3 | Not implemented | Separate bounded probes with explicit configuration, capability detection, timeouts and tests |
| P3 | Vantage analytics | Partial | Add sample counts, median/percentiles, freshness, insufficient/missing vantage indicators and observation drill-down |
| P3 | Target policy and allowlists | Implemented | `pkg/allowlist` matcher + `scan_target_rules` (migration 009); `CreateScanJob` denies uncovered targets/hostnames; agent re-verifies per job incl. hostname resolution; admin CLI `allowlist add|list|remove`; dataset import never grants scan permission |
| P3 | Operations lifecycle | Partial / not verified | Define retention/compression, production SLOs and thresholds; document and execute backup/restore drills |

## C. Important implementation details

### Typed observations and capability negotiation

The typed `Observation` model, scanner emission (tcp/http) and database persistence are implemented. `rawObservations` serializes the legacy envelope plus the typed `ProbeResult.Observations` slice under the `observations` key; `ScanJobSpec.ValidateResults` validates each result's observations on completion. TLS handshake version/cipher and the remaining protocol payloads are model-only.

Capability negotiation is implemented; TLS observation extraction remains. The current `knownProbeKinds` registry contains only `tcp_tls`, so only `tcp_tls` jobs can currently be leased. DNS/UDP/QUIC must not be added until TLS observation extraction and per-kind probe implementations exist.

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
6. **P1 — Typed observation persistence and capability negotiation:** implemented and covered by unit/integration tests; do not enable new probe kinds until their probes and observations are implemented.
7. **P2/P3 — Product expansion:** dataset provenance, DNS, richer TLS/HTTP, UDP/QUIC, analytics, target policy and retention/SLO work as separate scoped increments.

## E. Working rules for updating this file

- Update status only after inspecting current source and relevant tests.
- A merged PR or successful build is not sufficient evidence for deployment acceptance.
- Record the tested commit and CI run when changing verification status.
- Do not mark `Not verified` items as complete based on documentation or assumptions.
- Keep this file as a concise current-state matrix; put detailed design decisions in the relevant component documentation.
