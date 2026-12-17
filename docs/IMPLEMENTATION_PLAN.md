# Implementation plan

**Reviewed baseline:** `master` at `4eaaf63c34351acacb6a0f11930fb9b6989110fc` (2026-12-17).  
**Released baseline:** `v0.2.0` at `9bf4b5840e91ca48b74f1a3ff64706c079aa527f`.

## Current position

The initial distributed platform and the v0.2.0 dataset/allowlist milestones are implemented. The next feature milestone is Stage 7 dataset-to-measurement correlation. In parallel, several operational acceptance items remain dependent on operator infrastructure.

| Workstream | Status | Evidence / remaining acceptance |
|---|---|---|
| Server/Agent foundation | Implemented | Registry, enrollment, queue, scheduler, leases/fencing, retries, JSONL recovery, atomic result persistence |
| Linux agent process lifecycle | Implemented; CI-verified | Process-group cancellation and parent-death signal; Linux unit/E2E coverage |
| Typed observation persistence | Implemented for TCP/HTTP | Scanner emission, validation and JSONB persistence; typed TLS handshake metadata remains |
| Capability negotiation | Implemented | Agent enrollment/heartbeat capabilities; server claim filtering; only `tcp_tls` registered |
| Dataset ingestion (Stage 2) | Implemented | Pinned adapters, provenance, PostgreSQL snapshots, refresh state and snapshot diff |
| Target allowlists (release milestone Stage 3) | Implemented | Migration 009, IP/CIDR/domain rules, default-deny, deny-wins, server and agent enforcement, CLI and tests |
| v0.2.0 release | Published | Five assets; tag CI passed; checksums/archive contents verified |
| v0.1.6 → v0.2.0 upgrade | Verified locally | Migrations 005–009 applied; seeded data preserved |
| Logical backup/restore | Verified locally | pg_dump/pg_restore to fresh DB; row counts checked |
| Clean-VM release installation | Not verified | Actual release archives need installation on clean Linux hosts |
| Independent-network operation | Not verified | Needs agents on separate networks through TLS reverse proxy |
| Sustained-load alerting | Partial | Metrics exist; alert firing/response not validated |
| WAL/PITR | Not configured | Requires operator RPO/RTO and storage infrastructure |
| Dataset↔measurement correlation (Stage 7) | Not implemented | Next feature milestone |

## Stage 7 — dataset-to-measurement correlation

Implement a minimal, explainable correlation layer over the existing dataset and measurement stores.

Acceptance requirements:
1. Define canonical matching for IP and domain records; specify CIDR containment and IPv4/IPv6 behavior.
2. Define which snapshot applies to a measurement, including stale, missing and undated source timestamps.
3. Preserve provenance in every match: source, snapshot, record, upstream revision and normalized value.
4. Keep dataset match, observed availability and confidence as separate concepts.
5. Link a match to the relevant scan/result/observation IDs and methodology version.
6. Add PostgreSQL integration tests for exact match, no match, CIDR boundaries, multiple snapshots/sources, stale data and duplicates.
7. Keep queries bounded and indexed based on measured query plans. Reuse PostgreSQL/TimescaleDB; do not introduce a second datastore.
8. Dataset membership must never create or modify target allowlist permissions.

Do not add dashboards, ML scoring or a generalized rules engine as part of this stage.

## Operational acceptance

These are not blockers to implementing Stage 7, but remain necessary before claiming production acceptance:

1. Install the actual v0.2.0 Server and Agent archives on clean Linux VMs.
2. Verify service users, ownership, file modes, configuration paths, systemd startup and one authorized end-to-end scan.
3. Deploy at least two agents on independent networks behind the intended TLS reverse proxy; validate enrollment, polling, result delivery and vantage comparison over time.
4. Exercise alerts for stale agents, queue age, lease expiry, spool growth and failed delivery.
5. Define RPO/RTO, configure WAL archiving/PITR if required, and perform a restore drill.

## Later work

- Typed TLS handshake metadata (version, cipher, certificate and ALPN).
- Forward DNS measurements and resolver comparison.
- UDP and QUIC/HTTP3 as separately scoped distributed probe kinds.
- Richer vantage analytics: sample counts, freshness, percentiles and insufficient-data indicators.
- Traceroute/path diagnostics.
- Nmap service inspection only as an opt-in, narrow, auditable operation on explicitly authorized targets.

## Constraints

- PostgreSQL + TimescaleDB remains the source of truth.
- Preserve the outbound agent pull model, JSONL spool, idempotency and lease fencing.
- Keep observations separate from derived verdicts; a timeout is not proof of blocking.
- No Kafka, Redis, ClickHouse, Kubernetes migration or additional database without measured need.
- Do not start multiple roadmap workstreams in parallel.
- A feature is done only when implementation, persistence (where applicable), tests, documentation and a working scenario agree.

