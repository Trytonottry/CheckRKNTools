# CheckRKNTools — project state

**Audit date:** 2026-12-17  
**Branch:** `master`  
**Audited commit:** [`4eaaf63c34351acacb6a0f11930fb9b6989110fc`](https://github.com/Trytonottry/CheckRKNTools/commit/4eaaf63c34351acacb6a0f11930fb9b6989110fc)  
**Released version:** [`v0.2.0`](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.0), tag commit `9bf4b5840e91ca48b74f1a3ff64706c079aa527f`  
**Review type:** source/documentation reconciliation using the public repository, release metadata and CI run metadata. This is not a production deployment audit.

## Executive summary

CheckRKNTools is an implemented Go-based distributed network-measurement platform. The v0.2.0 release includes the Server/Agent execution foundation, job reliability mechanisms, typed TCP/HTTP observation persistence, capability negotiation, dataset ingestion/snapshots/refresh/diff, and target allowlist enforcement.

The v0.2.0 GitHub Release is published with five assets: Server and Agent archives for Linux amd64/arm64 plus SHA256SUMS. The tag CI passed. Release artifacts were locally checked for checksums and contents; the packaged server was started against a clean database and applied all nine migrations. See `docs/RELEASE-READINESS.md`.

The project is not yet fully production-accepted. Clean-VM installation, multi-network deployment, sustained-load alerting and WAL/PITR remain operator-infrastructure work.

## Repository shape

| Area | Paths | Responsibility |
|---|---|---|
| Scanner | root Go files | TCP/TLS/HTTP measurements, verdicts, throughput and journal |
| Control Plane | `server/` | API, agent registry, jobs, scheduler, allowlist CLI, metrics |
| Agent | `agent/` | Enrollment, heartbeat, polling, policy re-check, scanner process and spool |
| Bot | `bot/` | Local scanner/reporting path, separate from distributed queue |
| Models | `pkg/models/` | API/job models, validation, run config and observations |
| Persistence | `pkg/db/` | PostgreSQL/TimescaleDB schema and migrations |
| Dataset | `pkg/dataset/`, `cmd/dataset-import/` | Sources, normalization, manifests, snapshots and diff |
| Authorization | `pkg/allowlist/` | IP/CIDR/domain rules and matching |
| Deployment | `deploy/` | Compose, monitoring and systemd examples |
| CI/release | `.github/workflows/` | CI and tagged release packaging/publication |

## Implemented behavior verified in source

### Server, agent and jobs
- One-time enrollment, permanent agent credentials, heartbeat and revocation.
- Poll-based job delivery; agents initiate outbound requests.
- Manual and scheduled jobs, per-agent replicated assignment, bounded batches.
- Leases, attempt fencing, retry and idempotent completion.
- Atomic persistence of report data and job completion.
- JSONL journal/spool, restart resume and result redelivery.

### Allowlist (v0.2.0, migration 009)
- IP, CIDR and domain rule types.
- Default-deny and deny-wins matching.
- Server checks authorization before job creation.
- Agent fetches active rules per job and re-checks before scanner execution.
- CLI: `allowlist add|list|remove`; agent endpoint: `GET /api/v1/agents/allowlist`.
- Domain rules authorize hostnames; resolved CDN IPs do not each need separate allow rules. The current implementation does not pin DNS answers through connection establishment.

### Datasets (migrations 007–008)
- Pinned source adapters, normalization, provenance manifest and checksums.
- PostgreSQL snapshot/record/import-error persistence.
- Idempotent import, automatic per-source refresh and snapshot diff.
- Dataset membership is not scan authorization.

### Observations and capabilities
- Typed TCP observations and HTTP observations (when an HTTP status is returned) are emitted and persisted under `results.observations.observations`, alongside legacy envelope fields.
- Typed TLS handshake metadata (version/cipher/ALPN) is not yet emitted.
- Agents advertise capabilities; the server filters claims. Only `tcp_tls` is registered as a distributed probe kind.
- Timeout and heuristic verdicts are not proof of intentional filtering.

### Process lifecycle
- Linux agent launches scanner in its own process group; cancellation kills the group and `Pdeathsig=SIGKILL` covers abrupt parent death.
- Linux unit and E2E tests cover process-group cleanup.
- Non-Linux fallback does not provide the same descendant-process guarantee.

## Release and CI evidence

- GitHub Release `v0.2.0` is published with five assets.
- Tag `v0.2.0` points to `9bf4b5840e91ca48b74f1a3ff64706c079aa527f`.
- Latest master at audit time: `4eaaf63c34351acacb6a0f11930fb9b6989110fc`.
- CI run `50011504314` for that master commit completed successfully.
- CI uses TimescaleDB on PostgreSQL 15. Local checks also used PostgreSQL 18; other major versions require separate validation.
- Release verification details and unverified gates are in `docs/RELEASE-READINESS.md`.

## Remaining work

1. **Stage 7:** correlate dataset records/snapshots with scan measurements, preserving provenance and time-window semantics.
2. Clean-VM install and service startup from actual release archives.
3. Multi-network validation through the intended TLS reverse proxy.
4. Sustained-load metrics, actionable alerts and operational SLOs.
5. WAL/PITR setup and recurring restore drills.
6. Typed TLS handshake metadata and future DNS/UDP/QUIC probes.
7. Nmap service inspection remains unimplemented and explicitly gated.

## Audit limitations

This review did not deploy the system to independent networks, perform a clean-VM install, configure WAL/PITR, run sustained-load tests or perform a penetration test. The local verification claims above are recorded from the operator's release report and repository release/CI metadata; they must not be upgraded into production acceptance claims without the corresponding infrastructure evidence.

Use `docs/AI/IMPLEMENTATION-STATUS.md` for the current acceptance matrix and `docs/AI/WORK-LOG.md` for dated verification history.
