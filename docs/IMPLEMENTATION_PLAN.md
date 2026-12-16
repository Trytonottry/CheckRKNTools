# Implementation plan

**Reviewed baseline:** `0571fd38b0680f5b77f8925ddbad86270336fcd3` (`ai/typed-observations-persistence`, 2026-12-16).

## Current roadmap position

The project has completed its initial distributed-platform implementation and is now in the **functional acceptance and release-readiness** stage.

| Workstream | Status | Evidence / remaining acceptance |
|---|---|---|
| Distributed platform foundation | Implemented | Registry, enrollment, queue, replicated jobs, leases/fencing, JSONL journal, retry, atomic result persistence |
| Documentation alignment | Complete | README and architecture/implementation documents synchronized with current code |
| Linux agent process lifecycle | Implemented; CI-verified | Scanner runs in its own process group; cancellation kills the group; Linux parent-death signal prevents the scanner from surviving a hard agent termination; E2E checks this |
| CI functional baseline | Passing | Unit/race tests, vet, builds, DB-backed E2E, recovery scenario, Compose/Grafana/Prometheus readiness |
| Release archive contents | Implemented; workflow validation added | Role-specific configs and systemd units are included and checked after extraction |
| Clean-host installation | Not yet verified | Install both packages on clean Linux hosts, validate permissions/systemd units, start services and complete one real scan |
| Upgrade compatibility | Not yet verified | Apply migrations to a database created by the previous released schema and verify existing data remains readable |
| Production-like multi-vantage operation | Not yet verified | Test agents behind real networks and TLS reverse proxy, observe queue/retry/metrics over time |

The typed-observation/capability-negotiation implementation is recorded in commit `0571fd38b0680f5b77f8925ddbad86270336fcd3`. Its CI result must be checked on that commit; successful CI is not a substitute for clean-host installation or a live multi-network deployment. This proves the scenarios implemented in CI pass; it is not a substitute for clean-host installation or a live multi-network deployment.

## Completed foundation

The initial distributed platform is implemented; it is not a future phase:

- database-backed agent registry, one-time enrollment, permanent credentials, heartbeat and revocation;
- server-side manual and scheduled jobs, per-agent replicated assignment, bounded batches;
- polling, expiring leases, attempt fencing, and start/complete/fail transitions;
- agent-side JSONL journal/spool, retry/redelivery, and resume after restart;
- atomic persistence of report data and job completion;
- selected raw observations, observation timestamps, methodology versioning;
- vantage comparison, Prometheus metrics, Grafana dashboards, and Telegram reporting;
- CI, database-backed integration coverage, and end-to-end recovery scenarios;
- Linux scanner process-group cancellation and parent-death cleanup, covered by unit and E2E tests.

See [Architecture status](ARCHITECTURE_AUDIT.md) and [Module gap analysis](MODULE_GAP_ANALYSIS.md).

## Remaining work

| Priority | Work item | Deliverable / acceptance criteria |
|---|---|---|
| P0 | Clean release installation | Extract Server and Agent archives on clean Linux hosts; install files with documented ownership/modes; validate systemd units; start services; enroll an agent and complete a scan |
| P0 | Database upgrade compatibility | Run migrations against a representative database from the previous release; verify existing scans/results, agent records, and dashboards remain usable |
| P1 | Job reliability edge cases | Implemented; CI-verified | DB-backed tests cover duplicate completion, stale attempt fencing, lease expiry/reassignment, exhausted attempts, revoked agents, and retry after cancelled database requests |
| P1 | Production-like network validation | Exercise enrollment, polling, result delivery, and vantage comparison through TLS reverse proxy from at least two independent networks |
| P1 | Operational observability | Verify real Prometheus scrape health and useful alerts for stale agents, queue age, lease expiry, spool growth, and failed deliveries |
| P1 | Typed observation persistence and capability negotiation | Implemented; automated tests added | Scanner emits tcp/http typed observations; `results.observations` JSONB stores them under the `observations` key next to the legacy envelope; round-trip and compatibility tests added. TLS handshake details (version/cipher/ALPN) and remaining protocol payloads still need extraction before new probe kinds |
| P2 | Dataset provenance and snapshots | Implemented — registry adapters (hxehex, kort0881), snapshot/record/error/refresh-state tables, transactional idempotent import, SQL diff, server-side refresh loop |
| P2 | DNS probes | Forward DNS measurements across configured resolvers; structured RCODE, answers, TTL, latency, and errors |
| P2 | TLS/HTTP metadata | Structured TLS version, cipher, certificate, ALPN, HTTP redirect and response metadata |
| P3 | UDP and QUIC | Separate bounded probes with explicit configuration, capability detection, timeouts, and tests |
| P3 | Vantage analytics | Sample counts, median/percentiles, freshness, missing-vantage indicators, observation drill-down |
| P3 | Target policy and allowlists | Canonical IP/domain/CIDR model, authorization provenance, DNS pinning, immutable target snapshots and per-job limits |
| P3 | Operations | Retention/compression, backup/restore drills, production SLOs |

### Observation envelope: progress

Implemented (see [OBSERVATIONS.md](OBSERVATIONS.md)):

- `ScanJobSpec.kind` names the measurement; the legacy `tcp_tls` kind is omitted from JSON, so agents that predate the field see unchanged jobs. An agent rejects a kind it does not know instead of running something else.
- Migration 005 adds nullable `scans.run_config JSONB`. The scanner reports its full effective configuration, the agent forwards it (sanitized, with `agent_version` and `job_kind`), and the server validates it strictly. Previously even the five keys the scanner wrote were dropped by the agent.
- `results.observations` carries `schema` and `probe`.
- `LOCAL_DENIED` / `LOCAL_RESOURCE` error types separate failures of the measuring host from network interference; `NET_UNREACH`, `CONN_ABORTED`, `EOF` and `DNS_*` replace former `UNKNOWN`/`SYSCALL_ERROR` cases.
- The scanner stops on SIGINT/SIGTERM without journaling or reporting interrupted probes, writes no partial report, and exits with status 130. Agent-side cancellation is unchanged (process-group kill).

Typed `ProbeResult.Observations` are persisted (tcp/http) and capability negotiation is implemented: agents advertise supported kinds, the server stores them and leases only matching jobs. Missing, empty, or unknown-only capability lists on heartbeat preserve the last stored value; agents with no stored capabilities default to `tcp_tls`. Still open before new probe kinds: extracting TLS handshake details (version, cipher, ALPN) into `tls` observations and emitting the remaining protocol payloads. Old agents that predate `kind`/`capabilities` default to `tcp_tls` and are safe only while that is the sole kind.

Verified by unit tests and a manual scanner run (SIGTERM, exit 130, resume from the journal). The DB-backed reliability tests and `scripts/e2e_resume.sh` are part of CI; the latest reviewed CI run passed. This is CI verification, not a substitute for a live deployment test.

## Implementation constraints

- PostgreSQL + TimescaleDB remains the source of truth.
- Keep the agent pull model; no inbound agent listener is required.
- Preserve JSONL spool and idempotent result delivery.
- Keep observations separate from derived verdicts; do not treat a timeout as confirmed blocking.
- Do not add Kafka, Redis, or another infrastructure dependency without measured need.
- Keep the Telegram bot's local execution path separate unless a concrete use case justifies integration with the distributed queue.
- Add active network experiments only for explicitly authorized targets.

## Suggested sequence

1. Complete clean-host installation and verify the actual release packages.
2. Validate database upgrade compatibility from the previous released schema.
3. ~~Add DB-backed edge-case tests for leases, fencing, retries, and revocation.~~ Completed and integrated into `master`; CI-verified.
4. Run production-like multi-vantage tests through the TLS reverse proxy.
5. Verify operational metrics and alert conditions under a sustained run.
6. ~~Persist typed observations and add agent capability negotiation.~~ Implemented; automated unit/integration coverage added. Keep new probe kinds disabled until their implementations and observation payloads are complete.
7. Implement dataset provenance, then add DNS and richer TLS/HTTP measurements.
8. Evaluate UDP, QUIC, analytics, target policy, and retention as separate increments.

This plan intentionally excludes unrestricted nmap/third-party network discovery. Traceroute can be considered later as a separately scoped diagnostic feature.
