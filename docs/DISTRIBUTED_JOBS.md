# Distributed scan jobs

## Scope

The distributed execution path provides manual and scheduled job creation, agent polling, execution through the existing `ip_checker` binary, local result journaling/spooling, retry/redelivery, and atomic persistence to PostgreSQL/TimescaleDB.

Agents initiate outbound requests to the Control Plane. No inbound agent listener is required.

## Authorization: target allowlist

Jobs are default-deny. Before a job is inserted, the server checks every target against active `scan_target_rules` (migration 009). The agent independently fetches the active rules for each job and repeats the authorization check before executing it.

Supported rule kinds are `ip`, `cidr`, and `domain`. Deny rules override allow rules. Domain rules authorize the hostname; the agent resolves the hostname during validation, but does not require each CDN-resolved address to have a separate IP rule. IP-literal targets are checked directly. Dataset imports never create allowlist rules.

Manage rules with the server CLI:

```bash
./checkrkn-server allowlist add --config config.yaml \
  --kind cidr --value 203.0.113.0/24 --action allow \
  --list lab --by operator --provenance "authorized lab range"
./checkrkn-server allowlist add --config config.yaml \
  --kind domain --value example.com --action allow --list lab --by operator
./checkrkn-server allowlist list --config config.yaml
./checkrkn-server allowlist remove --config config.yaml --id RULE_ID
```

Only add targets for which the operator has explicit authorization. A domain rule is an authorization decision for the name, not a DNS pinning guarantee.

## Server configuration

The scheduler uses the `job_scheduler` block (separate from the Telegram bot's `scheduler` block):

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

The scheduler is disabled unless `enabled: true`. It creates deterministic bounded batches for eligible active agents. A unique database key prevents duplicate jobs for the same agent/slot. A queued scheduled job that is not claimed within the configured expiry window is cancelled rather than accumulating indefinitely. Check the current scheduler implementation/configuration before changing production scheduling policy.

## Manual jobs

```bash
# One job per eligible active agent (each independently checks the target set).
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --profile quick --ports 443 --timeout 3s --workers 20

# Assign to one specific agent.
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --agent-id AGENT_UUID --profile standard \
  --ports 443 --domain example.com

# Assign one job to any single eligible agent with --any.
./checkrkn-server jobs create --config config.yaml \
  --file ips.txt --any --profile quick --ports 443

./checkrkn-server jobs list --config config.yaml --limit 50
```

Without `--agent-id` or `--any`, a separate job is created for each eligible active agent. `--agent-id` pins a job to one registered agent; `--any` assigns it to one eligible agent.

Targets are validated by the job model and allowlist. Target and per-job size limits are enforced. The scanner is not an unrestricted port scanner.

Profiles:
- `quick`: TCP checks only.
- `standard`: TCP plus TLS/DPI comparison.
- `full`: standard plus throughput, reverse DNS and WHOIS enrichment.

## Delivery, leases and retries

1. The agent claims one job through the authenticated polling API.
2. The server issues a lease and attempt number; attempt numbers fence stale workers.
3. The agent revalidates the job against the current allowlist before scanner execution.
4. On Linux, scanner cancellation kills the dedicated process group; parent-death signaling covers abrupt agent termination. Non-Linux fallback does not provide the same descendant-process guarantee.
5. The scanner writes completed probes to a JSONL journal. The agent writes a completed report to its spool before upload.
6. The server validates that results match the immutable job and atomically persists scan/results and job completion.
7. The agent deletes the spool item only after server acknowledgement. Failed delivery is retried.

Completion is idempotent. Lease expiry permits reassignment; fencing prevents a stale attempt from completing a newer attempt. The implementation currently processes one job at a time per agent.

## Capability negotiation

Agents advertise supported probe kinds during enrollment and heartbeat. The server persists normalized capabilities and only leases jobs whose effective kind is supported. A missing/empty capability list for a legacy agent falls back to `tcp_tls`.

Distributed probe kinds include `tcp_tls` and `dns`. DNS jobs execute directly in the agent without launching the ip_checker subprocess. The executor sends one query to the configured resolver over UDP by default or TCP when requested; a truncated UDP response is retried over TCP. It emits a typed DNS observation and validates that the report matches the assigned query and resolver. UDP and QUIC/HTTP3 remain unimplemented as distributed job kinds.

## API endpoints

- `GET /api/v1/agents/jobs` — claim one job.
- `POST /api/v1/agents/jobs/{jobID}/start` — acknowledge attempt start.
- `POST /api/v1/agents/jobs/{jobID}/complete` — submit and persist report.
- `POST /api/v1/agents/jobs/{jobID}/fail` — report failure and schedule retry.
- `GET /api/v1/agents/allowlist` — fetch active target rules for agent-side validation.

Expose remote-agent API access only over HTTPS. Plain HTTP is permitted only for isolated LAN development when explicitly enabled in agent configuration.

## First manual end-to-end test

1. Keep `job_scheduler.enabled: false`.
2. Install `checkrkn-agent` and `ip_checker`; configure the absolute scanner path.
3. Add explicit allowlist rules for the test targets.
4. Create a small job assigned to one test agent.
5. Confirm the job reaches completed state and inspect `scan_jobs`, `scans` and `results`.
6. Only after manual execution is stable, enable scheduled jobs.

Example SQL:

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
