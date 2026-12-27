# CheckRKNTools — roadmap

**Status baseline:** master at `ac3ef34bd8e35ded19e5b1c3b13e41d634dc7950` (2026-12-27). Release state and implementation evidence are maintained in `docs/AI/IMPLEMENTATION-STATUS.md`.  
**Purpose:** strategic roadmap for the existing CheckRKNTools project. This document describes the intended product direction and ordered work; it does not claim that unchecked items are implemented.

## 1. Product mission

CheckRKNTools is a distributed platform for measuring internet-resource availability, diagnosing network behavior, and researching possible traffic filtering, throttling, and other forms of network interference.

The platform collects comparable observations from independent networks, regions, and providers. It preserves measurement context and raw evidence so that results can be reproduced and re-evaluated. Analytical classifications are hypotheses derived from observations, not ground truth.

The system is intended to answer three different questions:

1. **What happened?** Which connection stages, protocols, destinations, and measurements succeeded or failed?
2. **Where did the behavior change?** At which point along the observed path does reachability, latency, or packet behavior become anomalous?
3. **How consistent is the evidence?** Can the result be reproduced across time, agents, providers, address families, and control measurements?

A single timeout, traceroute hop, dataset match, or scanner verdict is not proof of intentional filtering.

## 2. Existing architecture and constraints

The project is an existing Go codebase. Extend it; do not replace it.

- **Control Plane / Server:** agent registry, API, job lifecycle, scheduler, target snapshots and metrics.
- **Agents:** outbound-only communication, enrollment, heartbeat, job polling, execution, local journal/spool and result delivery.
- **Scanner:** existing TCP/TLS/HTTP-oriented measurements and classification.
- **Persistence:** PostgreSQL + TimescaleDB as the source of truth.
- **Operations:** Docker Compose, Prometheus, Grafana, systemd units, GitHub Actions CI and tagged release packaging.
- **Telegram bot:** currently uses its local scanner/reporting path; it is separate from distributed job execution.

Engineering constraints:

- Preserve the current Controller/Agent pull model, job lifecycle, leases/fencing, JSONL recovery, idempotent delivery and atomic result persistence.
- Keep PostgreSQL + TimescaleDB. Do not introduce Kafka, Redis, ClickHouse, Kubernetes or another infrastructure dependency without measured need.
- Keep raw observations separate from derived verdicts.
- Preserve backward compatibility for existing agents, job payloads and stored observations, or provide an explicit migration/compatibility plan.
- Do not add a distributed probe kind until typed observation persistence and agent capability negotiation are implemented and tested.
- Do not create a separate database table for every protocol by default. Choose storage based on actual query patterns and compatibility needs.
- All active measurements must be limited to systems and networks owned by the operator or explicitly authorized for testing.
- No unrestricted discovery or scanning of third-party networks.

## 3. Current implementation baseline

The v0.2.0 release completed the Stage 2 dataset-ingestion milestone and the Stage 3 target-allowlist milestone. The Stage 3 workstream below also describes future probe expansion; allowlist implementation itself is complete.

The following is based on the bounded static review recorded in `docs/AI/PROJECT-STATE.md` and `docs/AI/IMPLEMENTATION-STATUS.md`. Re-check source and tests before relying on it for implementation decisions.

### Implemented foundation

- Go scanner with TCP/TLS/HTTP-oriented checks, verdict classification and throughput heuristic.
- Control Plane API, agent enrollment, credentials, heartbeat and revocation.
- Server-side job queue, scheduler, bounded target batches, leases and attempt fencing.
- Agent pull model, JSONL journal/spool, resume, retry and result redelivery.
- Atomic persistence of scan results and job completion.
- PostgreSQL + TimescaleDB storage, legacy observations and persisted typed TCP/HTTP observations.
- Effective run configuration persisted in `scans.run_config`.
- Basic cross-vantage comparison.
- Embedded public research dashboard with aggregate overview, time series, verdict distribution, provider aggregates and provider comparison; read-only API, fixed ranges, 30-second polling, security headers and small-cohort suppression.
- Baseline Prometheus/Grafana monitoring.
- CI, E2E/recovery scenarios and published v0.2.0 Server/Agent release archives.
- Linux scanner process-group cancellation and parent-death cleanup.

### Incomplete or not production-verified

- Public dashboard is implemented and CI-verified, but local operator preview, real-database privacy review, SQL performance validation and public deployment are pending.
- Clean-host installation of the actual Server and Agent release archives.
- Upgrade compatibility from a representative previous-release database.
- Sustained operation with agents deployed in at least two independent networks through the intended TLS reverse-proxy topology.
- Operational validation of alerts and metrics under real failure conditions.
- Clean-VM installation of the published Server and Agent archives.
- Independent-network deployment and sustained-load alert validation.
- WAL/PITR configuration and restore drills.
- Dataset-to-measurement correlation (Stage 7).
- Typed TLS handshake metadata; UDP/QUIC remain future probe kinds.
- Richer vantage analytics, retention/compression and production SLOs.

### Important status rule

CI passing is not equivalent to production acceptance. Do not mark installation, database upgrade, real multi-vantage operation, alerting or backup/restore as complete without executing and recording the corresponding acceptance test.

## 4. Roadmap overview

| Execution order | Workstream | Priority | Start condition / exit condition |
|---:|---|---:|---|
| 0 | Methodology v2 — measurement reliability and performance benchmark (Stage 17 + folded Stage 12) | P0/P1 | Classification, control measurements, versioned observations and per-profile performance samples prevent false certainty and establish observational agent baselines; release v0.4.0 is blocked until v0.3.6 updater release is accepted |
| 1 | Safe self-update and recovery tooling | P0 | Server and Agent can update from the latest stable release with verified artifacts, protected state, server database/token backups, health checks and rollback |
| 2 | Shared dispatch design and migration (Stage 16) | P0/P1 | Reviewed design and feature-flagged shared queue with atomic claims, idempotency, leases, fencing and rollback |
| Deferred | Production baseline and acceptance (Stage 0) | P0 | Explicitly deferred by operator; clean install/upgrade, real independent-network operation, alerts and WAL/PITR remain unverified and are not silently considered complete |
| 3 | Agent progress telemetry and Watchdog (Stage 11) | P1 | Progress is observable; Watchdog detects incidents with bounded reads and separate SQLite history |
| 4 | Recovery, installation and operational acceptance (Stages 0/11) | P0/P1 | Clean install/upgrade, independent networks, recovery, alerts, backup/restore and RPO/RTO demonstrated |
| 5 | Operator portal and methodology-aware analytics (Stage 13) | P1/P2 | Operators inspect fleet health and measurement evidence; public/private boundaries and methodology versions enforced |
| 6 | Observation contract completion (Stage 1) | P1 | Typed TLS metadata and remaining mixed-version/data-path gaps tested end-to-end |
| 7 | Dataset ingestion/provenance audit (Stage 2) | P2, maintenance | Existing import pipeline verified reproducible; only concrete gaps addressed |
| 8 | Remaining DNS analysis (Stage 6) | P2 | Multi-resolver and cross-vantage DNS differences reproducible and linked to raw observations |
| 9 | Controlled probe expansion (Stage 3) | P2 | TCP/TLS/HTTP/IPv4-vs-IPv6 gaps implemented with typed observations, authorization and bounded resources; UDP/QUIC gated |
| 10 | Protocol analysis (Stage 4) | P2 | Controlled protocol comparisons produce reproducible, evidence-linked findings |
| 11 | Controlled stream measurements (Stage 5) | P2 | Bounded authorized transfers produce repeatable measurements with controls |
| 12 | Dataset-to-measurement correlation (Stage 7) | P2 | Dataset provenance, measured availability and confidence remain separate and queryable |
| 13 | Research analytics (Stage 8) | P2 | Cross-vantage and temporal analysis reports sample sizes, uncertainty and methodology version |
| 14 | Traceroute/path diagnostics (Stage 9) | P2 | Rate-limited diagnostics link path observations to source results and preserve uncertainty |
| 15 | Automated processing and ML datasets (Stage 14) | P2, gated | Reproducible Parquet datasets; ML only after labels and leakage-safe evaluation |
| 16 | Authorized hop/service inspection (Stage 10) | P3, gated | Explicit authorization, operator approval, narrow scope and audit trail |
| 17 | Container orchestration evaluation (Stage 15) | P3, deferred | K3s/Kubernetes considered only after application-level failover and a measured managed-pool need |

The execution order above supersedes the historical Stage numbers for prioritization. Stage numbers remain stable identifiers for existing detailed sections and cross-references; they are not an execution sequence.

### Delivery policy — one active workstream

- Work strictly from the active execution queue downward. Only the first unfinished item is the active workstream.
- Stage 0 production acceptance is explicitly deferred by operator decision. This is a recorded prioritization exception, not evidence that its installation, upgrade, multi-vantage, alerting or backup/restore criteria have passed. Methodology v2 remains the current active workstream, but its v0.4.0 release is gated on completing and publishing safe self-update/recovery tooling as v0.3.6. The updater is implemented and released first; only then may v0.4.0 be published.
- Keep one primary feature/workstream in active implementation. Prerequisite fixes and production incidents may proceed only when they directly unblock or protect it.
- A workstream is complete only when its exit criteria are demonstrated in code/tests and, where required, on the operator's real environment.
- If a prerequisite fails, stop and resolve it before moving forward; do not silently skip it.
- Reassess the order only when new production evidence changes risk or dependencies; record the reason here.
- Verify completed foundations and close acceptance gaps instead of rebuilding them.
- Do not start ML, orchestration, broad probe expansion or automatic diagnostics while measurement quality, dispatch and recovery remain unaccepted.

### Release and versioning policy

Every completed top-level item in the **Immediate execution queue** produces exactly one Git tag and one GitHub Release. A release represents an accepted deliverable, not merely merged code or a collection of commits.

- Use Semantic Versioning: `MAJOR.MINOR.PATCH`. Increment **MINOR** for a completed roadmap workstream that adds or materially changes product capability; **PATCH** for backward-compatible fixes and maintenance releases between workstream milestones; **MAJOR** only for an intentional incompatible public/API/data-contract change.
- Use a plain immutable tag such as `v0.4.0`. The GitHub Release title names the roadmap item (for example, `Methodology v2`); the release body records its execution-order number and roadmap link. Do not encode roadmap labels into the SemVer tag.
- Assign the actual version only when the item is accepted, based on the latest published release. Do not pre-allocate versions or create placeholder tags.
- Create the tag on the exact commit that passed acceptance and is intended for release. Never move or reuse a published tag. If a release must be corrected, publish a new patch version.
- Each release must include: scope and user-visible changes; linked roadmap item and Issues; migration/configuration/compatibility notes; security and authorization implications; tests and production acceptance evidence; known limitations; upgrade and rollback notes; supported artifact/platform matrix where applicable.
- Update `CHANGELOG.md` (or the repository's established changelog location) as part of the same delivery. Keep release notes and changelog consistent.
- A roadmap item may contain multiple Issues and implementation PRs, but they do not each create a separate milestone release. Split a roadmap item into separately releasable deliverables only by explicitly updating the roadmap and defining independent acceptance criteria first.
- Documentation-only roadmap maintenance (including this PR) does not count as completion of a product workstream and does not create a product release.
- An acceptance/operations-only roadmap item still gets a GitHub Release if it is a top-level queue item; clearly label it as an acceptance milestone and do not imply that new binaries were produced when they were not.
- Do not mark an item complete or start the next item until its acceptance evidence is recorded, the changelog is updated, and its tag and GitHub Release are published.

The mapping below is intentionally version-neutral until each item is accepted. Release versions are assigned sequentially at release time.

| Execution order | Roadmap item | Release title | Tag / status |
|---:|---|---|---|
| 0 | Methodology v2 | Methodology v2 | Code/CI passed; controlled ARM hardware acceptance pending; publish only after v0.3.6 updater release |
| 1 | Safe self-update and recovery tooling | Safe self-update and recovery tooling | Required prerequisite release v0.3.6 before v0.4.0 |
| 2 | Shared dispatch | Shared dispatch | Pending |
| Deferred | Production baseline and acceptance | Production baseline acceptance | Deferred by operator; acceptance evidence outstanding |
| 3 | Progress telemetry and Watchdog | Agent telemetry and Watchdog | Pending |
| 4 | Recovery and production operations | Recovery and operations | Pending |
| 5 | Operator portal | Operator portal and analytics | Pending |
| 6 | Observation contract completion | Observation contract completion | Pending |
| 7 | Research foundations | Dataset ingestion and provenance audit | Pending |
| 8 | Remaining DNS analysis | DNS analysis | Pending |
| 9 | Probe expansion | Controlled probe expansion | Pending |
| 10 | Protocol analysis | Protocol analysis | Pending |
| 11 | Controlled stream measurement | Controlled stream measurement | Pending |
| 12 | Dataset correlation and research analytics | Research analytics | Pending |
| 13 | Traceroute diagnostics | Traceroute diagnostics | Pending |
| 14 | Processing/Parquet/ML | Data processing and ML foundations | Pending |
| 15 | Authorized service inspection | Authorized service inspection | Pending |
| 16 | Orchestration evaluation | Orchestration evaluation | Pending |

Stages may be split into small releases. Do not start a downstream stage while its data-contract or safety prerequisites are missing.

## 5. Stage 0 — Production acceptance of the existing platform

**Goal:** prove that the current product can be installed, upgraded and operated, rather than adding new features before the existing system is accepted.

Tasks:

1. Install the actual Server and Agent release archives on clean supported Linux hosts.
2. Verify archive contents, ownership, file modes, configuration paths and systemd units.
3. Start services, enroll an agent and complete one authorized scan.
4. Upgrade a representative database created by the previous released schema.
5. Verify existing scans, results, agent records, jobs and dashboards remain usable after migration.
6. Deploy at least two agents from independent networks through the intended TLS reverse proxy.
7. Exercise enrollment, polling, lease renewal/expiry, result delivery, server restart and agent recovery during a sustained run.
8. Verify Prometheus scrape health and actionable alerts for stale agents, queue age, lease expiry, spool growth and failed delivery.
9. Record the tested release/tag, database version, configuration, commands, results and unresolved issues.

**Exit criteria:**

- Clean-host install and service startup are reproducible from documented instructions.
- A real authorized scan completes and its result is visible in storage.
- Previous-release database upgrade succeeds without data loss or broken readers.
- Two independent vantage points produce comparable records.
- Failure and recovery scenarios are observed, not merely inferred from unit tests.
- Operator documentation describes tested behavior and rollback/recovery limits.

## 6. Stage 1 — Observation persistence and probe capability contract

**Goal:** finish the data path before introducing new distributed probe kinds.

### 1.1 Typed observation persistence — implemented foundation

The end-to-end path is implemented for current TCP/HTTP scanner observations and distributed DNS observations:

`scanner or DNS executor → ProbeResult → agent journal/spool → API validation → DB write → DB read/analysis`

The existing `results.observations` JSONB envelope is reused; no separate DNS table or migration was added. Legacy observations remain readable. Round-trip, validation and report-delivery tests cover the current path.

Remaining gap: typed TLS handshake metadata (version, cipher suite, certificate and ALPN) is not yet fully extracted and persisted. Do not equate typed observation support with implementation of every protocol model.

### 1.2 Agent capability negotiation — implemented

Agents advertise supported job/probe kinds during enrollment and heartbeat. The server persists normalized capabilities and only leases jobs compatible with the selected agent. Legacy agents with no capability list retain the `tcp_tls` fallback; unsupported kinds are rejected rather than silently mapped to another probe.

The currently registered distributed kinds are `tcp_tls` and `dns`. UDP and QUIC/HTTP3 remain future distributed probe kinds. Mixed-version behavior and capability-aware job claiming have automated coverage.

**Stage 1 status:** core observation persistence and capability negotiation are implemented. Remaining work is richer typed TLS metadata and operator acceptance of the distributed DNS path.

## 7. Stage 2 — Dataset ingestion and provenance

**Goal:** import external network datasets reproducibly, without confusing list membership with measured reachability.

Candidate sources from the original roadmap:

- `hxehex/russia-mobile-internet-whitelist`
- `kort0881/russia-whitelist`
- `bol-van/zapret2` — treat this as a software/research source, not automatically as a whitelist dataset. Identify concrete files and their licenses before writing an adapter.

Tasks:

- Implement source adapters only for verified, relevant upstream formats.
- Fetch and preserve immutable raw snapshots.
- Record upstream repository, commit/revision, file path, retrieval time, source-declared date, license and SHA256.
- Normalize and validate IP, CIDR and domain records.
- Deduplicate while preserving source provenance and original values.
- Detect changes between snapshots and produce deterministic manifests.
- Track parse errors and unsupported records; do not silently discard them.
- Make imports repeatable and safe to rerun.

Logical entities may include sources, snapshots and records. Choose the physical schema after reviewing current tables and query needs. Do not add tables speculatively.

**Exit criteria:** a dataset can be re-imported from a pinned snapshot and produce the same normalized output and manifest; source/license/provenance are visible for each record.

## 8. Stage 3 — Target authorization and network probe expansion

**Goal:** maintain explicit target authorization while adding structured measurements through the existing scanner and distributed job architecture.

**Completed:** IP/CIDR/domain rules, default-deny and deny-wins matching, server-side job-creation enforcement, and final server-side reauthorization immediately before agent execution. Current agents no longer download the global ruleset; the legacy endpoint remains for older clients.

**Bulk target-list extension (unreleased):** versioned exact-IP inventories, streaming PostgreSQL COPY import, indexed SQL authorization, scheduler batching, per-IP deny filtering, deactivation and rollback. See `docs/DISTRIBUTED_JOBS.md` and `docs/UPGRADE.md`.

The remaining work in this stage is probe expansion. Do not treat imported dataset membership as authorization.

Implement in this order:

1. **DNS:** A/AAAA/CNAME, resolver identity, RCODE, answers, TTL, latency, timeout and transport.
2. **TCP:** connect outcome, duration, destination address, address family, timeout, refused/reset and local/network error distinction. Reuse existing TCP measurement behavior where possible.
3. **TLS:** negotiated version, cipher suite, certificate metadata, SNI, ALPN, handshake timing and typed error.
4. **HTTP:** status, selected safe response metadata, content length/size, timing, redirect chain and transport errors.
5. **IPv4/IPv6 comparison:** controlled comparison of the same logical target, with resolved addresses and context preserved.
6. **UDP:** only for clearly specified bounded protocols or controlled endpoints; generic UDP silence must not be interpreted as filtering.
7. **QUIC/HTTP3:** only after UDP foundations, capability negotiation and typed persistence are stable.

Each probe must:

- Have bounded timeouts, concurrency, payload sizes and retry behavior.
- Return a structured observation, not a free-form verdict.
- Support context cancellation.
- Preserve resolver, destination, protocol and measurement configuration.
- Distinguish remote behavior from local host/resource failures.
- Have unit and integration tests, including negative and timeout cases.

**Exit criteria:** each enabled kind has persisted typed results, compatibility tests, bounded resource usage and documented interpretation limits.

## 9. Stage 4 — Protocol analysis

**Goal:** compare controlled protocol variants and identify reproducible differences.

Research dimensions:

- TLS 1.2 versus TLS 1.3.
- SNI-present versus controlled SNI-absent cases where technically valid.
- ALPN negotiation.
- HTTP/1.1 versus HTTP/2.
- HTTP/3/QUIC when Stage 3 supports it.
- IPv4 versus IPv6.
- TCP versus UDP where a meaningful equivalent test exists.

Tasks:

- Define repeatable scenarios with control measurements.
- Keep destination, time window, vantage point and other variables as comparable as possible.
- Record raw handshake and transport observations.
- Compare repeated samples and report confidence/limitations.
- Avoid attributing a difference to DPI without independent evidence and controls.

**Exit criteria:** scenario outputs are reproducible and every analytical result links to its source observations and methodology version.

## 10. Stage 5 — Controlled stream measurement

**Goal:** investigate transfer degradation and possible size/rate thresholds against project-owned or explicitly authorized endpoints.

Initial bounded transfer sizes from the original design:

- 1 MiB
- 4 MiB
- 8 MiB
- 16 MiB
- 20 MiB
- 32 MiB
- 64 MiB

Tasks:

- Use a project-controlled endpoint and explicit test authorization.
- Record bytes sent/received, duration, throughput, timeout, reset and endpoint identity.
- Record transport/application context and test configuration.
- Collect TCP retransmission information only where supported and permissions allow.
- Keep test rate, concurrency and total bytes bounded.
- Compare against a control endpoint and repeated runs.
- Treat MTU/MSS, PMTUD, TCP window, retransmission, TLS record boundaries, endpoint limits and network filters as competing hypotheses.

Do not infer DPI from a transfer threshold or TLS record-size correlation alone.

**Exit criteria:** repeatable bounded measurements with control comparisons, structured observations and documented limits.

## 11. Stage 6 — DNS analysis

**Status:** the initial distributed DNS measurement path is implemented: one query per job, explicit query name/type and resolver, UDP or TCP transport, TCP fallback for truncated UDP responses, typed observation persistence and job-specific result validation. Operator end-to-end acceptance against the intended database remains outstanding.

**Remaining goal:** identify persistent DNS response differences across resolvers, transports and vantage points.

Remaining tasks:

- Add bounded multi-resolver comparison using configured resolvers, not arbitrary open resolvers by default.
- Compare repeated UDP and TCP DNS observations across agents and time.
- Analyze A, AAAA and CNAME answers, RCODE, TTL and response timing.
- Preserve full relevant response data and resolver identity.
- Repeat measurements over time and from multiple agents.
- Account for GeoDNS, CDN, anycast, resolver location, cache state and DNSSEC behavior where applicable.
- Report anomalous differences as observations/hypotheses, not confirmed DNS injection without corroboration.

**Exit criteria:** DNS findings are reproducible, time-aware and linked to raw resolver observations.

## 12. Stage 7 — Dataset-to-measurement correlation

**Goal:** correlate dataset records with actual measurements without treating either as ground truth.

Tasks:

- Match IP, CIDR and domain records using canonical normalization.
- Preserve source snapshot and record provenance.
- Correlate matches with measurements from comparable time windows.
- Detect stale records and changes between dataset snapshots.
- Report separate dimensions:
  - Dataset Match
  - Network Availability
  - Measurement Confidence
- Define false-positive/false-negative metrics only relative to a documented dataset and measurement methodology.

**Exit criteria:** every match identifies its source snapshot and every availability claim links to measured observations.

## 13. Stage 8 — Research analytics

**Goal:** provide statistically defensible comparison across agents, networks, providers and time.

Tasks:

- Compare observations by agent and measurement point.
- Associate provider/ASN only when the source and observation timestamp are known; distinguish agent's access provider from destination network ownership.
- Calculate sample count, success/failure/timeout rates, median and p95 latency where sample sizes support them.
- Show freshness, missing vantage points and insufficient sample warnings.
- Correlate measurements with dataset snapshots and path diagnostics.
- Link every finding to the underlying observations and methodology version.
- Export reproducible reports.

Do not add ML or complex scoring until sufficient quality-controlled data exists. Model output must not replace source observations or imply ground truth.

**Exit criteria:** analytics are explainable, reproducible and explicit about sample size, freshness and uncertainty.

## 14. Stage 9 — Path diagnostics and intervention localization

**Priority:** P2, after the diagnostic job contract and rate limits are agreed.  
**Goal:** determine where along a measured route network behavior begins to differ and correlate that evidence with prior scan observations.

### 9.1 Traceroute measurements

- Implement bounded IPv4/IPv6 path measurements, with explicit probe method and timeout limits.
- Record each hop's TTL, responding address, RTT samples, response type and timeout.
- Preserve the raw path observation and the measurement timestamp.
- Repeat measurements and compare routes across agents and time.
- Associate hop addresses with ASN/provider metadata using timestamped, provenance-aware enrichment.
- Link path runs to the originating agent, job, target and relevant scan/observation IDs.

### 9.2 Interpretation

- A non-responding hop is not proof of packet loss or filtering; routers may rate-limit or suppress TTL-expired responses.
- Routes can be asymmetric; ECMP, MPLS, tunnels, NAT and anycast can hide or change the apparent path.
- A traceroute identifies observed path behavior, not necessarily the physical or administrative device responsible.
- Provider attribution is a hypothesis unless supported by reliable, timestamped routing/ASN evidence.
- A suspected intervention location requires repeated measurements, control destinations and corroboration from independent vantage points.

### 9.3 Data model and correlation

Prefer a path-run entity linked to the existing scan/job and its observations. Store hop observations as structured child data or JSONB according to query needs. Avoid duplicating the original scan result or creating an unrelated measurement database.

**Exit criteria:** a path diagnostic can be reproduced and correlated with the exact earlier scan observations, with uncertainty and attribution provenance visible.

## 15. Stage 10 — Authorized hop/service inspection

**Goal:** optionally inspect services on a suspected hop only when the operator has explicit authorization for that address.

Nmap is not a default follow-up for every traceroute hop. Intermediate routers and provider infrastructure are third-party systems unless proven otherwise.

Requirements:

- Require an explicit allowlist of owned or authorized target addresses and documented authorization.
- Never automatically scan every hop discovered by traceroute.
- Keep scans narrow, rate-limited, timeout-bounded and limited to the minimum approved ports/probes.
- Record tool version, exact scan profile, authorization reference, start/end time and raw result provenance.
- Do not store or expose unnecessary service/banner data.
- Link inspection results to the path run and relevant scan records.
- Provide a dry-run/plan mode and auditable operator confirmation before execution.

**Exit criteria:** authorized inspection is opt-in, auditable, bounded and cannot be triggered by an untrusted target or traceroute result alone.

## 16. Stage 11 — Operations maturity (continuous)

- Define retention and TimescaleDB compression policies based on measured volume and query requirements.
- Document and execute PostgreSQL backup and restore drills.
- Verify agent spool disk limits, cleanup and recovery under prolonged server outage.
- Define SLOs for server API availability, job completion latency, agent freshness and result-delivery delay.
- Alert on actionable conditions and test alert delivery.
- Document upgrade, rollback, credential rotation and disaster-recovery procedures.
- Review resource limits and security boundaries before enabling new probe kinds.

## 17. Module delivery lifecycle

Every module follows the same delivery sequence:

1. Verify current source, tests, interfaces and data model.
2. State the problem, scope and explicit non-goals.
3. Define observation schema and compatibility behavior.
4. Define resource, security and authorization limits.
5. Specify unit, integration, migration and E2E tests.
6. Implement the smallest coherent increment.
7. Run targeted tests, then relevant full checks.
8. Inspect the diff and verify no unrelated changes.
9. Update user and operator documentation.
10. Record evidence, limitations and the next task in `docs/AI/IMPLEMENTATION-STATUS.md`.

A module is done only when the behavior is implemented, persisted where required, tested, documented and demonstrated in a working scenario. Compilation alone is insufficient.

## 18. Immediate execution queue

Updated 2026-12-26. Stage 12 performance telemetry/aggregation is folded into Methodology v2; this is the single ordered execution list. Only the first unfinished item is active; later items are not parallel projects.

1. **Production baseline and acceptance (P0):** review implementation/status against the deployed release; preview the public dashboard against a disposable database copy; verify privacy, sparse/empty states and query performance; complete distributed DNS end-to-end validation. Record actual gaps rather than assuming old acceptance statements are current.
2. **Methodology v2 (P0/P1):** audit verdict classification and persisted observations; separate DNS/TCP/TLS stages and network error classes; implement independent control endpoints and measurement-quality flags. Add bounded repeats, cross-agent comparison, per-profile agent throughput benchmarking, adaptive parameters and methodology versioning. TCP timeout is not proof of blocking.
3. **Shared dispatch (P0/P1):** finish [design issue #31](https://github.com/Trytonottry/CheckRKNTools/issues/31), then implement the smallest feature-flagged shared-queue migration. Preserve pinned jobs, idempotency, capabilities, fairness, leases, fencing, retries and rollback. No switch before concurrency and mixed-version tests pass.
4. **Progress telemetry and Watchdog (P1):** implement [progress telemetry #27](https://github.com/Trytonottry/CheckRKNTools/issues/27), then [Watchdog MVP #26](https://github.com/Trytonottry/CheckRKNTools/issues/26). Keep Watchdog detection/reporting-only with separate SQLite history and bounded PostgreSQL reads.
5. **Recovery and production operations (P0/P1):** validate lease expiry, retry, fencing, duplicate delivery, server restart and agent-loss recovery (including [issue #7](https://github.com/Trytonottry/CheckRKNTools/issues/7)); verify clean-VM install/upgrade, independent-network operation, alerts, backup/restore and WAL/PITR/RPO/RTO.
6. **Operator portal (P1/P2):** implement [portal work #29](https://github.com/Trytonottry/CheckRKNTools/issues/29) after the methodology data contract is stable. Separate public aggregate data from privileged operator views; expose measurement quality, uncertainty and methodology version.
7. **Observation contract completion (P1):** finish typed TLS handshake metadata and verify scanner→agent→API→database→read path, including compatibility.
8. **Research foundations (P2):** audit the already implemented dataset ingestion/provenance path and close only demonstrated gaps. Do not rebuild completed ingestion work.
9. **Remaining DNS analysis (P2):** bounded multi-resolver, transport and cross-vantage comparison with raw observations and time context.
10. **Probe expansion (P2):** complete only justified TCP/TLS/HTTP and IPv4/IPv6 gaps. UDP and QUIC/HTTP3 remain separate gated increments after capability and persistence acceptance.
11. **Protocol analysis (P2):** controlled TLS/SNI/ALPN/HTTP scenarios with repeated samples and explicit controls.
12. **Controlled stream measurement (P2):** bounded transfers only against project-owned or explicitly authorized endpoints.
13. **Dataset correlation and research analytics (P2):** preserve source provenance; report sample sizes, freshness, uncertainty and methodology version.
14. **Traceroute diagnostics (P2):** rate-limited, deduplicated diagnostic jobs linked to originating observations. No automatic Nmap against discovered hops.
15. **Processing/Parquet/ML (P2, gated):** build an idempotent worker and reproducible versioned datasets. Do not train models until labels, baselines and leakage-safe evaluation are defined.
16. **Authorized service inspection (P3, gated):** opt-in only, explicit allowlist/authorization, operator confirmation and audit.
17. **Orchestration evaluation (P3, deferred):** consider K3s/Kubernetes only after application-level failover is proven and a managed container pool creates a measurable need.

Operational monitoring, security fixes, backup verification and production incident response remain continuous. They do not authorize parallel feature development.

Do not run heavy analytics in the server request path. Do not let a single anomaly create an unbounded diagnostic queue. Every automated action must be rate-limited, idempotent, observable and persisted.

## 19. Source documents and status maintenance

- `docs/AI/PROJECT-STATE.md` — bounded architectural facts and audit limitations.
- `docs/AI/IMPLEMENTATION-STATUS.md` — current implementation and acceptance matrix.
- `docs/IMPLEMENTATION_PLAN.md` — detailed near-term implementation and acceptance plan.
- This file — strategic product roadmap.

When these documents disagree with source code, current source and tests take precedence. Update the status baseline and evidence whenever implementation changes materially. Historical audit statements must remain clearly labeled as historical.


## 20. Watchdog, agent telemetry and fault tolerance

**Priority:** P0/P1. Detailed design: [reliability-and-agents.md](roadmap/reliability-and-agents.md).

The Watchdog is initially an embedded background component of `checkrkn-server`, not a new service. It reads agent/job state from PostgreSQL and writes events, incident transitions and reports to a separate SQLite database. It must not change the existing portal-facing PostgreSQL schema in the MVP.

The first increment is detection and reporting only: no automatic process restart, job mutation or agent remediation. Use bounded snapshot queries and aggregate queue statistics; do not reuse capped list methods as a complete view of the queue. SQLite uses WAL, explicit migrations and a documented backup/restore procedure.

Progress telemetry is a separate agent→server contract. It reports processed/total work, rate and last-progress time, allowing Watchdog to distinguish a slow job from a stalled one. Recovery remains the responsibility of the existing lease/retry/fencing mechanisms.

## 21. ARM performance and adaptive job sizing

**Priority:** P1. Performance sample collection and per-profile aggregation are folded into Methodology v2; there is no separate release for this stage. Detailed hardware experiment: [arm-performance.md](roadmap/arm-performance.md).

Methodology v2 records completed-job throughput by comparable hardware/workload/network profile and exposes p50/p95 summaries. This does not replace the controlled 5,000-vs-10,000-target experiment on representative hardware. That experiment must keep target set and scan parameters constant and record total throughput, p50/p95 duration, CPU, RSS, failure/retry rate, queue latency and PostgreSQL/Scheduler overhead. Do not change global defaults based on observational samples alone.

Release builds should explicitly cover the supported Linux architectures (initially amd64/arm64); 32-bit ARM is a separate compatibility decision. CI cross-compilation is not a substitute for runtime tests on representative boards.

## 22. Portal and research analytics

**Priority:** P1/P2. Detailed plan: [portal-and-analytics.md](roadmap/portal-and-analytics.md).

Expand the operator portal with system overview, queue/scheduler health, agent fleet, measurement analytics, anomaly detail and diagnostic history. Provide filters, time comparisons, pagination, exports and drill-down to source observations. Keep public aggregate endpoints separate from privileged operator views; never expose agent identifiers, hostnames, raw target data or sensitive job details through public endpoints. Show freshness, sample counts and uncertainty next to derived metrics.

## 23. Automated diagnostics, result processing and ML data

**Priority:** P2. Detailed plan: [diagnostics-and-ml.md](roadmap/diagnostics-and-ml.md).

An anomaly may enqueue a bounded traceroute diagnostic job. The diagnostic run is linked to the originating result/observation, job, agent, destination and timestamp; hop data preserves TTL, responder, RTT, response type and timeouts. Traceroute output is evidence, not proof of the location or cause of filtering. Rate limits, deduplication and authorization checks are mandatory.

A separate worker processes persisted results outside the server request path. Processing is incremental, idempotent, retryable and replayable for a selected period. Versioned Parquet datasets retain source-result references, schema/feature version, time range, transformation version, row counts, quality checks and checksums. Define the ML target/labeling protocol and prevent temporal/source leakage before training models. Model output never replaces raw observations or becomes ground truth.

## 24. Orchestration decision gate

**Priority:** P3, deferred. Detailed plan: [orchestration.md](roadmap/orchestration.md).

K3s/Kubernetes is not a prerequisite for agent failover. First prove application-level reassignment after heartbeat loss/lease expiry and recovery through the existing scheduler. Kubernetes can restart or reschedule containers on surviving nodes; it cannot repair a powered-off or disconnected physical SBC. Evaluate it only for a managed pool of container-capable nodes when measured operational benefits exceed control-plane, resource and maintenance costs.

## 25. Automated work tracking and persistence

The roadmap is maintained in this directory and linked GitHub Issues are the execution queue. Every work item must have an owner/priority, scope, dependencies, acceptance criteria and links to design/implementation evidence. Use issues for actionable tasks and milestones for coherent releases; do not duplicate already-open issues. Update this roadmap when scope or sequencing changes, and update implementation status only after source, tests and required operator acceptance have been checked. Architecture decisions with lasting consequences belong in `docs/adr/` (create only when a real decision is made).


## 26. Shared dispatch and agent enrollment

**Priority:** P0/P1. Detailed design: [dispatch-and-enrollment.md](roadmap/dispatch-and-enrollment.md). Tracking: [Issue #31](https://github.com/Trytonottry/CheckRKNTools/issues/31).

The current scheduler's per-agent fan-out can materialize large queues before actual agent capacity is known. The target direction is a shared pool of logical work items, claimed by authenticated agents only when they have an available execution slot. This retains the existing outbound pull model; it changes queue ownership and dispatch semantics.

The default is one in-flight job per agent, with a bounded configurable limit. Preserve manual pinning, capability matching, fair scheduling, backpressure, lease renewal/expiry, fencing, bounded retry, cancellation and idempotent result delivery. Separate logical work from execution attempts where the current data model permits it; verify source/schema before proposing migrations.

Client-generated UUIDs are identifiers, not credentials. Extend the existing single-use enrollment-token flow and per-agent permanent credentials established during enrollment (client-generated and stored server-side as hashes). Evaluate optional manual approval, enrollment rate limits, revocation and credential rotation. A container image does not grant trust; containerized agents use the same enrollment and identity lifecycle.

Migration must be feature-flagged and staged. Existing pinned jobs remain drainable, and legacy and shared dispatch paths must never duplicate work. Do not introduce a broker or Kubernetes without measured justification.


## 27. Methodology v2 — measurement reliability and evidence quality

**Priority:** P1, high. Detailed plan: [methodology-v2.md](roadmap/methodology-v2.md).

**Goal:** prevent network unavailability and measurement failures from being misclassified as intentional blocking, and improve reproducibility across agents and time.

The current high share of `UNREACHABLE` results (observed up to 97%) and the prevalence of TCP `TIMEOUT` require a methodology review. A timeout is an observation about a failed connection attempt; by itself it does not identify the cause. The same applies to a single agent verdict or agreement between only two agents.

Implementation order:

1. Audit existing scanner outcomes and define evidence-aware categories for `UNREACHABLE`, `TIMEOUT`, `CONNECTION_REFUSED`, `HOST_UNREACH` and `NET_UNREACH`; preserve raw OS/network errors and introduce an explicit indeterminate category.
2. Add agent connectivity controls that separately record DNS resolution, TCP connect and TLS handshake against configured public TCP/443 endpoints. Mark affected measurements as potentially unreliable when controls fail.
3. Add bounded retries for indeterminate results, with explicit attempt limits, intervals, cancellation and global/per-agent rate limits.
4. Compare overlapping target measurements across agents; report agreement and disagreement rates while accounting for vantage/network independence. Agreement is corroboration, not proof.
5. Benchmark and tune timeout, workers and throttle by hardware profile and channel quality; prevent local CPU, socket or link saturation from contaminating results.
6. Persist DNS, TCP connect, TLS handshake and TLS/SNI/DPI-related observations as separate stages, without collapsing them into one opaque verdict.
7. Update dashboard analytics to distinguish confirmed evidence, network errors and indeterminate outcomes; show measurement quality and uncertainty rather than presenting `UNREACHABLE` as a blocking percentage.
8. Version the methodology using `methodology_version` on each scan, and make comparisons across versions explicit.

**Exit criteria:** TCP timeout is never independently treated as confirmed blocking; agent connectivity failures are detectable; repeated and cross-agent measurements quantify stability; dashboard separates blocking evidence, network unavailability and indeterminate outcomes; methodology versions are persisted and documented.

**Dependencies:** agent diagnostics, source audit of current verdict classification, observation persistence and dashboard analytics.

**Engineering constraint:** deliver the smallest reliable first increment—classification plus control measurements. Add retries, cross-vantage statistics and adaptive behavior incrementally, only when supported by observed need. Do not build a complex correlation engine prematurely.

## 28. Windows Agent build and platform support

**Priority:** backlog; does not block Methodology v2 or its release.

**Goal:** provide a native Windows build of the CheckRKN Agent so Windows hosts can participate as measurement agents.

Initial scope:
- Add a Windows `amd64` cross-build to GitHub Actions and include the executable in release artifacts.
- Audit platform-specific code and dependencies; isolate Linux-only process, signal, filesystem and service-management behavior behind platform-specific implementations where required.
- Document Windows configuration paths, state/spool directories, enrollment, execution and upgrade procedures.
- Define service installation and lifecycle behavior (for example, Windows Service support) separately from the initial cross-compilation task; do not claim service support until implemented and tested.
- Keep Linux amd64/arm64 builds and behavior unchanged.

Acceptance criteria:
- CI successfully builds the Windows amd64 agent from the same tagged source as other release artifacts.
- Agent unit tests compile and run on a Windows runner where supported; platform-specific exclusions are explicit and justified.
- A Windows runtime smoke test covers configuration loading, enrollment/heartbeat, job polling, one authorized job, result delivery and graceful shutdown.
- Release notes and the supported-platform matrix distinguish cross-compilation from verified runtime support.

Do not add Windows Server support or Windows arm64 to the initial scope without a concrete requirement. This work is a separate platform-support backlog item and must not split the one-release-per-top-level-roadmap-item policy for Methodology v2.
