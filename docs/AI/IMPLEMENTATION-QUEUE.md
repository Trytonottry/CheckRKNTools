# Implementation queue

**Baseline:** `master` at `4eaaf63c34351acacb6a0f11930fb9b6989110fc`; release `v0.2.0` at `9bf4b5840e91ca48b74f1a3ff64706c079aa527f`.  
**Status source:** [`IMPLEMENTATION-STATUS.md`](IMPLEMENTATION-STATUS.md) and [`../IMPLEMENTATION_PLAN.md`](../IMPLEMENTATION_PLAN.md).  
**Rule:** one dependency chain at a time; no reopening completed work without new evidence.

## Completed: platform foundation

- Server/Agent registry, enrollment, heartbeat and revocation.
- Polling jobs, scheduler, bounded batches, leases, fencing, retries and idempotent completion.
- Agent JSONL journal/spool, resume and redelivery.
- Linux process-group cancellation and parent-death cleanup.
- Run configuration persistence.
- Typed TCP/HTTP observation emission and persistence.
- Agent capability negotiation; only `tcp_tls` is registered.
- Dataset ingestion, pinned adapters, provenance, PostgreSQL snapshots, automatic refresh and diff (Stages 2; migrations 007–008).
- Target allowlist (Stage 3): `pkg/allowlist`, migration 009, server and agent enforcement, CLI and tests.
- v0.2.0 release published; tag CI passed; five assets verified.

## Stage 7 — dataset ↔ measurement correlation

**Status:** Not implemented. Dataset ingestion and snapshot diff are prerequisites already complete.

Scope for the next implementation:
1. Define the correlation identity for IP, domain and CIDR records; explicitly decide CIDR containment semantics.
2. Define time semantics: which snapshot is applicable to a measurement and how stale/undated records are represented.
3. Return matches with source ID, snapshot ID, record ID/value, source revision and measurement references.
4. Keep dataset match, network availability and measurement confidence as separate fields.
5. Do not treat dataset membership as scan authorization or as ground truth.
6. Add DB integration tests for exact IP/domain matches, CIDR boundaries, multiple sources, stale snapshots, no match and duplicate records.
7. Add bounded query/index strategy based on real expected data volume; do not add another database or analytics subsystem.

**Exit criteria:** every correlation result is reproducible and links to the exact dataset snapshot/record and scan observation; no-match and stale-data cases are explicit.

## Operational acceptance (requires operator infrastructure)

| Item | Status | Required evidence |
|---|---|---|
| Clean-VM install from release archives | Not verified | Clean Linux Server/Agent hosts, systemd startup and completed scan |
| Independent-network validation | Not verified | Two agents behind intended TLS proxy on distinct networks |
| Sustained-load alerting | Partial | Trigger and verify actionable alerts |
| WAL/PITR | Not configured | RPO/RTO, WAL archive and restore drill |

Local v0.2.0 verification already completed: unit/race tests, E2E/recovery E2E, v0.1.6 database upgrade, logical backup/restore, archive checksums/contents and packaged server startup on a clean DB. See `docs/RELEASE-READINESS.md`.

## Later, gated work

- TLS typed handshake metadata.
- Forward DNS, then separately scoped UDP/QUIC probes.
- Richer vantage analytics.
- Traceroute/path diagnostics.
- Nmap service inspection only for explicitly authorized targets, with narrow scope and auditable operator confirmation.

## Explicit non-goals for the next increment

- No new database, queue, cache or orchestration platform.
- No Kubernetes migration.
- No generic unrestricted port scanning.
- No ML-based verdict replacement.
- No expansion into DNS/UDP/QUIC while Stage 7 is in progress.
- No broad refactor of the scanner or job lifecycle unless a concrete defect blocks Stage 7.

