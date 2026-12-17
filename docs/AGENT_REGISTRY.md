# Agent Registry, Enrollment, and Deployment

This document describes the current server/agent implementation. The registry is database-backed and supports one-time enrollment, permanent agent credentials, revocation, heartbeats, job polling, execution, result delivery, and recovery through the agent's local journal.

## Security model

- An administrator creates a short-lived, one-time enrollment token locally.
- The server stores hashes of enrollment and permanent agent tokens, not the plaintext credentials.
- The agent generates its permanent token and enrollment request ID, then persists its provisional state before sending the enrollment request.
- Enrollment retries reuse the same request ID and permanent token, making a lost response recoverable without creating a second identity.
- Revocation changes the agent status; subsequent authenticated API requests are rejected.
- Agents initiate outbound connections. They do not need publicly reachable inbound ports.
- HTTPS is required by default. `allow_insecure_http` is intended only for isolated development and testing.

The API defaults to `127.0.0.1:8080`. In a remote deployment, place a TLS reverse proxy in front of it and expose the HTTPS endpoint, not the API listener directly.

## Database

The database initialization code creates the base `scans` and `results` schema. Numbered migrations add the registry, job queue, network observations, and subsequent measurement fields. The current schema includes:

- `agents` and `agent_enrollment_tokens` for identity and enrollment;
- `agent_network_observations` for agent-reported network context;
- `scan_jobs` for queued work, leases, attempts, and completion state;
- `scans` and `results` for persisted reports;
- `results.observed_at`, `methodology_version`, and JSONB `observations` for selected raw measurement details.

Migrations are applied when the database store is initialized. TimescaleDB must be installed and enabled in the target database before the server starts.

## Server configuration

Start from `config.example.yaml`. At minimum, configure `database.url`. For remote agents, set `server.public_url` to the HTTPS URL exposed by the reverse proxy.

Example:

```yaml
database:
  url: "postgres://checkrkn:CHANGE_ME@127.0.0.1:5432/checkrkntools?sslmode=require"

server:
  listen_addr: "127.0.0.1:8080"
  public_url: "https://checkrkn.example.org"
```

Protect the resulting configuration file. A typical local mode is `0600`; for the systemd server unit below, use `root:checkrkn` and mode `0640`.

## Build

Use direct Go commands when you need a read-only module build. The Makefile's `deps` target runs `go mod tidy`, so targets depending on it may modify module files.

```bash
go mod download
go mod verify
go build -mod=readonly -o checkrkn-server ./server
go build -mod=readonly -o checkrkn-agent ./agent
go build -mod=readonly -o ip_checker .
```

## Install the control plane

On the central host:

```bash
sudo groupadd --system checkrkn 2>/dev/null || true
sudo useradd --system --gid checkrkn --home-dir /var/lib/checkrkn \
  --create-home --shell /usr/sbin/nologin checkrkn 2>/dev/null || true
sudo install -d -o root -g checkrkn -m 0750 /etc/checkrkntools
sudo install -d -o root -g checkrkn -m 0750 /opt/CheckRKNTools
sudo install -o root -g root -m 0755 checkrkn-server /opt/CheckRKNTools/checkrkn-server
sudo install -o root -g checkrkn -m 0640 config.yaml /etc/checkrkntools/config.yaml
sudo install -o root -g root -m 0644 checkrkn-server.service \
  /etc/systemd/system/checkrkn-server.service
sudo systemctl daemon-reload
sudo systemctl enable --now checkrkn-server.service
```

The service unit runs the API as the dedicated `checkrkn` user and binds to the configured listener. Keep the database URL and credentials readable only by the service account group.

## Create and manage agents

Create an enrollment token on the server host:

```bash
./checkrkn-server enroll create --config config.yaml --name home-isp-01 --ttl 30m
```

The token is displayed once and stored server-side as a hash. The TTL must be between 5 minutes and 72 hours.

List or revoke registered agents:

```bash
./checkrkn-server agents list --config config.yaml
./checkrkn-server agents revoke --config config.yaml --id AGENT_UUID
```

Revocation requires confirmation unless `--yes` is supplied. Agent names are retained as audit identifiers; use a new name for a replacement installation.

## Install an agent

The agent release package contains `checkrkn-agent`, `ip_checker`, `agent-config.example.yaml`, and `checkrkn-agent.service`.

On the client host:

```bash
sudo useradd --system --home-dir /var/lib/checkrkntools-agent \
  --create-home --shell /usr/sbin/nologin checkrkn-agent
sudo install -d -o checkrkn-agent -g checkrkn-agent -m 0700 /var/lib/checkrkntools-agent
sudo install -d -o root -g checkrkn-agent -m 0750 /etc/checkrkntools-agent
sudo install -o root -g checkrkn-agent -m 0640 agent-config.example.yaml \
  /etc/checkrkntools-agent/agent.yaml
sudo install -o root -g root -m 0755 checkrkn-agent /usr/local/bin/checkrkn-agent
sudo install -o root -g root -m 0755 ip_checker /usr/local/bin/ip_checker
sudo install -o root -g root -m 0644 checkrkn-agent.service \
  /etc/systemd/system/checkrkn-agent.service
```

Edit `/etc/checkrkntools-agent/agent.yaml`: set `server.url` and `agent.name`. The example config uses these paths:

- enrollment token: `/var/lib/checkrkntools-agent/enrollment.token`;
- persistent identity and credential: `/var/lib/checkrkntools-agent/state.json`;
- journal/spool: `/var/lib/checkrkntools-agent/spool`;
- scanner: `/usr/local/bin/ip_checker`.

Create the token file without putting its contents in shell history:

```bash
sudo install -o checkrkn-agent -g checkrkn-agent -m 0600 /dev/null \
  /var/lib/checkrkntools-agent/enrollment.token
read -rsp 'Enrollment token: ' ENROLLMENT_TOKEN
printf '\n'
printf '%s' "$ENROLLMENT_TOKEN" | \
  sudo tee /var/lib/checkrkntools-agent/enrollment.token >/dev/null
unset ENROLLMENT_TOKEN
```

Enable the service:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now checkrkn-agent.service
systemctl status checkrkn-agent.service
journalctl -u checkrkn-agent.service -f
```

The agent removes the enrollment token file after successful enrollment where possible. Its long-lived credential remains in the state file with restrictive permissions. The agent reports a heartbeat and network observation periodically; the default intervals are configured in the example YAML.

## Job execution

The server exposes an authenticated polling endpoint. Agents claim queued jobs using leases and attempt numbers, report job start, and submit completion or failure. Stale attempts are fenced from completing a newer attempt.

Manual job creation without `--agent-id` creates a separate job for each eligible active agent. Use `--agent-id` to target one agent or `--any` to assign the job to one eligible agent. The scheduler creates deterministic batches and a separate job for each eligible agent; scheduling is disabled by default in `config.example.yaml`.

The agent writes scanner progress and completed results to its local JSONL journal/spool. After restart, it can resume unfinished work and redeliver persisted results. Result persistence and job completion are committed atomically by the server.

On Linux, the scanner runs in a dedicated process group. Agent cancellation kills that group, and `Pdeathsig=SIGKILL` provides parent-death cleanup if the agent is killed abruptly. This behavior is covered by Linux unit and recovery E2E tests. The non-Linux fallback uses standard child-process cancellation and does not provide the same process-group guarantee.

## API surface

- `GET /health` — process health;
- `POST /api/v1/agents/enroll` — redeem one-time enrollment token;
- `POST /api/v1/agents/heartbeat` — authenticated heartbeat and optional network observation;
- `GET /api/v1/agents/jobs` — authenticated job polling;
- `POST /api/v1/agents/jobs/{jobID}/start` — start a leased attempt;
- `POST /api/v1/agents/jobs/{jobID}/complete` — submit report and complete the attempt;
- `POST /api/v1/agents/jobs/{jobID}/fail` — report attempt failure;
- `POST /api/v1/report` — authenticated report ingestion endpoint;
- `GET /api/v1/agents/allowlist` — authenticated retrieval of active target rules for agent-side job verification.

Agent authentication uses `Authorization: Bearer <agent-token>`. The legacy `X-Agent-Token` header remains accepted for compatibility.
