# Distributed scan jobs

## Scope

The first distributed execution increment implements manual job creation, agent polling, execution
through the existing `ip_checker` binary, local result spooling, and atomic persistence to
PostgreSQL/TimescaleDB. The optional scheduler can enqueue one job per recently seen active agent
at configured UTC slots.

## Server configuration

`config.yaml` uses the `job_scheduler` block (separate from the Telegram bot's existing `scheduler`
block):

```yaml
job_scheduler:
  enabled: false
  target_file: "ips.txt"
  times_utc: ["04:00", "12:00", "20:00"]
  profile: "standard"
  ports: [443]
  domain: "youtube.com"
  timeout: "3s"
  workers: 20
  throttle_samples: 5
  throttle_interval: "50ms"
  run_timeout: "30m"
```

The scheduler is disabled unless `enabled: true`. It creates jobs only for agents whose status is
active and whose heartbeat was received within the previous 24 hours. A queued scheduled job that no agent picks up within 12 hours is cancelled instead of piling up. A scheduled slot is
eligible for a 10-minute catch-up window after its UTC time. A unique database key prevents a
repeated scheduler tick or server restart from creating duplicate jobs for the same agent/slot.

## Manual jobs

From the control-plane host:

```bash
# One job per active agent (each agent checks every target, so networks can be compared).
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --profile quick --ports 443 --timeout 3s --workers 20

# Give the job to any single agent instead of each: add --any.

# Pin the job to one registered agent.
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --agent-id AGENT_UUID --profile standard \
  --ports 443 --domain youtube.com

./checkrkn-server jobs list --config config.yaml --limit 50
```

Targets are IP literals and may include a per-target port (`IP PORT`, `IPv4:PORT`, or
`[IPv6]:PORT`). When a target has an explicit port, it overrides the job-wide port list for that IP.
The API/model validation rejects private, loopback, link-local and multicast targets, duplicate
target/port pairs, invalid ports, and oversized jobs. Only an authenticated
agent can claim work; agent credentials do not grant database access.

Profiles:

- `quick`: TCP checks only.
- `standard`: TCP plus TLS/DPI comparison.
- `full`: standard plus throttle, reverse DNS, and Whois.

The agent must have the `ip_checker` binary installed and configured using an absolute
`agent.checker_binary` path in production (for example `/usr/local/bin/ip_checker`).

## Delivery and retries

1. `GET /api/v1/agents/jobs` atomically leases one job to one authenticated agent.
2. The agent acknowledges start and executes the job with `exec.CommandContext`; on Linux the checker is
   placed in its own process group and cancellation kills that group. The agent never invokes a shell or
   accepts arbitrary command strings from the server.
3. While the checker runs it appends each finished probe to `<spool>/<job>.partial.jsonl`. When the run ends, the report is written atomically to the spool directory with mode `0600` before upload and the journal is removed. Journals of abandoned jobs are deleted after 48 hours.
4. The server verifies that every reported IP/port pair belongs to the immutable job and rejects
   missing, extra, duplicate or malformed measurements.
5. The server stores `scans` and `results` and marks the job complete in one database transaction.
   Hypertable time uses server receive time; the client-reported scan start is stored separately
   in `scans.client_timestamp`. The source-network snapshot time is stored in
   `scans.source_network_observed_at`, allowing analysts to distinguish fresh and cached
   provider/IP observations.
6. If the agent restarts mid-job, its next poll returns the same leased/running job and attempt; the checker skips probes already in the journal (a line truncated by a crash is dropped). If the final report is already spooled, the agent only delivers it. On Linux, the checker runs in a dedicated process group and has `Pdeathsig=SIGKILL`; agent cancellation kills the process group, and an abrupt parent death also signals the checker. The non-Linux fallback uses standard `exec.CommandContext` cancellation and does not guarantee cleanup of descendants.
7. The agent removes the attempt-specific spool file only after an acknowledgement. On a network
   error, it retries delivery after restart/next poll.

Each lease has an attempt number used as a fencing token. Start, failure, and completion operations
must present the current attempt, so a stale process cannot overwrite the result of a reissued job.
Completion is idempotent: if the server committed but the HTTP response was lost, retry returns an
accepted duplicate response without inserting a second scan.

A job claim has a 2-minute lease so a client that disappears before acknowledging start does not
block the queue for long. Once start is acknowledged, the run lease is extended to 60 minutes; the
configured maximum run time is capped at 45 minutes. A failed attempt is requeued with backoff until
`max_attempts` is reached. The API currently issues one job at a time per agent.

## API endpoints

- `GET /api/v1/agents/jobs` — claim one job (bearer agent credential).
- `POST /api/v1/agents/jobs/{jobID}/start` — acknowledge current attempt.
- `POST /api/v1/agents/jobs/{jobID}/complete` — submit report and commit it atomically.
- `POST /api/v1/agents/jobs/{jobID}/fail` — report failure and schedule retry.

The API should be exposed to remote agents only over HTTPS. Plain HTTP is permitted solely for
isolated LAN development when `agent.allow_insecure_http: true` is explicitly set on the agent.

## Current limitations

- The agent does not advertise supported measurement kinds. Keep jobs at the legacy `tcp_tls` kind until capability negotiation and server-side filtering are implemented; older agents ignore unknown JSON fields and would otherwise execute an unsupported kind as TCP/TLS.

- The first version executes one job at a time per agent.
- The scheduler reads one target file from the server; versioned target-set distribution is a
  separate follow-up.
- The agent still uses the existing network-discovery implementation; local GeoLite2 integration
  is a separate follow-up.
- Central JSONL dataset export is not part of this increment; completed scan data is persisted in
  TimescaleDB and the agent keeps an attempt-specific local spool only until server acknowledgement.
- Network discovery still uses the existing external provider; local GeoLite2 is a separate follow-up.

## First manual end-to-end test

1. Keep `job_scheduler.enabled: false` for the first test.
2. Install both `checkrkn-agent` and `ip_checker` on the test-agent host. Configure
   `agent.checker_binary` with the absolute path to `ip_checker`.
3. Create a small target file containing only public IPs and ports you are authorized to test.
4. Create an agent-pinned job from the server:

   ```bash
   ./checkrkn-server jobs create --config config.yaml \
     --file /opt/CheckRKNTools/test-targets.txt \
     --agent-id AGENT_UUID --profile quick --ports 443 \
     --timeout 3s --workers 10 --run-timeout 5m
   ```

5. Check `./checkrkn-server jobs list --config config.yaml` until the job is completed.
6. Inspect `scan_jobs`, `scans`, and `results` in TimescaleDB. The report is committed atomically.
7. After manual jobs are stable, set `job_scheduler.enabled: true`. If the server config lives
   under `/etc`, use an absolute `job_scheduler.target_file` path or place the target file beside
   the config file.

Example SQL checks:

```sql
SELECT id, status, attempt_count, assigned_agent_id, scan_id, created_at, completed_at
FROM scan_jobs ORDER BY created_at DESC LIMIT 10;

SELECT id, time, client_timestamp, source_network_observed_at, agent_id,
       source_ip, source_asn, source_provider_label
FROM scans ORDER BY time DESC LIMIT 10;

SELECT time, scan_id, ip, port, is_alive, tcp_handshake_ms,
       dpi_tls_client_behavior_diff, dpi_sni_behavior_diff
FROM results ORDER BY time DESC LIMIT 20;
```
