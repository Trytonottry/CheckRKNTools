# CheckRKNTools: architecture status

**Reviewed baseline:** `master` at [`4eaaf63c34351acacb6a0f11930fb9b6989110fc`](https://github.com/Trytonottry/CheckRKNTools/commit/4eaaf63c34351acacb6a0f11930fb9b6989110fc)  
**Release baseline:** [`v0.2.0`](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.0), tag commit `9bf4b5840e91ca48b74f1a3ff64706c079aa527f`  
**Review date:** 2026-12-17

This document describes the source state at the reviewed master commit. Deployment acceptance limitations are tracked separately in [RELEASE-READINESS.md](RELEASE-READINESS.md).

## Subsequent implementation note — 2026-12-23

The reviewed baseline above predates the bulk target-list work. Current master adds:

- Migration 011: immutable versioned bulk exact-IP lists stored as PostgreSQL INET rows with exact-match indexes.
- Streaming COPY import, strict validation, SQL deduplication, source SHA-256/provenance, atomic activation and explicit rollback.
- Scheduler selection through job_scheduler.target_list; the active version is pinned and streamed into the existing bounded jobs.
- Indexed set-based SQL checks for bulk membership and exact manual IP rules; only CIDR/domain rules are loaded into Go. Default-deny and deny precedence are preserved globally.
- Bulk scheduler batches remove individually denied IPs and verify that the pinned source version remains active; an empty filtered batch is skipped.
- Bulk lists can be deactivated without deleting version history; rollback can reactivate retained versions. Version history exposes source, provenance and confirmer metadata.
- Server-side reauthorization at job start, coordinated with allowlist mutations. Current agents no longer download the global ruleset; legacy agents must be upgraded before bulk-only targets are scheduled.

The 4-million-entry full-scale benchmark has not yet been performed. Import duration, peak memory, table/index growth, WAL volume, and per-batch authorization latency remain acceptance measurements.

## Components

| Component | Location | Responsibility |
|---|---|---|
| Control Plane | `server/` | HTTP API, agent registry, enrollment, job queue, scheduler, allowlist administration, metrics |
| Agent | `agent/` | Enrollment, heartbeat, job polling, server-authorized start, scanner supervision, JSONL journal/spool, result delivery |
| Scanner | `ip_checker.go`, `diagnose.go`, `journal.go` | TCP/TLS/HTTP measurements, throughput checks, verdicts, network context, journal |
| Telegram bot | `bot/` | Local scanner execution and reporting; separate from distributed queue |
| Persistence | `pkg/db/` | PostgreSQL + TimescaleDB schema, migrations, jobs, datasets, allowlists and observations |
| Dataset pipeline | `pkg/dataset/`, `cmd/dataset-import/` | Normalization, provenance manifests, pinned adapters, import/export and snapshot diff |
| Policy engine | `pkg/allowlist/` | IP/CIDR/domain matching, canonicalization, deny precedence and default-deny |
| Deployment | `deploy/` | Compose, Prometheus/Grafana, systemd units and configuration examples |
| Tests | Go tests, `scripts/` | Unit, DB integration, E2E and recovery scenarios |

## Distributed execution

1. The Control Plane creates a manual or scheduled job.
2. Job creation validates the requested targets against the active allowlist. Uncovered targets are rejected.
3. Eligible agents poll over outbound authenticated HTTPS. The server filters jobs by the agent's registered capabilities.
4. A claim is protected by a lease and attempt number; stale attempts are fenced.
5. Immediately before execution, the agent asks the server to start the leased job; the server reauthorizes the persisted specification under the allowlist mutation lock. Current agents do not download the global ruleset.
6. The scanner records completed work in a local JSONL journal/spool. The agent delivers the report.
7. The server validates the report and atomically persists scan/results and job completion.

Manual job semantics:
- no `--agent-id` or `--any`: create a separate job for each eligible active agent;
- `--agent-id`: pin the job to one registered agent;
- `--any`: assign one job to one eligible agent.

Each agent independently measures the full target set assigned to it. This supports comparison across independent networks. The scheduler is disabled in the example configuration.

## Target authorization

Migration 009 adds `scan_target_rules`. The policy is default-deny:
- supported rule kinds: IP, CIDR and domain;
- explicit deny rules take precedence over allow rules;
- server enforcement occurs before job creation;
- agent enforcement re-fetches rules for each job and validates targets before launching the scanner;
- domain rules authorize the hostname. Resolved CDN addresses are not each required to have separate IP rules; IP-literal targets are checked directly;
- dataset membership never grants scan permission.

This is an authorization gate, not a guarantee that a remote hostname will resolve to the same address at connection time. DNS pinning/rebinding resistance is a separate design concern.

## Storage and observations

PostgreSQL + TimescaleDB is the source of truth. The v0.2.0 schema includes migrations 001–009, covering the agent/job foundation, run configuration, capabilities, dataset snapshots/refresh state and target rules.

- `scans.run_config` stores sanitized effective run configuration.
- `results.observations` stores the legacy schema-1 TCP/TLS envelope and, when present, typed observations under the `observations` key.
- The scanner emits typed TCP observations and HTTP observations when the HTTP probe returns a status; the distributed DNS executor emits typed DNS observations through the same JSONB envelope.
- TLS handshake version/cipher/ALPN are not yet emitted as a typed TLS observation.
- Capability negotiation is implemented. Only `tcp_tls` is currently registered as a distributed probe kind.
- Dataset snapshots preserve source/provenance metadata and normalized records; refresh state is persisted; snapshot diff is available.

A verdict is a derived classification, not ground truth. A timeout alone does not prove intentional filtering. Dataset membership is not a measurement and is not authorization.

## Process lifecycle and recovery

Agents maintain an in-progress JSONL journal and a spool for completed reports awaiting acknowledgement. Delivery retries after network failure and can resume after agent restart.

On Linux, the scanner runs in a separate process group; cancellation kills the group, and `Pdeathsig=SIGKILL` handles abrupt parent death. Linux unit and E2E tests cover this. The non-Linux fallback uses standard child-process cancellation and does not provide the same process-group guarantee.

## Security and deployment boundaries

- Agents initiate outbound connections; they need no inbound public listener.
- Enrollment tokens are one-time and short-lived; permanent credentials are stored server-side as hashes and locally in restricted agent state.
- HTTPS is required by default; insecure HTTP is intended only for isolated development/testing.
- Keep the API on loopback behind a TLS reverse proxy.
- Restrict server configuration, agent state, enrollment tokens and spool permissions.
- Only measure systems/networks for which the operator has authorization.
- Nmap and unrestricted third-party discovery are not implemented.

## CI and release verification

GitHub Actions validates formatting, vet, race-enabled tests, builds, database-backed tests, Compose configuration, bot image build, ML smoke test, E2E/recovery scripts and monitoring-stack readiness. The release workflow gates publication on CI, builds Linux amd64/arm64 Server and Agent archives, validates archive contents and publishes SHA256SUMS.

For v0.2.0, CI passed on the release tag. The CI database baseline is TimescaleDB on PostgreSQL 15; local validation also used PostgreSQL 18. Compatibility with other major versions must be tested separately.

## Remaining gaps

1. Clean-VM installation and service startup from the actual published archives.
2. Multi-network validation with agents behind the intended TLS reverse proxy.
3. Sustained-load alerting and operational SLO validation.
4. WAL archiving/PITR configuration and restore drills.
5. Dataset-to-measurement correlation (Stage 7).
6. TLS typed handshake metadata; DNS, UDP and QUIC distributed probes.
7. Richer vantage analytics and retention/compression policy.

See [RELEASE-READINESS.md](RELEASE-READINESS.md), [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md) and [AI/IMPLEMENTATION-STATUS.md](AI/IMPLEMENTATION-STATUS.md) for acceptance details.


## Public research dashboard (2026-12-22)

The current master includes a public read-only dashboard embedded in the existing `checkrkn-server` binary. The frontend is static HTML/CSS/vanilla JavaScript with inline SVG; it has no separate runtime or datastore. The browser reads only the server's aggregate API.

Implemented surfaces:
- `GET /` serves the embedded dashboard.
- `GET /api/v1/public/dashboard/overview`
- `GET /api/v1/public/dashboard/timeseries?range=24h|7d|30d`
- `GET /api/v1/public/dashboard/verdicts?range=24h|7d|30d`
- `GET /api/v1/public/dashboard/providers?range=24h|7d|30d`
- `GET /api/v1/public/dashboard/comparison?range=24h|7d|30d`

The API applies bounded ranges/timeouts and includes aggregates from a single registered agent. It does not apply minimum-cohort suppression; provider labels and sparse aggregates may identify the measurement vantage point. Browser security headers are applied by the server.

CI #217 passed on 2026-12-22 after correcting Go formatting and integration-test cleanup order. Handler tests and DB-backed query/suppression tests exist. However, the dashboard has not yet been previewed against the operator's intended database, reviewed with real data, load-tested, or deployed publicly. CI is not production acceptance.
