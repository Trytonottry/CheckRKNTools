# CheckRKNTools: architecture status

**Reviewed revision:** `master` at `438943c982960684b7a3ea35f892bc91fc560750` (2026-12-16).

This document describes the implementation at the reviewed revision. The earlier PHASE 0 audit based on commit `0107157` is historical and must not be used as a description of current behavior.

## Components

| Component | Location | Current responsibility |
|---|---|---|
| Control Plane | `server/` | HTTP API, agent registry, job queue, scheduler, administrative CLI, metrics |
| Agent | `agent/` | Enrollment, heartbeat, job polling/execution, scanner invocation, local journal/spool, result delivery |
| Scanner | `ip_checker.go`, `diagnose.go`, `journal.go` | TCP/TLS/HTTP measurements, throughput checks, verdicts, network context, journal |
| Telegram bot | `bot/` | Local scanner execution, reports, and vantage comparison; it is not a distributed queue worker |
| Persistence | `pkg/db/` | PostgreSQL + TimescaleDB schema, migrations, jobs, reports, and observations |
| Models | `pkg/models/` | API structures, job specifications, target parsing, validation |
| Deployment | `deploy/` | Compose stack, monitoring configuration, systemd units |
| Tests | `scripts/` and Go tests | Unit, database integration, end-to-end, and recovery coverage |

## Distributed job flow

1. The server creates manual or scheduled jobs.
2. Each eligible agent independently receives its own job for the full target set; the scheduler splits large target lists into bounded batches.
3. An agent claims a job under a lease and attempt number, then reports that the attempt has started.
4. The scanner records progress and completed results in a local JSONL journal/spool.
5. The agent submits the report. The server stores scan/results and marks the job complete in one database transaction.
6. Lease expiry and attempt fencing prevent an older attempt from completing a newer claim. Persisted agent-side work can be retried after restart.

Manual jobs can target one agent with `--agent-id`, or one eligible agent with `--any`; without either option, a separate job is created for each eligible active agent. The scheduler is configurable and disabled by default in the example configuration.

## Storage and observations

The source of truth is PostgreSQL with TimescaleDB. Base `scans` and `results` tables are initialized by code; numbered migrations add registry, job, network-observation, and measurement fields.

The current result model includes the agent-side observation timestamp, a methodology version, and a legacy JSONB envelope for selected TCP/TLS outcomes (DPI attempts, HTTP status, and throttle metadata). `models.Observation` defines typed protocol payloads and is validated inside `ProbeResult`, but the scanner does not yet emit those payloads and the database writer does not persist them. It is therefore a model foundation, not an end-to-end observation pipeline.

The database also stores agent network observations and supports cross-vantage comparison. A verdict remains a derived classification; a timeout alone is not proof of intentional filtering.

## Security and deployment

- Agents initiate outbound HTTPS connections; no inbound listener is required on an agent.
- Enrollment tokens are short-lived and one-time; permanent agent credentials are stored server-side as hashes.
- Agent configuration parsing rejects unknown YAML fields. Server configuration currently uses ordinary YAML unmarshalling and does not provide the same strict-field guarantee.
- The API defaults to localhost and is intended to be placed behind a TLS reverse proxy.
- The agent systemd unit runs as a dedicated unprivileged user with a writable state directory.
- Target parsing currently models IP addresses with an optional port; domain and CIDR target management are not implemented as first-class distributed job targets.

## Verification coverage

The GitHub Actions CI workflow currently performs:

- Go module download and integrity verification;
- gofmt check, `go vet`, race-enabled Go tests, and package builds;
- Compose configuration validation and bot image build;
- model-training smoke test using generated sample data;
- `scripts/e2e.sh` and `scripts/e2e_resume.sh`;
- Compose stack startup and readiness checks for Grafana and Prometheus.

The recovery E2E scenario uses two agents and exercises server restart and agent termination/recovery. On Linux, the scanner is launched in a separate process group with a parent-death signal; unit and E2E coverage verify that cancellation or hard agent termination does not leave the scanner running. This guarantee is Linux-specific; the non-Linux fallback retains standard child-process cancellation.

CI currently uses TimescaleDB based on PostgreSQL 15. Compatibility with other PostgreSQL/TimescaleDB versions must be validated separately; the CI database version alone is not a compatibility guarantee.

## Known limitations and next engineering work

1. **Release installation validation:** archives now include role-specific configuration templates and systemd units, and the release workflow validates their presence. A clean-host install and service startup are still required.
2. **Observation persistence:** the typed envelope is modeled and validated, but not yet emitted by the scanner or persisted by the database writer. Complete this path with backward-compatible storage and tests before adding more protocols.
4. **Target model and policy:** current distributed target parsing is IP-oriented. Domain/CIDR datasets, allowlists, provenance, and authorization policy need a deliberate design.
5. **Dataset lifecycle:** export/training exists experimentally; source provenance, immutable/versioned snapshots, ingestion history, and reproducible dataset lifecycle are incomplete.
6. **Protocol coverage:** DNS, UDP, QUIC/HTTP3 and deeper TLS/HTTP metadata are not implemented as a coherent probe set.
7. **Operations:** retention/compression policy, backup/restore drills, and production alerting/operational SLOs need deployment-specific decisions.

The Telegram bot currently runs the scanner locally rather than dispatching through remote agents. This is a separate execution path, not evidence that the distributed agent pipeline is missing.
