# Implementation queue

**Baseline:** master at 8302745010c5b3475190edcb3b83ca8dce3e715d; latest published release v0.2.0.  
**Status source:** IMPLEMENTATION-STATUS.md and ../IMPLEMENTATION_PLAN.md.  
**Rule:** one dependency chain at a time; no reopening completed work without new evidence.

## Completed: platform foundation

- Server/Agent registry, enrollment, heartbeat and revocation.
- Polling jobs, scheduler, bounded batches, leases, fencing, retries and idempotent completion.
- Agent JSONL journal/spool, resume and redelivery.
- Linux process-group cancellation and parent-death cleanup.
- Run configuration persistence.
- Typed TCP/HTTP observations and persistence.
- Agent capability negotiation and server-side capability-aware job claiming.
- Dataset ingestion, pinned adapters, provenance, PostgreSQL snapshots, automatic refresh and diff (Stages 2; migrations 007–008).
- Target allowlist (Stage 3): pkg/allowlist, migration 009, server and agent enforcement, CLI and tests.
- Distributed DNS job kind: DNS query validation, resolver configuration, UDP/TCP executor, TC fallback, typed DNS observation, report validation, CLI and scheduler integration.
- Grafana startup race fixed by disabling automatic updates of preinstalled plugins in Compose; master CI deployment-stack validation passed.
- v0.2.0 release published. DNS and Grafana fixes are post-v0.2.0 changes and are intended for v0.2.1.

## Immediate operator acceptance

Before expanding the feature scope, validate DNS on the operator's current lab:
1. Create a DNS job against an explicitly authorized query name and a known resolver.
2. Execute it on one agent using UDP; inspect job completion and persisted DNS observation.
3. Repeat with TCP forced.
4. Verify a truncated UDP response triggers TCP fallback where a controlled test resolver can provide it.
5. Verify the allowlist authorizes the query name and rejects a name outside the active rules.
6. Compare stored query, resolver, transport, RCODE, answers, TTL and timing with the expected result.
7. Confirm a timeout is recorded as a transport failure and is not converted into a blocking verdict.

This is an operator acceptance task, not a reason to rewrite the DNS implementation pre-emptively.

## Stage 7 — dataset ↔ measurement correlation

**Status:** Not implemented. Dataset ingestion, snapshot persistence and diff are prerequisites already complete.

Scope:
1. Define canonical matching for IP, domain and CIDR records; specify CIDR containment and IPv4/IPv6 behavior.
2. Define time semantics: which snapshot applies to a measurement and how stale/undated records are represented.
3. Return matches with source ID, snapshot ID, record ID/value, upstream revision and measurement references.
4. Keep dataset match, network availability and measurement confidence as separate concepts.
5. Do not treat dataset membership as scan authorization or ground truth.
6. Add DB integration tests for exact IP/domain matches, CIDR boundaries, multiple sources, stale snapshots, no match and duplicate records.
7. Add bounded query/index strategy based on expected data volume; do not add another database or analytics subsystem.

**Exit criteria:** every correlation result is reproducible and links to the exact dataset snapshot/record and scan observation; no-match and stale-data cases are explicit.

## Operational acceptance (requires operator infrastructure)

| Item | Status | Required evidence |
|---|---|---|
| Clean-VM install from release archives | Not verified | Clean Linux Server/Agent hosts, systemd startup and completed scan |
| Independent-network validation | Not verified | Two agents behind intended TLS proxy on distinct networks |
| Sustained-load alerting | Partial | Trigger and verify actionable alerts |
| WAL/PITR | Not configured | RPO/RTO, WAL archive and restore drill |

## Later, gated work

- Typed TLS handshake metadata.
- UDP/QUIC probes with separate bounded scope and typed observations.
- Richer vantage analytics.
- Traceroute/path diagnostics.
- Nmap service inspection only for explicitly authorized targets, with narrow scope and auditable operator confirmation.

## Explicit non-goals for the next increment

- No new database, queue, cache or orchestration platform.
- No Kubernetes migration.
- No generic unrestricted port scanning.
- No ML-based verdict replacement.
- No parallel feature workstreams while DNS operator acceptance and Stage 7 are in progress.
- No broad refactor of scanner or job lifecycle unless a concrete defect blocks acceptance.
