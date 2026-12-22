# System requirements

This document distinguishes **verified project requirements** from **operational sizing estimates**. CheckRKNTools v0.2.1 does not define or enforce minimum CPU, RAM or disk quotas. The resource figures below are conservative starting points for a small deployment, not vendor-certified minimums or benchmark results.

## Supported platform

- Linux on `amd64` or `arm64` for the published Server and Agent archives.
- `systemd` is used by the supplied service units. A different init system requires adapting service management.
- Go is required only when building from source; use the version declared in the repository's `go.mod` (currently Go 1.27.3 on the current development branch). Prebuilt release binaries do not require a Go toolchain.
- Agents initiate outbound connections to the Control Plane. They do not require public inbound ports.
- The Server requires network access to PostgreSQL/TimescaleDB.
- Remote agents should connect to the Server through HTTPS. TLS termination can be provided by Caddy, Nginx or another reverse proxy.

## Role sizing

### Control Plane (Server)

| Resource | Small deployment starting point | Notes |
|---|---:|---|
| CPU | 1–2 vCPU | API, scheduler, job lifecycle and report ingestion; not the scanner workload |
| RAM | 512 MiB–1 GiB | Increase with concurrent requests, report size and in-memory workload |
| Disk | 5–10 GiB | Binary, configuration, logs and OS overhead; database and backups excluded |
| Network | Stable connection to DB and agents | Inbound HTTPS through the reverse proxy; DB access on PostgreSQL port |

### Agent

| Resource | Small deployment starting point | Notes |
|---|---:|---|
| CPU | 1 vCPU | Agent orchestration is lightweight; scanner subprocess consumes additional CPU |
| RAM | 512 MiB–1 GiB | Actual peak depends on scanner workers, target count, probe mix and timeouts |
| Disk | 2–5 GiB | OS, binaries, state and logs; reserve additional space for the JSONL spool |
| Network | Outbound HTTPS to Server | Also needs outbound connectivity to the explicitly authorized measurement targets and configured DNS resolver |

The Agent starts the `ip_checker` scanner as a child process. Therefore the Agent's own idle footprint is not the whole measurement footprint. CPU and memory usage during a job are primarily determined by scanner concurrency and the job's run configuration. The repository's example scanner configuration uses `workers: 20`; this is an example setting, not a guaranteed safe concurrency level for every host or network. Reduce it on small nodes and increase only after observing resource use and network impact.

The local JSONL journal/spool must be on persistent storage. Its required capacity depends on the amount of generated output and how long the Agent may be unable to deliver results. Do not treat the suggested 2–5 GiB as a hard upper bound for spool growth.

### PostgreSQL + TimescaleDB

| Resource | Small deployment starting point | Notes |
|---|---:|---|
| CPU | 2–4 vCPU | Depends on ingestion rate, indexes, queries and retention |
| RAM | 4–8 GiB | PostgreSQL shared buffers and OS page cache benefit from memory |
| Disk | SSD/NVMe; size based on retention | Database growth is workload-dependent; include WAL and maintenance headroom |
| Backup | Separate backup destination | Back up database and configuration; test restore |

PostgreSQL with the TimescaleDB extension is required for the distributed Server. The CI compatibility baseline is PostgreSQL 15 with TimescaleDB. Other PostgreSQL major versions must be validated against the exact TimescaleDB release and the application's migrations before production use. A successful connection alone does not establish schema/query compatibility.

## Network and firewall

| Source | Destination | Direction | Purpose |
|---|---|---|---|
| Agent | Server HTTPS endpoint | Outbound from Agent | Enrollment, heartbeat, job polling and report delivery |
| Server | PostgreSQL | Outbound from Server | Application persistence |
| Operator | Server CLI/host | Administrative | Enrollment, allowlist and job management |
| Agent | Authorized targets and configured resolver | Outbound from Agent | Measurements |

Keep PostgreSQL private; agents must not connect directly to it. Keep the Go API bound to loopback when a reverse proxy terminates TLS. Expose only the reverse proxy's HTTPS listener to remote agents.

## Deployment profiles

For a small lab where the database already exists on a separate host, a reasonable initial allocation is:

- Server: **2 vCPU / 1 GiB RAM / 10 GiB disk**.
- Each Agent: **1 vCPU / 1 GiB RAM / 5 GiB disk**, plus spool capacity appropriate to expected outage duration.
- Existing PostgreSQL/TimescaleDB host: size independently; start around **2–4 vCPU / 4–8 GiB RAM**, then tune from actual ingestion and query metrics.

These are initial allocations, not measured minimums. Start with one Agent and a modest job configuration; record peak RSS, CPU, spool growth, database write rate and job duration before increasing concurrency or the number of agents.

## Not specified as fixed requirements

The project does not currently publish fixed minimums for CPU, RAM, disk IOPS, throughput, maximum agents, maximum concurrent jobs or maximum targets per second. Those values must be established through controlled load testing on the intended hardware and network.
