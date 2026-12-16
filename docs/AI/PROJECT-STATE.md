# CheckRKNTools — project state

**Audit date:** 2026-12-16  
**Audited branch:** `master`  
**Audited commit:** [`438943c982960684b7a3ea35f892bc91fc560750`](https://github.com/Trytonottry/CheckRKNTools/commit/438943c982960684b7a3ea35f892bc91fc560750)  
**Audit type:** bounded static repository review; no source changes or local execution were part of the audit.

## Executive summary

CheckRKNTools is an existing Go-based distributed network-measurement platform. The distributed Control Plane, Agent, job lifecycle, local journal/spool, PostgreSQL/TimescaleDB persistence, basic observability, CI, and role-specific release packaging are already implemented.

The project is **not yet verified as production-ready**. The immediate work is functional acceptance and operational validation, not rebuilding the distributed platform or adding a large number of new probes.

The current roadmap position in `docs/IMPLEMENTATION_PLAN.md`—functional acceptance and release readiness—is broadly correct. The remaining P0 work is clean-host installation and database upgrade compatibility. Real-network multi-vantage validation, reliability edge cases, alert verification, and completion of the typed observation persistence path remain important.

## Repository shape

| Area | Paths | Responsibility |
|---|---|---|
| Scanner | root Go files, including `ip_checker.go`, `diagnose.go`, `journal.go` | TCP/TLS/HTTP-oriented measurements, classification, local journal |
| Control Plane | `server/` | HTTP API, agent/job lifecycle, scheduler, target snapshot handling, metrics |
| Agent | `agent/` | Enrollment, heartbeat, job polling/execution, scanner process supervision, spool and result delivery |
| Bot | `bot/` | Telegram interface and local scanner/reporting path; separate from distributed worker flow |
| Models | `pkg/models/` | API/job models, validation, run configuration, typed observation structures |
| Persistence | `pkg/db/` | PostgreSQL/TimescaleDB operations and migrations |
| Deployment | `deploy/` | Compose, Prometheus/Grafana configuration, systemd units and examples |
| Tests | package `*_test.go`, `scripts/` | Unit, DB-backed, E2E and recovery scenarios |
| CI/release | `.github/workflows/` | CI validation and tagged release packaging/publication |

The module path is `ip_checker`; `go.mod` specifies Go 1.27.3.

## Architecture facts verified in source

### Control Plane and Agent

- The server exposes health, enrollment, heartbeat, job polling, job start/complete/fail, and legacy report-ingestion endpoints.
- Agent endpoints other than enrollment/health require an agent bearer token; the legacy `X-Agent-Token` header is also accepted.
- Enrollment uses one-time enrollment tokens. Agent credentials are persisted locally in the agent state file, with restrictive-permission checks and atomic state-file replacement.
- Agents initiate outbound requests to the Control Plane. The agent configuration requires HTTPS unless the explicit insecure-HTTP testing option is enabled.
- Jobs are immutable specifications with validation and bounded target/port/check counts. Distributed targets currently use public IP literals with optional ports; domain and CIDR targets are not first-class distributed target types.
- Job claims use database transactions, per-agent advisory locking and `FOR UPDATE SKIP LOCKED`. Leases and attempt numbers fence stale attempts. Completion persists scan data and job completion transactionally.
- The scheduler creates deterministic batches from a validated target snapshot and creates jobs for eligible active agents.
- The example configuration leaves the distributed scheduler disabled by default.

### Agent recovery

- The agent keeps a JSONL journal for in-progress scan work and a separate spool for completed reports awaiting delivery.
- A completed result is spooled before delivery; failed delivery leaves it available for retry.
- On Linux, scanner commands run in their own process group. Cancellation kills the process group; `Pdeathsig: SIGKILL` is configured for parent-death cleanup.
- A Linux test exercises process-group cancellation and waits for the child process to exit.
- This is stronger than the older architecture/gap documents describe. The old claim that the child scanner may survive agent termination is stale for the current Linux implementation. Non-Linux behavior should be checked separately if non-Linux agents become a supported deployment target.

### Storage and observations

- PostgreSQL + TimescaleDB is the persistence source of truth.
- Numbered migrations currently run from `001_agent_registry` through `005_run_config`.
- Existing TCP/TLS result observations are written as JSONB with a schema version and probe kind, separately from derived verdicts.
- Typed protocol observation structures exist in `pkg/models/models.go` and are attached to individual `ProbeResult` values. Their validation is present.
- The current database serialization path in `pkg/db/tsdb.go` builds `results.observations` from the legacy TCP/TLS fields (DPI, throttle, HTTP status/block-page and error detail). It does not serialize the typed `ProbeResult.Observations` slice. Therefore the typed observation model is **not yet persisted end-to-end**.
- The known probe-kind registry currently contains only `tcp_tls`. Agent capability negotiation is not present. This is safe for the current single-kind implementation, but must be designed before issuing additional kinds to mixed-version agents.
- `scans.run_config` is a nullable JSONB field added by migration 005. The agent sanitizes the effective configuration and the server validates it.

### Security/configuration observations

- Agent YAML parsing uses `yaml.Decoder.KnownFields(true)`, rejecting unknown fields.
- Server YAML parsing currently uses `yaml.Unmarshal`, which does not reject unknown configuration fields. This is a concrete consistency gap; assess compatibility before tightening it.
- The server defaults to `127.0.0.1:8080`; deployment documentation expects TLS termination at a reverse proxy for remote agents.
- HTTP server timeouts, maximum header size, request-body size limits, JSON decoding behavior, security headers, agent authentication and job-result validation are present.
- The current API is an agent-facing API, not a general user/admin API. Administrative commands operate locally through the server binary and database.

## CI and release evidence

At the audited commit, GitHub Actions CI run [49750305579](https://github.com/Trytonottry/CheckRKNTools/actions/runs/49750305579) completed successfully on 2026-12-16.

The CI workflow includes:
- module download and integrity verification;
- `gofmt`, `go vet`, race-enabled tests and package builds;
- Compose configuration validation and bot image build;
- model-training smoke test;
- `scripts/e2e.sh` and `scripts/e2e_resume.sh`;
- Compose startup and Grafana/Prometheus readiness checks.

The release workflow is tag-triggered, gates archive building on the full CI workflow, builds separate Linux amd64/arm64 Server and Agent archives, validates archive contents and ELF architecture, creates SHA256 checksums, and publishes a GitHub Release.

A green CI run proves only the scenarios implemented in CI. It does **not** prove clean-host installation, upgrade compatibility from an actual previous release database, live multi-network operation, operational alert quality, or backup restoration.

## Current roadmap position

**Functional acceptance and release readiness.**

The distributed platform foundation is implemented. The next priority is to verify the existing product as an operator would deploy and run it:

1. Install the Server and Agent release archives on clean Linux hosts and complete a real authorized scan.
2. Upgrade a representative database from the previous released schema and verify existing data remains usable.
3. Exercise job retries, lease expiry/reassignment, fencing, duplicate completion, revoked agents and transient API/DB failures with DB-backed tests.
4. Run agents from at least two independent networks through the intended TLS reverse-proxy deployment.
5. Verify metrics and actionable alerts during sustained operation.
6. Persist the typed observation payloads end-to-end before adding new probe kinds.

Dataset provenance, DNS, richer TLS/HTTP metadata, UDP, QUIC, richer vantage analytics, target allowlists and retention/SLO work remain later roadmap items. They should not displace the P0 acceptance work.

## Documentation drift found

The following documents do not all describe the same baseline:

- `docs/IMPLEMENTATION_PLAN.md` identifies baseline `51e294e...` and references an older successful CI run. The audited master is now `438943c...`; the current CI run is 49750305579.
- `docs/ARCHITECTURE_AUDIT.md` and `docs/MODULE_GAP_ANALYSIS.md` identify baseline `374b90f...` and still describe the Linux child-process lifecycle issue as open. Current Linux code and tests implement process-group cancellation and parent-death cleanup.
- `docs/OBSERVATIONS.md` and `docs/IMPLEMENTATION_PLAN.md` correctly identify that typed observations are not yet persisted, but the wording about their placement should be checked against the current model: `Observation` is a slice on `ProbeResult`, not a top-level `ReportPayload.Observations` field.
- README status summaries are higher-level and should be reconciled after the acceptance work, not used as the detailed implementation inventory.

These documents should be updated in a later documentation-alignment task after the next implementation milestones, rather than broadening this bounded audit into a full documentation rewrite.

## Audit limitations

This was a static review of the public GitHub repository at the stated commit. The audit did not:
- clone or execute the project locally;
- run Go tests, migrations, release archives or install scripts;
- inspect production database contents or server/agent configuration;
- perform penetration testing or a full threat model;
- deploy agents through a real reverse proxy or independent networks;
- execute backup/restore or upgrade drills.

Use `docs/AI/IMPLEMENTATION-STATUS.md` for the itemized status and next acceptance tasks.
