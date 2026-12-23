# Module gap analysis

**Baseline:** `master` code at `f29e2c2200e63e206f1911c72043dab7c83f6a58` (2026-12-22), latest published release `v0.2.0`; CI #217 passed.

This document lists remaining engineering gaps. Completed features are not repeated as future work.

## 1. Distributed platform

| Area | Implemented baseline | Remaining gap |
|---|---|---|
| Agent registry | One-time enrollment, credentials, heartbeat, revocation | Credential rotation and long-term lifecycle policy |
| Job dispatch | Polling, scheduler, bounded batches, leases, attempt fencing | Fleet-scale capacity policy and explicit operator cancellation |
| Recovery | JSONL journal/spool, retries, resume/redelivery | Non-Linux descendant-process guarantee differs from Linux |
| Persistence | Atomic report/job completion, TimescaleDB | Retention/compression, WAL/PITR and production restore drills |
| Observability | Prometheus metrics, Grafana dashboards | Sustained-load alert validation and SLOs |
| Vantage comparison | Basic DB/server/bot comparison and public aggregate dashboard | Sample sufficiency beyond the current three-agent suppression, freshness, percentiles and observation drill-down |

## 2. Dataset pipeline

Implemented in v0.2.0:
- normalization of IP, CIDR and domain records;
- deterministic imports and provenance manifests;
- pinned source adapters (hxehex and kort0881);
- PostgreSQL snapshots, records, import errors and refresh state (migrations 007–008);
- idempotent persistence and snapshot diff;
- per-source automatic refresh with failure isolation.

Remaining:
- correlate dataset records/snapshots with scan measurements (Stage 7);
- define time-window semantics, CIDR containment, stale-record handling and provenance-preserving match results;
- avoid treating a dataset entry as measurement evidence or scan authorization.

The hxehex and kort0881 upstream mirrors must not be counted as independent confirmations when they share the same underlying source data.

## 3. Target authorization

Implemented in v0.2.0:
- `pkg/allowlist` supports IP, CIDR and domain rules;
- migration 009 creates `scan_target_rules`;
- canonicalization, deny-wins and default-deny behavior;
- server checks targets before job creation;
- current agents request server-side authorization at the job-start transition; the legacy rules endpoint remains only for older clients;
- CLI `allowlist add|list|remove` and authenticated `GET /api/v1/agents/allowlist`.

Current master also contains migration 011 for versioned bulk exact-IP lists. Imports stream through PostgreSQL COPY, use indexed SQL membership checks, retain prior versions, support deactivation/rollback, and are streamed into bounded scheduler jobs. Exact manual IP rules are queried in SQL; only CIDR/domain rules are loaded into Go. Bulk scheduler batches filter individual exact/CIDR denies rather than dropping the whole batch. Full-scale 4-million-entry performance acceptance remains outstanding.

Important boundary: domain rules authorize the hostname. Resolved CDN addresses are not each required to have an independent IP allow rule. The current flow resolves names during agent verification but does not pin the resolved address through the later connection; DNS rebinding/pinning is a separate hardening task. Dataset membership never grants authorization.

## 4. Measurement and protocol modules

| Module | Current state | Remaining work |
|---|---|---|
| TCP | Implemented | Richer transport diagnostics where evidence justifies them |
| TLS | Handshake outcomes and client-profile comparisons | Typed TLS version, cipher, certificate and ALPN extraction |
| HTTP | Status/block-page checks; typed HTTP observation when status is returned | Redirect chain and carefully selected response metadata |
| Throughput | Run-level controlled test/control heuristic | Controlled project-owned endpoints and richer transfer telemetry |
| DNS | Distributed forward DNS job with UDP/TCP, TC fallback and typed observation | Multi-resolver comparison and richer DNS analytics; no standalone DNS liveness verdict |
| UDP | No general distributed probe | Bounded protocol-specific measurements |
| QUIC/HTTP3 | Not implemented | Requires UDP foundation and dedicated capability/observation tests |
| Nmap | Not implemented | Gated, opt-in service inspection only for explicitly authorized targets |

`tcp_tls` and `dns` are registered distributed probe kinds. UDP and QUIC/HTTP3 remain unimplemented as separate distributed probe kinds; typed model structs alone do not imply executable probes.

## 5. Analytics and operations

Remaining analytics:
- Stage 7 dataset-to-measurement correlation;
- Public dashboard operator acceptance (real DB preview, privacy review, SQL plans/latency and eventual TLS/rate-limited deployment);
- sample counts, median/p95 and freshness indicators;
- explicit missing/insufficient vantage signals;
- links from derived verdicts to raw observations and methodology version.

Remaining operations:
- clean-VM installation from the actual v0.2.0 archives;
- multi-network operation through the intended TLS reverse proxy;
- sustained-load alert validation and SLO definition;
- WAL archiving/PITR and recurring restore drills;
- TimescaleDB retention/compression policy.

Logical backup/restore and the v0.1.6→v0.2.0 schema upgrade were verified locally; see [RELEASE-READINESS.md](RELEASE-READINESS.md). Do not describe those checks as production DR acceptance.

## 6. Execution boundaries

The Telegram bot runs a local scanner/reporting path and does not dispatch work through remote agents. Keep this separation unless a concrete requirement justifies changing it.

Nmap must never run automatically against traceroute hops, imported datasets or arbitrary third-party infrastructure. Require explicit authorization, narrow scope, rate limits, audit records and operator confirmation.

## Priority order

1. Complete Stage 7 dataset↔measurement correlation as a bounded, provenance-preserving feature.
2. Perform clean-VM installation of the published Server and Agent archives.
3. Validate two or more agents on independent networks through the intended TLS reverse proxy.
4. Validate sustained-load metrics/alerts and define operational SLOs.
5. Configure WAL/PITR only when the operator's recovery objectives and infrastructure are defined.
6. Evaluate typed TLS metadata and remaining probe expansion as separate scoped increments.
7. Keep Nmap gated until path diagnostics and explicit authorization workflows are mature.

Avoid new infrastructure dependencies unless measured requirements justify them.
