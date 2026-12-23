# Installation

CheckRKNTools consists of a control-plane server, one or more agents, and a
PostgreSQL+TimescaleDB database. Agents dial out to the server; no inbound
ports are needed on agents.

## Prerequisites

- Linux amd64 or arm64.
- PostgreSQL with a compatible TimescaleDB extension; the CI baseline is TimescaleDB on PostgreSQL 15. Validate other major versions separately
  (`CREATE EXTENSION timescaledb` must succeed for the database user).
- Go version specified in `go.mod` (currently Go 1.27.3) only if building from source.

## From a release archive

Each release publishes four archives plus `SHA256SUMS`:

    checkrntools_<version>_server_linux_<arch>.tar.gz
    checkrntools_<version>_agent_linux_<arch>.tar.gz

Verify and unpack:

    sha256sum --check SHA256SUMS
    tar -xzf checkrntools_<version>_server_linux_amd64.tar.gz
    tar -xzf checkrntools_<version>_agent_linux_amd64.tar.gz

## Server

1. Copy `checkrkn-server`, `config.example.yaml`, `checkrkn-server.service`
   to the host (e.g. `/opt/checkrkn/`).
2. Create the database and enable TimescaleDB:

       createdb checkrkn
       psql checkrkn -c 'CREATE EXTENSION timescaledb'

3. Copy `config.example.yaml` to `config.yaml` and set at minimum:

       database:
         url: "postgres://user:pass@127.0.0.1:5432/checkrkn?sslmode=require"
       server:
         listen_addr: "127.0.0.1:8080"   # bind loopback behind a TLS proxy
         public_url: "https://checkrkn.example.com"

4. Install the unit:

       install -m 0644 checkrkn-server.service /etc/systemd/system/
       systemctl daemon-reload && systemctl enable --now checkrkn-server

5. Verify: `curl http://127.0.0.1:8080/health` returns `{"status":"ok"}`.

The server creates or updates the schema automatically on startup by applying pending migrations. Back up the database before upgrading or starting a new server version against an existing database. Keep the API on loopback and terminate TLS at a reverse proxy.

## Agent

1. Copy `checkrkn-agent`, `ip_checker`, `agent-config.example.yaml`,
   `checkrkn-agent.service` to the agent host.
2. On the server, create an enrollment token:

       checkrkn-server enroll create --name agent-1 --ttl 30m

3. Configure `agent-config.example.yaml` → `agent-config.yaml`:

       server:
         url: "https://checkrkn.example.com"
       agent:
         enrollment_token_file: "/etc/checkrkn/enrollment.token"
         checker_binary: "/opt/checkrkn/ip_checker"

   Store the token in a root-only file (`chmod 600`).

4. Install and start `checkrkn-agent.service`. The agent enrolls itself,
   receives an ID and token, and starts polling for jobs.

## Scan target allowlist (required before any job runs)

Jobs are **default-deny**: no target is scanned unless explicitly allowed.
Importing a research dataset never grants scan permission.

    checkrkn-server allowlist add --kind cidr --value 203.0.113.0/24 \
      --action allow --list lab --by operator --provenance "lab authorization"
    checkrkn-server allowlist add --kind domain --value example.com \
      --action allow --list lab --by operator
    checkrkn-server allowlist list

Replace `YOUR_AUTHORIZED_CIDR` with a real range you are authorized to measure. The example is a placeholder, not a scan target. Kinds: `ip`, `cidr`, `domain`. `deny` rules win over `allow`. Deactivate
with `allowlist remove --id N`. The server enforces the list when a job is created and rechecks the persisted
job immediately before execution. Agents no longer download the global
allowlist; the server is authoritative for the final authorization decision.

For large exact-IP inventories, use the versioned bulk import and scheduler
workflow documented in [Distributed Jobs](DISTRIBUTED_JOBS.md#bulk-ip-target-lists).
Do not create millions of individual `allowlist add` rules.

## Docker Compose (database + dashboards only)

`deploy/docker-compose.yml` provides TimescaleDB, Grafana and Prometheus.
Copy `deploy/env.example` to `.env`, set passwords, then:

    docker compose -f deploy/docker-compose.yml up -d

The server and agents still run under systemd per above.


## Public research dashboard

The dashboard is served by the same `checkrkn-server` binary at `GET /`. It is embedded at build time; no separate frontend service or Node.js runtime is needed.

Build from the repository root:

    go build -mod=readonly -o checkrkn-server ./server

Configure the database and listener in `config.yaml`:

    database:
      url: "postgres://user:pass@127.0.0.1:5432/checkrkn?sslmode=require"
    server:
      listen_addr: "127.0.0.1:8080"

Start the server (use a backed-up test database or a disposable clone for the first preview, because startup applies pending database migrations):

    ./checkrkn-server -config config.yaml

Open the dashboard locally:

    http://127.0.0.1:8080/

To view it from another workstation without changing the listener's exposure:

    ssh -L 8080:127.0.0.1:8080 user@SERVER

Then open `http://127.0.0.1:8080/` on the workstation.

The public aggregate endpoints are:
- `GET /api/v1/public/dashboard/overview`
- `GET /api/v1/public/dashboard/timeseries?range=24h|7d|30d`
- `GET /api/v1/public/dashboard/verdicts?range=24h|7d|30d`
- `GET /api/v1/public/dashboard/providers?range=24h|7d|30d`
- `GET /api/v1/public/dashboard/comparison?range=24h|7d|30d`

The dashboard is read-only and uses the existing application database. The browser never connects to PostgreSQL. Before public exposure, deploy a TLS reverse proxy, configure API rate limiting, preserve the PostgreSQL private network boundary, and review the published aggregates. See [PUBLIC-DASHBOARD.md](PUBLIC-DASHBOARD.md) for the API contract, privacy limits and Nginx example.

**Status:** implementation and automated CI checks are present; operator database acceptance, real-data UI review and public deployment are still pending.
