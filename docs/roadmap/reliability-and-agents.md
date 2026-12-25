# Reliability and agent roadmap

**Priority:** P0/P1  
**Parent:** [CheckRKNTools roadmap](../ROADMAP.md)

## Goals

Detect failures early, preserve operational history and ensure that loss of an agent does not lose work. Reuse the current server/agent pull model, leases, fencing, retries, JSONL spool and PostgreSQL persistence.

## Dispatch architecture

The current scheduler can fan out work into per-agent queues. The target architecture is a shared pool of logical work items with agent-initiated atomic claims when capacity is available. See [dispatch-and-enrollment.md](dispatch-and-enrollment.md).

- Default one in-flight job per agent; configurable bounded concurrency.
- Keep agent capability matching, manual pinning, leases, fencing, retries and idempotent result delivery.
- Separate logical work from execution attempts in the design, subject to source/schema review.
- Preserve a staged migration path for already queued/pinned jobs and older agents.
- Do not enable a new dispatcher until concurrent claim, lease expiry, stale attempt and mixed-version tests pass.

## Watchdog MVP

- Run as a managed background component inside checkrkn-server; no separate service in the first increment.
- Read agent/job state from PostgreSQL using read-only, bounded snapshot queries.
- Do not rely on capped job-list methods for whole-queue health. Use aggregate counts by status, expired lease counts, oldest queued/running age and bounded samples of suspicious jobs.
- Store events, incident state transitions and reports in a separate SQLite database.
- Use SQLite WAL, explicit schema migrations, retention policy and documented backup/restore.
- Keep the Watchdog database separate from portal-facing PostgreSQL data.
- Start disabled by default or require explicit configuration; deployment must be opt-in.
- First release is detection/reporting only. No agent restart, job mutation or automated remediation.

## Initial signals

- Agent heartbeat age and status.
- Agent version/capabilities and last successful contact.
- Running jobs with expired leases or excessive age.
- Queue depth, oldest queued job and queue growth.
- Retry/attempt exhaustion and repeated failures.
- Result delivery delay and agent progress staleness (once progress telemetry exists).

## Progress telemetry contract

A progress update should minimally identify the agent and job and include processed count, total count, current rate and observation timestamp. Define bounds, update cadence, authentication, compatibility behavior and stale-update handling. Avoid per-target telemetry and excessive write amplification.

The server should distinguish active progress, slow but progressing work, no progress within the configured grace period, agent heartbeat loss and job lease expiry.

## Recovery acceptance

- Agent disappears while holding a job; lease expires and another eligible agent can claim the work.
- Old attempt cannot overwrite the result of a newer fenced attempt.
- Duplicate result delivery remains idempotent.
- Server restart does not lose durable job state.
- Watchdog restart does not lose incident history.
- SQLite backup can be restored and queried.
- Large queues are monitored using aggregates without loading all jobs into memory.

## Out of scope for MVP

No Kubernetes, Redis, message broker, Telegram notifications, new metrics stack or automatic process control. Existing Prometheus/Grafana can be integrated later if an actionable gap remains.
