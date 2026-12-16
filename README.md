# CheckRKNTools 🛡

**An open-source distributed network measurement and diagnostics platform for investigating connectivity anomalies, network filtering, and possible DPI interference.**

A simple “reachable / unreachable” result is often insufficient. Network restrictions may involve traffic-management systems, allowlists, SNI-based filtering, and TLS fingerprint inspection. CheckRKNTools helps identify the connection stage at which a failure occurs and compare measurements across independent networks. A single measurement is not proof of intentional blocking: conclusions require corroborating observations from multiple vantage points.

[![CI](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml/badge.svg)](https://github.com/Trytonottry/CheckRKNTools/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

## Features

- TCP, TLS, and HTTP measurements, including comparisons between Go's `crypto/tls` and uTLS with a Chrome 120 ClientHello profile.
- Per-target verdicts based on repeated handshake attempts and majority voting.
- Controlled throughput measurements to identify possible artificial throttling.
- Network context: reverse DNS, GeoIP, WHOIS, and ASN information.
- Distributed measurements using a central server and agents deployed in independent networks.
- PostgreSQL and TimescaleDB storage, vantage-point comparison (`vantage_comparison`), and Prometheus/Grafana monitoring.
- Telegram bot for checks, reports, and cross-vantage comparison (`/compare`).
- Experimental dataset export and model-training workflow.

## Architecture

```text
ip_checker.go, diagnose.go, journal.go   Scanner: probes, verdicts, JSONL journal
server/                                  Control Plane: API, agent registry, jobs, scheduler, metrics
agent/                                   Agent: fetches jobs, runs the scanner, delivers results
bot/                                     Telegram bot
pkg/models, pkg/db                       Data models and PostgreSQL/TimescaleDB integration
deploy/                                  Docker Compose, Grafana, Prometheus, systemd units
scripts/                                 End-to-end tests
docs/                                    Architecture documentation and implementation plan
```

### Measurement flow

1. The Control Plane creates a scan job.
2. An agent claims the job using an expiring lease and an attempt number.
3. The agent runs the scanner. Completed probes are written to a local JSONL journal/spool.
4. The agent submits the report to the server.
5. The server validates the report and stores the scan and its results in a database transaction.

Each active agent independently measures the full target set assigned to it. This makes it possible to compare observations from different networks. Agents initiate outbound connections to the Control Plane; they do not need publicly accessible inbound ports.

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

These direct Go commands avoid the Makefile dependency targets, which run `go mod tidy` and may modify module files.

For a local scanner run, prepare an `ips.txt` target file and use:

```bash
./ip_checker -h
```

The Makefile also provides `make run-quick`, `make run-full`, and `make bot`. Review the target definitions before running them: build targets invoke `go mod tidy`.

## Control Plane and agents

The central server requires a configuration file with a database connection and server settings. Start from [`config.example.yaml`](config.example.yaml), configure the required values, and protect the resulting file:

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

For production installation, service management, credential handling, and enrollment details, see [Agent Registry and Enrollment](docs/AGENT_REGISTRY.md).

### Creating scan jobs

Prepare a file containing public IP targets that you are authorized to measure. To create one job for each active agent:

```bash
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --profile standard --ports 443 --domain youtube.com
```

To assign a job to one specific registered agent, add `--agent-id AGENT_UUID`. To assign it to any one eligible agent instead of creating one job per active agent, use `--any`.

List jobs:

```bash
./checkrkn-server jobs list --config config.yaml --limit 50
```

See [Distributed Scan Jobs](docs/DISTRIBUTED_JOBS.md) for job profiles, scheduling, retries, leases, and result delivery.

## Docker Compose

The bundled Compose stack provides TimescaleDB and the monitoring services:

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
| `UNREACHABLE` / `PORT_CLOSED` | TCP connection could not be established / the port actively refused the connection. |
| `SNI_BLOCK_SUSPECTED` | The connection fails with the target SNI but succeeds without it or with a control value. |
| `TLS_FINGERPRINT_SUSPECTED` | Only one of the tested ClientHello profiles (Go or Chrome 120) fails. |
| `TLS_BLOCK_SUSPECTED` | TCP is reachable, but all tested TLS handshakes fail. |
| `TLS_UNAVAILABLE` | The server responds, but TLS negotiation does not complete. |
| `HTTP_BLOCKPAGE` | HTTP 451 or a recognized block page is returned. |
| `UNSTABLE` | Packet loss or high TCP connection jitter is observed. |

Verdicts ending in `_SUSPECTED` are heuristic and should not be treated as proof based on one network. Correlate results from multiple agents using the Telegram bot's `/compare` command, `checkrkn-server analyze vantage`, or Grafana.

SNI checks run on port 443. HTTP block-page checks run on ports 80 and 443.

## Raw observations and methodology

The `results` records store the agent-side measurement timestamp (`observed_at`), the methodology version (`methodology_version`), and JSONB `observations` containing details such as individual TLS attempt outcomes, HTTP status, and measurement data. Keeping observations separate from derived verdicts makes it possible to reassess results when classification rules change.

## Throughput and throttling measurements

Configure both `speed_url` (the test file served through the target domain) and `speed_control_url` (the control endpoint). The current heuristic flags a result when throughput is below 25% of the control measurement and below 10 Mbps. The best of three measurements is used.

A throughput test runs once per scanner invocation, not once per IP. Private-network addresses are not accepted as targets.

## Dataset and model (experimental)

The repository includes an experimental model-training workflow:

```bash
pip install -r requirements-ml.txt
python train_model.py reports/ml_dataset.csv
```

Training labels are generated from CheckRKNTools verdicts. They are not independent ground truth and must not be interpreted as proof of network blocking. A dedicated database-to-dataset export module is part of the implementation plan.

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

- The Telegram bot responds only to users listed in `telegram.admins`.
- The scanner invokes subprocesses with `exec.Command` and an argument array; it does not construct shell command strings.
- Keep `config.yaml` out of version control and restrict its permissions (typically `0600`). Do not expose tokens in logs or reports.
- Scan targets are restricted to public IP addresses; concurrency and timeouts limit measurement load.
- Only measure systems and networks you own or are explicitly authorized to test.
- Do not submit large target lists or run high-volume measurements without the agent/network owner's consent.

## Testing and CI

GitHub Actions runs formatting and static checks, tests with TimescaleDB, builds, and end-to-end scenarios.

The main end-to-end scripts are:

- `scripts/e2e.sh` — server, agent, scanner, manual and scheduled jobs, and metrics.
- `scripts/e2e_resume.sh` — multiple agents, server restart during a job, and agent termination/recovery using the local journal. The test targets use TEST-NET-3 addresses (RFC 5737), which are reserved for documentation.

Run the Go test suite locally with:

```bash
go test ./...
go test -race ./...
go vet ./...
```

## Project status and roadmap

The distributed client/server implementation, agent lifecycle, job reliability controls, TimescaleDB storage, and JSONL recovery are implemented and covered by CI. The typed observation model is present and validated, but its payload is not yet written to the database. Remaining work includes:

- Persisting the typed, protocol-neutral observation envelope end-to-end.
- Additional DNS, UDP, and QUIC probes.
- Deeper protocol analysis.
- Controlled streaming measurements against project-owned endpoints.
- Target allowlists and expanded analytics.
- Traceroute-based investigation of possible filtering locations.

See the [Implementation Plan](docs/IMPLEMENTATION_PLAN.md), [Architecture Audit](docs/ARCHITECTURE_AUDIT.md), and [Module Gap Analysis](docs/MODULE_GAP_ANALYSIS.md) for details and known gaps.

Current limitations include:

- The Telegram bot runs the scanner locally rather than dispatching measurements through remote agents.
- Linux agents use process-group cancellation and a parent-death signal to terminate the scanner when the agent is stopped or killed. The non-Linux fallback uses the standard child-process cancellation and does not provide the same process-group guarantee.
- DNS, UDP, and QUIC probes are not implemented yet.

## Contributing

Contributions to code, measurement methodology, testing, infrastructure, and documentation are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a pull request.

## License

CheckRKNTools is released under the MIT License. See [LICENSE](LICENSE).
