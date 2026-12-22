# Implementation queue

**Baseline:** master at f29e2c2200e63e206f1911c72043dab7c83f6a58 (2026-12-22); latest published release v0.2.0; CI #217 passed.  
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
- Public research dashboard embedded in checkrkn-server: overview, time series, verdict distribution, provider aggregates and provider comparison; aggregate-only API, 30-second polling, security headers and small-cohort suppression. CI #217 passed; operator DB preview is pending.
- v0.2.0 release published. DNS and Grafana fixes are post-v0.2.0 changes and are intended for v0.2.1.

## Immediate operator acceptance

### Public dashboard

Before public exposure, validate the dashboard against a disposable/backup copy of the operator's database:
1. Build the server from the CI-green master and bind it to loopback.
2. Open the embedded UI locally or through an SSH tunnel.
3. Exercise all aggregate endpoints for 24h, 7d and 30d; verify invalid ranges return 400.
4. Inspect responses for agent identifiers, hostnames, source/target IPs, raw observations, job specs and credentials.
5. Confirm small cohorts are suppressed and empty/sparse data renders safely.
6. Record DB version, commit, test output, representative aggregate counts and query latency.
7. Keep the listener private; TLS and rate limiting are required before internet exposure.

### Distributed DNS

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
