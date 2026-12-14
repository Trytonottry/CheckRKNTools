# Agent Registry and Enrollment

This increment replaces the demonstration agent token map with a database-backed registry.
It implements agent creation, one-time enrollment, credential authentication, revocation,
heartbeats, and network observations. Job scheduling and remote scan execution are a later increment;
`GET /api/v1/agents/jobs` currently returns an empty list intentionally.

## Security model

- An administrator creates an agent record by issuing a short-lived enrollment token locally.
- The server stores only SHA-256 hashes of enrollment and permanent agent tokens.
- The agent generates its own permanent token and a UUID idempotency key, then writes both to
  its state file (mode `0600`) before sending the enrollment request.
- The server returns the agent UUID and name, but never returns the permanent token.
- If the enrollment HTTP response is lost, the agent retries with the same request ID and
  permanent token. The server recognizes that exact installation and returns the same identity.
  A different installation cannot redeem an already-used token.
- Revocation changes the agent status to `revoked`; every subsequent authenticated API call fails.
- Agents connect outbound. The server does not initiate connections to clients.

The API server defaults to `127.0.0.1:8080` and is intended to sit behind a TLS reverse proxy.
Agents require HTTPS by default. `allow_insecure_http` exists only for isolated development tests.

## Database migration

The server and any component that opens `TSDBStore` apply migration `001_agent_registry`.
It creates:

- `agents` — agent identity, token hash, state, current network summary;
- `agent_enrollment_tokens` — hashed, expiring, one-time bootstrap tokens;
- `agent_network_observations` — TimescaleDB hypertable recording the network reported by an agent;
- `scans.agent_id` — optional link from a scan to the authenticated agent.

No existing rows are deleted. The migration does not add a retention policy for network observations.

## Server configuration

Add to the central `config.yaml`:

```yaml
database:
  url: "postgres://checkrkn:CHANGE_ME@192.168.88.119:5432/checkrkntools?sslmode=require"

server:
  listen_addr: "127.0.0.1:8080"
  public_url: "https://checkrkn.example.org"
```

Keep local development `config.yaml` mode `0600` and outside Git. For the systemd deployment below,
the installed file is `root:checkrkn` mode `0640` so only the dedicated service account group can read it.

Build and start:

```bash
make build-server build-agent
./checkrkn-server -config config.yaml
```

Example Caddy reverse proxy on the same host:

```caddyfile
checkrkn.example.org {
    reverse_proxy 127.0.0.1:8080
}
```

Do not publish port 8080 directly to the Internet. Publish only the reverse proxy's HTTPS endpoint.

## Install the control-plane service

On the central host (the machine with the API and access to TimescaleDB):

```bash
sudo groupadd --system checkrkn 2>/dev/null || true
sudo useradd --system --gid checkrkn --home-dir /var/lib/checkrkn \
  --create-home --shell /usr/sbin/nologin checkrkn 2>/dev/null || true
sudo install -d -o root -g checkrkn -m 0750 /etc/checkrkntools
sudo install -d -o root -g checkrkn -m 0750 /opt/CheckRKNTools
sudo install -o root -g root -m 0755 checkrkn-server /opt/CheckRKNTools/checkrkn-server
sudo install -o root -g checkrkn -m 0640 config.yaml /etc/checkrkntools/config.yaml
sudo install -o root -g root -m 0644 deploy/checkrkn-server.service \
  /etc/systemd/system/checkrkn-server.service
sudo systemctl daemon-reload
sudo systemctl enable --now checkrkn-server.service
```

The config must contain the remote database URL with `sslmode=require`. Keep the file readable
by the `checkrkn` group only (`0640`) and do not commit it. The unit binds the API to localhost;
put Caddy or another TLS reverse proxy in front of it.

## Create an enrollment token

On the server host, where `config.yaml` and the database URL are available:

```bash
./checkrkn-server enroll create --config config.yaml --name home-isp-01 --ttl 30m
```

The token is printed once. It is stored in the database only as a hash. The TTL must be between
5 minutes and 72 hours.

Agent names are retained as stable audit identifiers. After revoking an agent, use a new name
for a replacement (for example, `home-isp-01b`) rather than reusing the old name. Only one
unexpired enrollment token may exist for a given name.

Manage agents:

```bash
./checkrkn-server agents list --config config.yaml
./checkrkn-server agents revoke --config config.yaml --id AGENT_UUID
```

The revoke command requires typing `yes`, unless `--yes` is supplied.

## Install an agent

On the client host:

```bash
sudo useradd --system --home-dir /var/lib/checkrkntools-agent \
  --create-home --shell /usr/sbin/nologin checkrkn-agent
sudo install -d -o checkrkn-agent -g checkrkn-agent -m 0700 /var/lib/checkrkntools-agent
sudo install -d -o root -g checkrkn-agent -m 0750 /etc/checkrkntools-agent
sudo install -o root -g checkrkn-agent -m 0640 \
  deploy/agent-config.example.yaml /etc/checkrkntools-agent/agent.yaml
```

Edit `/etc/checkrkntools-agent/agent.yaml` and set `server.url` and the agent name. Place the
one-time enrollment token in the configured token file (inside the agent's writable state directory).
Read it interactively so the token does not enter shell history:

```bash
sudo install -d -o checkrkn-agent -g checkrkn-agent -m 0700 /var/lib/checkrkntools-agent
sudo install -o checkrkn-agent -g checkrkn-agent -m 0600 /dev/null \
  /var/lib/checkrkntools-agent/enrollment.token
read -rsp 'Enrollment token: ' ENROLLMENT_TOKEN
printf '\n'
printf '%s' "$ENROLLMENT_TOKEN" | \
  sudo tee /var/lib/checkrkntools-agent/enrollment.token >/dev/null
unset ENROLLMENT_TOKEN
```

Install the binary and unit:

```bash
sudo install -o root -g root -m 0755 checkrkn-agent /usr/local/bin/checkrkn-agent
sudo install -o root -g root -m 0644 deploy/checkrkn-agent.service \
  /etc/systemd/system/checkrkn-agent.service
sudo systemctl daemon-reload
sudo systemctl enable --now checkrkn-agent.service
```

The agent stores its long-lived credential at
`/var/lib/checkrkntools-agent/state.json` with mode `0600`, and removes the enrollment token file
from the writable state directory after successful enrollment. Keep the agent YAML under `/etc` read-only. It sends a heartbeat every 5 minutes and a network observation every
15 minutes. Network identity is currently discovered through `ipinfo.io`; provider attribution is
an observed label from the service response, not a verified retail ISP identity. The next GeoIP
increment will move ASN enrichment to the server's local GeoLite2 database.

Check status:

```bash
systemctl status checkrkn-agent.service
journalctl -u checkrkn-agent.service -f
```

## API endpoints in this increment

- `GET /health` — process health;
- `POST /api/v1/agents/enroll` — redeem one-time token;
- `POST /api/v1/agents/heartbeat` — authenticated heartbeat and optional network observation;
- `GET /api/v1/agents/jobs` — authenticated placeholder returning `{"jobs":[]}`;
- `POST /api/v1/report` — authenticated report ingestion, associated with the authenticated agent.

Agent authentication uses `Authorization: Bearer <agent-token>`. `X-Agent-Token` remains accepted for
compatibility with the earlier prototype.
