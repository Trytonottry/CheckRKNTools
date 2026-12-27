# CheckRKNTools 🛡

[English](README.md) · [Русский](README.ru.md)

**An open-source distributed network measurement and diagnostics platform for investigating connectivity anomalies, network filtering, traffic throttling, and possible DPI interference.**

A simple “reachable / unreachable” result is often insufficient. Network restrictions may affect different stages of TCP, TLS, and HTTP communication. CheckRKNTools collects repeatable measurements and compares observations from independent networks and agents.

A single timeout, verdict, or dataset match is not proof of intentional blocking. Findings must remain traceable to raw observations, measurement methodology, time, and vantage point.

[![CI](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml/badge.svg)](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

## Current capabilities

- **TCP/TLS/HTTP measurements** with connection-stage diagnostics, SNI checks, block-page detection, and comparisons between Go's `crypto/tls` and uTLS ClientHello profiles.
- **Distributed DNS measurements** with explicit resolver selection, UDP/TCP transport, truncated-response fallback, RCODE and answer/TTL capture.
- **Repeated measurements and heuristic verdicts** to reduce dependence on a single connection attempt.
- **Controlled throughput measurements** against configured test and control endpoints.
- **Network context enrichment**, including reverse DNS, GeoIP, WHOIS, and ASN information.
- **Distributed measurement architecture** with a central Control Plane and agents deployed in independent networks.
- **Reliable job execution** with agent enrollment, capability negotiation, leases, attempt fencing, bounded batches, retries, and result delivery.
- **Crash/restart recovery** through the agent's local JSONL journal and spool.
- **PostgreSQL and TimescaleDB persistence**, typed TCP/HTTP/DNS observations, dataset snapshots and basic cross-vantage comparison.
- **Prometheus/Grafana monitoring**, an embedded public aggregate research dashboard, and a [Telegram bot](https://t.me/mokerknbot) for self-service agent enrollment and administration.

## Architecture

```text
ip_checker.go, diagnose.go, journal.go   Scanner: TCP/TLS/HTTP probes, verdicts, JSONL journal
server/                                  Control Plane: API, agent registry, jobs, scheduler, metrics
agent/                                   Agent: job polling, scanner execution, result delivery
bot/                                     Telegram bot and local reporting path
pkg/models, pkg/db                       Data models and PostgreSQL/TimescaleDB persistence
deploy/                                  Docker Compose, Grafana, Prometheus, systemd units
scripts/                                 Integration and end-to-end scenarios
docs/                                    Architecture, roadmap, and implementation status
```

### Measurement flow

1. The Control Plane creates a scan job.
2. An eligible agent claims it using an expiring lease and attempt number.
3. The agent runs the scanner. Completed probe results are written to its local JSONL journal/spool.
4. The agent submits the report to the server.
5. The server validates the report and atomically persists results and job completion.

Agents initiate outbound connections to the Control Plane; they do not need publicly accessible inbound ports. Each assigned agent measures the target set independently, allowing observations from different networks to be compared.

## Quick start

Requirements:

- Go version specified in [`go.mod`](go.mod).
- PostgreSQL with TimescaleDB for persistent storage and distributed operation.
- Docker Compose for the bundled database and monitoring stack.

Clone the repository and build the binaries:

```bash
git clone https://github.com/Trytonottry/CheckRKNTools.git
cd CheckRKNTools

go mod download
go mod verify

go build -mod=readonly -o ip_checker .
go build -mod=readonly -o rkn_bot ./bot
go build -mod=readonly -o checkrkn-server ./server
go build -mod=readonly -o checkrkn-agent ./agent
```

These direct Go commands avoid Makefile dependency targets that run `go mod tidy` and may modify module files.

For a local scanner run, prepare an `ips.txt` target file and inspect the available options:

```bash
./ip_checker -h
```

The Makefile also provides `make run-quick`, `make run-full`, and `make bot`. Review the target definitions before running them: build targets invoke `go mod tidy`.

## Control Plane and agents

Start from [`config.example.yaml`](config.example.yaml), configure the database connection and server settings, and protect the resulting file:

```bash
cp config.example.yaml config.yaml
chmod 600 config.yaml
```

At minimum, configure `database.url`. For remote agents, set `server.public_url` to the HTTPS endpoint exposed by your reverse proxy. Keep the API bound to localhost when it is behind Caddy, Nginx, or another TLS reverse proxy.

Start the server:

```bash
./checkrkn-server -config config.yaml
```

Create a one-time enrollment token:

```bash
./checkrkn-server enroll create --config config.yaml --name network-node-01 --ttl 30m
```

Configure the agent using [`deploy/agent-config.example.yaml`](deploy/agent-config.example.yaml). Set the server URL, agent name, enrollment token location, and an absolute path to the `ip_checker` binary. Then start the agent:

```bash
./checkrkn-agent -config /etc/checkrkntools-agent/agent.yaml
```

For installation, service management, credential handling, and enrollment details, see [Agent Registry and Enrollment](docs/AGENT_REGISTRY.md). Linux systemd deployments can use the operator-invoked [self-update workflow](docs/SELF-UPDATE.md) with `--update`; Windows and OpenWrt update adapters are not included.

### Creating scan jobs

Only submit targets belonging to systems and networks you own or are explicitly authorized to measure. **Jobs are default-deny**: every target IP and hostname must be covered by an active allowlist rule or job creation fails. For DNS jobs, the queried DNS name is the allowlist target; the configured resolver is treated as measurement infrastructure. Manage rules with `checkrkn-server allowlist add|list|remove` (see [Installation](docs/INSTALL.md#scan-target-allowlist-required-before-any-job-runs)). Importing a research dataset never grants scan permission.

To create one job for each active agent:

```bash
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --profile standard --ports 443 --domain youtube.com
```

To assign a job to one registered agent, add `--agent-id AGENT_UUID`. To assign it to any one eligible agent instead of creating one job per active agent, use `--any`.

List jobs:

```bash
./checkrkn-server jobs list --config config.yaml --limit 50
```

See [Distributed Scan Jobs](docs/DISTRIBUTED_JOBS.md) for job profiles, scheduling, retries, leases, and result delivery.

## Public research dashboard

The Control Plane serves a read-only research dashboard from the same `checkrkn-server` process at `/`. The frontend is embedded in the Go binary; there is no separate Node.js runtime, frontend build, CDN dependency, or browser-to-database connection.

The dashboard currently provides:
- Overview counters for scans, measurements, active agents and recent anomalies.
- A plain-language chart of completed checks over time and a separate percentage chart for unusual results.
- Filters for date range, provider and aggregation interval, plus temporal and provider analytics.
- Verdict distribution and observed provider aggregates.
- Provider-level verdict comparison across observed agent cohorts, with sample-size and network-diversity caveats.
- Automatic refresh every 30 seconds.

Build and run the server as described above, with `database.url` configured. The dashboard is served on the configured `server.listen_addr`; for a local preview using the default loopback listener, open:

```text
http://127.0.0.1:8080/
```

The JSON API is under `/api/v1/public/dashboard/`. Public responses contain aggregates only; agent identifiers, hostnames, source/target IPs, raw observations, job specifications and credentials are not published. Aggregates are included when at least one registered agent contributes. The dashboard does not apply minimum-cohort suppression; provider labels and sparse aggregates may identify a measurement vantage point. Treat it as operator-facing unless this disclosure is explicitly accepted.

The dashboard is covered by automated tests. Before changing the public deployment, rebuild the Go server and synchronize the static web gateway assets where applicable. Keep the public API behind TLS and rate limiting, keep PostgreSQL private, and review aggregate disclosure. Before internet exposure, use a TLS reverse proxy, apply API rate limiting, keep PostgreSQL private, back up the database, and validate the aggregate output. See [Public dashboard operations and API](docs/PUBLIC-DASHBOARD.md).

## Connecting your Linux agent

Open a private chat with [@mokerknbot](https://t.me/mokerknbot) and send `/connect my-node`. The bot returns a one-time enrollment token and a ready-to-copy installation command. Use `/agents` to list your agents and `/agent-revoke AGENT_ID` to revoke one of your own agents. The installer supports systemd-based Linux on amd64 and arm64, downloads the latest release, verifies its SHA-256 checksum, creates a restricted service account and enables the service. The token is entered through a hidden prompt, not a shell argument. See [Agent quick start](docs/AGENT-QUICKSTART.md).

## Docker Compose

The bundled Compose stack provides TimescaleDB and monitoring services:

```bash
cd deploy
cp env.example .env
# Edit .env and set the required credentials.
docker compose up -d
```

To start the optional bot service:

```bash
docker compose --profile bot up -d --build
```

The default Grafana address is [http://127.0.0.1:3000](http://127.0.0.1:3000). Server Prometheus metrics are controlled by `server.metrics_listen_addr` in the configuration.

## Verdicts

| Verdict | Observed condition |
|---|---|
| `OK` | No detected anomaly. |
| `INDETERMINATE` | Insufficient transport evidence after bounded retries; not a blocking verdict. |
| `MEASUREMENT_ERROR` | The measuring host could not perform a reliable probe (local resource or permission issue). |
| `PORT_CLOSED` | The target actively refused the TCP connection. |
| `UNREACHABLE` | Legacy verdict retained for historical records; new transport failures use `INDETERMINATE`. |
| `SNI_BLOCK_SUSPECTED` | The connection fails with the target SNI but succeeds without it or with a control value. |
| `TLS_FINGERPRINT_SUSPECTED` | Only one of the tested ClientHello profiles fails. |
| `TLS_BLOCK_SUSPECTED` | TCP is reachable, but all tested TLS handshakes fail. |
| `TLS_UNAVAILABLE` | The server responds, but TLS negotiation does not complete. |
| `HTTP_BLOCKPAGE` | HTTP 451 or a recognized block page is returned. |
| `UNSTABLE` | TCP attempts disagree, or packet loss/high connection jitter is observed. |

Verdicts ending in `_SUSPECTED` are heuristic. Correlate results from multiple agents using the Telegram bot's `/compare` command, `checkrkn-server analyze vantage`, or Grafana.

SNI checks run on port 443. HTTP block-page checks run on ports 80 and 443.

## Observations and methodology

Scan results retain the agent-side measurement timestamp (`observed_at`), methodology version (`methodology_version`), and a JSONB observation envelope. Typed TCP observations preserve each bounded connection attempt; TLS handshake metadata (version, cipher suite, ALPN) and HTTP/DNS measurements are persisted as typed observations. Transient TCP errors may be retried (two attempts by default, hard maximum three) with bounded backoff and a per-agent process-wide rate limiter. New verdicts distinguish `INDETERMINATE`, `MEASUREMENT_ERROR`, `PORT_CLOSED`, and `UNSTABLE`; a timeout alone is not evidence of blocking.

Agent capability negotiation is implemented: agents advertise supported probe kinds, the server stores normalized capabilities, and job claims are filtered accordingly. The currently implemented distributed probe kinds are `tcp_tls` and `dns`; model types for other protocols do not mean those probes are implemented.

Cross-agent comparisons use the latest overlapping results from the last 24 hours and group by methodology version plus measurement profile. They report conclusive sample size, agreement/disagreement, indeterminate and unknown-quality samples, and provider/ASN diversity. Network diversity is only a proxy for independence; agreement is corroboration, not proof. The schema does not yet track which agents were expected to measure each target, so missing observations are not guessed.

## Throughput measurements

Configure both `speed_url` (the test file served through the target domain) and `speed_control_url` (the control endpoint). The current heuristic flags a result when throughput is below 25% of the control measurement and below 10 Mbps. The best of three measurements is used.

A throughput test runs once per scanner invocation, not once per IP. Private-network addresses are not accepted as scan targets.

## Datasets and research workflow

Dataset ingestion is implemented (Stage 2): pinned upstream adapters, provenance-preserving snapshots, PostgreSQL persistence, automatic refresh, and snapshot diffing. Dataset-to-measurement correlation (Stage 7) is not yet implemented.

Dataset membership must not be treated as authorization to scan a target. Research datasets and operator-approved target allowlists (`scan_target_rules` plus versioned bulk IP lists) are separate concepts. Current agents rely on server-side authorization immediately before job start; legacy agents must be upgraded before bulk-only target lists are scheduled.

The repository also contains an experimental model-training workflow:

```bash
pip install -r requirements-ml.txt
python train_model.py reports/ml_dataset.csv
```

Training labels are derived from CheckRKNTools verdicts. They are not independent ground truth and must not be interpreted as proof of network blocking.

### External dataset ingestion (Stage 2)

`cmd/dataset-import` imports pinned external network datasets (IP/CIDR/domain
lists) with full provenance. It always writes file artifacts (`records.tsv`,
`records.json`, `errors.tsv`, `manifest.json`) and optionally persists the
snapshot to PostgreSQL when `-db` or `DB_URL` is set:

```bash
# file-only mode
go run ./cmd/dataset-import \
  -source hxehex/russia-mobile-internet-whitelist \
  -repo https://github.com/hxehex/russia-mobile-internet-whitelist \
  -commit <pinned-sha> -path whitelist.txt -declared-at 2026-07-24 \
  -license MIT -url https://raw.githubusercontent.com/<owner>/<repo>/<sha>/<path> \
  -out /tmp/dataset-out

# with PostgreSQL persistence (DB_URL env or -db flag)
DB_URL='postgres://user:pass@host:5432/dbname' \
  go run ./cmd/dataset-import ... -out /tmp/dataset-out
```

Re-importing byte-identical content for the same source is idempotent
(`dataset_snapshots` is unique on `(source_id, normalized_sha256)`); a changed
snapshot is stored as a new version. Malformed input lines are recorded in
`dataset_import_errors`, never silently dropped. Schema rationale:
`docs/AI/DATASET-PERSISTENCE.md`.

## Security and responsible use

- Only measure systems and networks you own or are explicitly authorized to test.
- Administrative Telegram bot commands are restricted to `telegram.admins`; self-service agent enrollment is available to any user in a private chat.
- Scanner subprocesses are invoked with `exec.Command` and an argument array, not constructed shell command strings.
- Keep `config.yaml` out of version control and restrict its permissions (typically `0600`). Do not expose tokens in logs or reports.
- Current target validation restricts scan targets to public IP addresses; concurrency and timeouts limit measurement load.
- Do not submit large target lists or run high-volume measurements without the agent/network owner's consent.

Target allowlists are enforced when the server creates a job and rechecked atomically by the server immediately before execution. Manual rules support IP, CIDR, and domain entries; versioned bulk lists support millions of exact public IPs. Deny rules take precedence and the policy is default-deny. Domain rules authorize the hostname; resolved CDN IPs are not individually required to have separate rules. Imported datasets never grant scan permission. Nmap integration is not currently implemented; any future service inspection must be opt-in, narrowly scoped, auditable, and restricted to explicitly authorized targets. A traceroute result or imported dataset must never automatically authorize scanning.

## Testing and CI

GitHub Actions runs formatting and static checks, tests with TimescaleDB, builds, and end-to-end scenarios.

The main end-to-end scripts include:

- `scripts/e2e.sh` — server, agent, scanner, manual and scheduled jobs, and metrics.
- `scripts/e2e_resume.sh` — multiple agents, server restart during a job, and agent termination/recovery using the local journal. Test targets use TEST-NET-3 addresses (RFC 5737), reserved for documentation.

Run the Go test suite locally:

```bash
go test ./...
go test -race ./...
go vet ./...
```

## Project status and roadmap

The current `master` branch contains the distributed Server/Agent foundation, reliable job lifecycle, PostgreSQL/TimescaleDB persistence, typed TCP/HTTP/DNS observations, distributed DNS jobs, the public aggregate dashboard, and capability negotiation. These capabilities have automated test coverage, but CI success is not equivalent to production acceptance.

| Workstream | Current status |
|---|---|
| Distributed Server/Agent platform | Implemented; production deployment acceptance remains |
| Typed observation persistence | Implemented for current TCP/HTTP/DNS observations |
| Agent capability negotiation | Implemented; `tcp_tls` and `dns` are registered distributed probe kinds |
| Dataset ingestion and provenance | Implemented (Stage 2): pinned adapters, PostgreSQL persistence, refresh, diff |
| Multi-source automatic dataset refresh and snapshot diff | Implemented |
| DNS distributed measurements | Implemented in source; operator acceptance pending |
| UDP and QUIC probes | Planned |
| Target allowlists | Implemented (server-side, default-deny; versioned bulk IP lists) |
| Dataset-to-measurement correlation | Planned (Stage 7) |
| Nmap service inspection | Not implemented; gated on explicit authorization controls |
| v0.2.1 release | Published; historical release record |
| v0.3.0 | Dashboard analytics, Telegram agent onboarding and ownership, and Linux agent installer published |

The strategic roadmap is in [`docs/ROADMAP.md`](docs/ROADMAP.md). The implementation matrix is in [`docs/AI/IMPLEMENTATION-STATUS.md`](docs/AI/IMPLEMENTATION-STATUS.md), and the detailed near-term plan is in [`docs/IMPLEMENTATION_PLAN.md`](docs/IMPLEMENTATION_PLAN.md).

The roadmap separates dataset-to-measurement correlation from optional Nmap inspection. Nmap is a later, gated capability in the current roadmap and must not run against arbitrary traceroute hops or imported dataset entries.

Current limitations include:

- The Telegram bot runs the scanner locally rather than dispatching measurements through remote agents.
- Linux agents use process-group cancellation and a parent-death signal to terminate the scanner when the agent is stopped or killed. The non-Linux fallback uses standard child-process cancellation and does not provide the same process-group guarantee.
- DNS is implemented as a distributed probe kind; UDP and QUIC/HTTP3 are not implemented as separate distributed probe kinds.
- Dataset-to-measurement correlation (Stage 7) is not implemented.
- Nmap integration is not implemented.
- Dashboard code and aggregate API are implemented and covered by automated tests. Production exposure, real-database review, TLS/rate limiting and disclosure acceptance are operator-managed deployment checks; CI cannot verify the live environment.
- Clean-VM installation from the published archives, multi-network production validation, sustained-load alerting, and WAL/PITR remain operator-infrastructure tasks.

## System requirements

See [System Requirements](docs/SYSTEM-REQUIREMENTS.md) for role-specific OS, CPU, memory, storage, database and network requirements, including clearly labeled sizing estimates.

## Operations

- [System requirements](docs/SYSTEM-REQUIREMENTS.md) — Server, Agent and database sizing
- [Installation](docs/INSTALL.md) — release archives, server/agent setup, allowlist
- [Upgrade](docs/UPGRADE.md) — rolling upgrades, migration behavior, compatibility
- [Backup and restore](docs/BACKUP-RESTORE.md) — pg_dump procedure, verified restore steps
- [Agent Registry and Enrollment](docs/AGENT_REGISTRY.md)
- [Distributed Scan Jobs](docs/DISTRIBUTED_JOBS.md)
- [Public research dashboard](docs/PUBLIC-DASHBOARD.md) — API, aggregate privacy rules and data publication constraints
- [Node.js website](docs/WEB-DEPLOYMENT.md) — unified public site, Dashboard gateway and systemd deployment
- [Telegram bot deployment](docs/BOT-DEPLOYMENT.md) — systemd deployment, configuration and proxy setup
- [v0.3.0 release readiness](docs/RELEASE-READINESS-v0.3.0.md) — historical release, migration and rollout notes
- [Changelog](CHANGELOG.md) — release history and unreleased changes

## Contributing

Contributions to code, measurement methodology, testing, infrastructure, and documentation are welcome. Read [`CONTRIBUTING.md`](CONTRIBUTING.md) before opening a pull request.

## License

CheckRKNTools is released under the MIT License. See [`LICENSE`](LICENSE).
