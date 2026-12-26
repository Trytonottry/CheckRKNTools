# Changelog

All notable changes to CheckRKNTools are documented in this file.

The changelog is curated from the Git commit history and release verification. Release sections describe changes included in the corresponding tagged source revision; unreleased changes are listed separately. v0.2.0 release and validation details are recorded in `docs/RELEASE-READINESS.md`.

## [Unreleased]

### Added
- Completed Methodology v2 as one roadmap workstream: evidence-aware TCP/DNS/TLS failure classification, independent connectivity controls, bounded retries, cross-agent comparison, conservative adaptive parameters, methodology-aware dashboard analytics and explicit uncertainty handling.
- Added versioned per-job performance samples for completed TCP/TLS scans, grouped by comparable OS/architecture, CPU, workload, effective settings, provider and ASN profiles.
- Added `checkrkn-server analyze performance` to report reliable methodology-v2 profile sample counts, distinct agents and p50/p95 targets per second. Samples require healthy control measurements; fewer than five samples are labeled as insufficient for a stable baseline.

### Fixed
- Persisted `observed_at` and `methodology_version` for distributed DNS observations, matching the TCP/TLS result contract.
- Added `config_schema`, `methodology_version`, probe kind and job kind to every agent job report's `run_config`.

### Notes
- Performance telemetry is observational. It does not by itself establish the optimal batch size or automatically increase workload. Controlled 5,000-vs-10,000-target experiments still require the same target set/profile and operator-side CPU, RSS, queue and database measurements.

## [0.3.5] - 2026-12-26

### Build and release
- Published validated Windows amd64 Agent ZIP and generic OpenWrt Linux Agent archives for x86-64, aarch64, armv7, mipsel-24kc and mips-24kc.
- Attached Linux Server/Agent amd64 and arm64 archives, Windows/OpenWrt archives and a combined SHA256SUMS file to the GitHub Release.
- Added archive-content, PE/ELF architecture and checksum validation before publication. OpenWrt artifacts are generic Go Linux binaries, not .ipk packages.

## [0.3.4] - 2026-12-25

### Added
- Added the initial Methodology v2 measurement-reliability components: structured TCP, DNS and TLS failure observations; independent DNS/TCP/TLS connectivity controls; bounded retries; cross-agent comparison; conservative adaptive scan parameters; and methodology-quality analytics. The complete Methodology v2 workstream, including version-contract completion and performance profiling, is recorded under Unreleased for its single milestone release.
- Added persisted methodology versioning and explicit uncertainty handling so network failures are not treated as proof of blocking.
- Added Windows amd64 and OpenWrt cross-build jobs to CI, covering x86-64, aarch64, armv7, mipsel-24kc and mips-24kc targets.
- Added versioned bulk exact-IP target lists with streaming PostgreSQL COPY import, strict validation, duplicate accounting, SHA-256 provenance, atomic activation and rollback.
- Added scheduler support for streaming an active bulk list into bounded scan jobs without loading the full list into Go memory.
- Added bulk-list deactivation while retaining versions for rollback, per-target deny filtering, and source/provenance/confirmer metadata in version history.
- Bumped the agent protocol version to 0.3.2 and made bulk scheduling fail closed when an eligible agent has an older or unrecognized protocol version.

### Changed
- Moved final job authorization to the server-side start transition; agents no longer download the global allowlist. Manual deny rules continue to override bulk IP allows.
- Changed authorization to query exact manual IP rules and bulk membership through indexed SQL; only CIDR and domain rules are loaded into Go.
- Made `job_scheduler.target_list` and `target_file` mutually exclusive and rejected bulk target lists for DNS schedules.
- Updated dashboard analytics to distinguish confirmed evidence, network errors and indeterminate outcomes, and to expose measurement quality and uncertainty.

### Build and platform notes
- CI cross-compiles the Windows amd64 agent and OpenWrt Linux binaries for x86-64, aarch64, armv7, mipsel-24kc and mips-24kc. These cross-builds do not by themselves establish runtime or Windows Service support.
- The release workflow publishes validated Linux amd64 and arm64 Server and Agent archives with SHA-256 checksums. Windows/OpenWrt binaries are CI artifacts, not attached to this release.

## [0.3.1] - 2026-12-23

### Added
- Added public Telegram bot entry points to the project portal, linking directly to [@mokerknbot](https://t.me/mokerknbot).
- Added operational documentation for deploying the existing Telegram bot as a systemd service alongside the Control Plane, including database access and optional outbound proxy configuration.

### Changed
- Clarified in the English and Russian READMEs that Telegram self-service enrollment is available to any user in a private chat, while administrative scanner commands remain restricted to configured Telegram admins.
- Updated portal copy to describe `/connect`, `/agents` and `/agent-revoke` instead of implying that the bot is admin-only.
- Corrected strict YAML configuration formatting in `bot/config.go` so the source passes `gofmt`.

### Operations
- Documented the production deployment boundary: the bot is a separately built process, uses the shared application configuration and existing TimescaleDB, and can receive proxy settings through a systemd drop-in.

## [0.3.0] - 2026-12-23

### Added
- Added an embedded, read-only public research dashboard served by the existing Go Control Plane, with overview counters, measurement activity, anomaly rates, verdict distribution, provider aggregates and cross-agent comparisons.
- Added dashboard analytics filters for date range, provider and aggregation interval, including temporal activity analysis and provider-level anomaly statistics.
- Added plain-language Russian and English dashboard labels, chart explanations, readable axes, tooltips and a methodology disclaimer distinguishing heuristic anomalies from confirmed blocking.
- Added Telegram self-service agent onboarding: private-chat commands `/connect`, `/agents` and `/agent-revoke`.
- Added one-time, expiring enrollment tokens, Telegram-account ownership of enrolled agents, a limit on pending/active enrollments and owner-scoped agent listing/revocation.
- Added database migration `010_agent_ownership.sql` for agent ownership and enrollment-token metadata.
- Added a Linux agent installer for systemd-based amd64 and arm64 hosts. It downloads the latest published agent archive, verifies SHA-256, creates a restricted service account and requests the enrollment token through hidden input.
- Added agent onboarding and public-dashboard documentation, system requirements, web deployment instructions and contributor guidance.

### Changed
- Expanded the English and Russian project READMEs to describe the current distributed architecture, dashboard, agent onboarding, security boundaries and operational workflows.
- Improved dashboard analytics presentation and weighted anomaly-rate calculations.
- Updated the Telegram bot help and onboarding flow for self-service agent management.

### Security and operations
- Enrollment tokens are stored as SHA-256 hashes, expire after 30 minutes and are redeemable only once.
- Agent ownership operations are scoped to the Telegram account that enrolled the agent.
- The installer verifies published archive checksums and avoids placing the enrollment token in command-line arguments.
- Public dashboard responses expose aggregate data rather than agent credentials, identifiers or raw measurement records; operators must still review disclosure risk for sparse provider cohorts.
- Existing agents registered before ownership migration have no Telegram owner assigned automatically. They remain registered, but will not appear in an account-scoped `/agents` listing until ownership is established through a supported flow.

### Database and upgrade notes
- Server startup applies pending database migrations, including migration 010. Back up PostgreSQL/TimescaleDB before upgrading.
- The release workflow builds separate Server and Agent archives for Linux amd64 and arm64 and publishes SHA-256 checksums after CI and archive validation.
- The Server archive contains `checkrkn-server`, its configuration example and systemd unit. The Agent archive contains `checkrkn-agent`, `ip_checker`, its configuration example and systemd unit. The Telegram bot is built/deployed separately; it is not included in the Server archive.
- Agent rollout must be based on the actual agent/API compatibility review. Do not assume that installing the new server automatically updates already deployed agents.
## [0.2.1] - 2026-12-22

### Added
- Distributed DNS jobs with explicit query name/type and resolver, UDP/TCP transport, TCP fallback for truncated UDP responses, typed DNS observations, result validation, CLI and scheduler integration.

### Fixed
- Disabled automatic updates of Grafana preinstalled plugins in Compose to prevent datasource readiness checks racing plugin registration.

### Notes
- DNS observations use the existing result JSONB persistence envelope; no new database migration was introduced.
- DNS query names are checked by the target allowlist. The configured resolver is treated as measurement infrastructure.
- Published release: [v0.2.1](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.1).

## [0.2.0] - 2026-12-17

### Added
- Added provenance-preserving dataset ingestion with pinned upstream adapters, PostgreSQL snapshot persistence, automatic refresh state and snapshot diff.
- Added default-deny target allowlists for IP, CIDR and domain rules, with deny precedence, server-side job-creation enforcement, agent-side per-job revalidation and administrative CLI commands.
- Added typed TCP/HTTP observation persistence and agent capability negotiation; `tcp_tls` remains the only registered distributed probe kind.

### Fixed
- Fixed PostgreSQL 15 compatibility in dataset diff SQL by aliasing the derived table used by the `EXCEPT` query.
- Isolated integration-test database state from E2E jobs by cleaning up queued test jobs and adding E2E-side cleanup.
- Adjusted agent-side hostname authorization so an allowed domain does not require separate allowlist entries for every resolved CDN address.

### Build and release
- Published Server and Agent archives for Linux amd64 and arm64, plus `SHA256SUMS`.
- Gated release publication on successful CI and validated archive contents and checksums.


### Documentation
- Aligned the README, distributed-job guide, architecture audit, observation notes, and implementation plan with the current process-supervision and observation-persistence boundaries.
- Updated the agent deployment guide, architecture audit, module gap analysis, and implementation plan to reflect the current server/agent implementation.
- Reworked the Russian README to match the English guide and use read-only Go build/test commands instead of Makefile targets that run `go mod tidy`.

### Reliability
- Added database-backed scan-job tests for idempotent completion, expired-lease reassignment and stale-attempt fencing, exhausted attempts, revoked-agent rejection, and retry after a cancelled database request.
- Added `ScanJobSpec.kind`, strict run-configuration validation and persistence in `scans.run_config`, typed observation model validation, additional network/local error classifications, and graceful scanner handling of SIGINT/SIGTERM.
- Added Linux scanner process-group cancellation and a parent-death signal so the scanner cannot outlive an abruptly terminated agent; expanded the recovery E2E scenario to verify this behavior.

### Build and release
- Added the server and agent systemd units and role-specific configuration templates to their respective release archives.
- Extended release validation to require the deployment files in the extracted archives.

- Added an English project README and preserved the Russian documentation as `README.ru.md`.
- Added contributor guidelines in `CONTRIBUTING.md`.
- Corrected the documented `gofmt` command to target changed files.

## [0.1.6] - 2026-12-15

### Build and release
- Split release packages into separate Server and Agent archives for Linux amd64 and arm64.
- Added archive-content and binary-architecture validation before publication.
- Published SHA-256 checksums for all release archives.

## [0.1.4] - 2026-12-15

### Build and release
- Fixed the release archive output path so generated archives are placed in the expected `dist/` directory.

> Tags `v0.1.4` and `v0.1.5` point to the same source commit. Version `v0.1.5` did not introduce additional source changes.

## [0.1.3] - 2026-12-15

### Build
- Renamed `LICENSE.md` to `LICENSE` to match the release packaging workflow.

## [0.1.2] - 2026-12-15

### Added
- Introduced the distributed Control Plane and Agent workflow: agent enrollment, heartbeat, job polling, execution, and result delivery.
- Added per-agent manual jobs and replicated job assignment so each active agent can independently measure the full target set.
- Added a JSONL scanner journal and agent-side resume/redelivery after interruptions.
- Added raw measurement observations, measurement timestamps, methodology versioning, and database migration 004.
- Added verdict classification, controlled throughput measurements, vantage-point comparison, Prometheus metrics, Grafana dashboards, and Telegram bot reporting.
- Added dataset export and a model-training workflow.

### Reliability and security
- Added end-to-end coverage for the server/agent workflow and failure-recovery scenarios.
- Added scheduler validation and handling for stale or offline agents.
- Improved TLS failure reporting and preservation of scanner observations.
- Prevented bot transport errors from exposing the Telegram token.
- Moved bot checks to background execution and persisted their results.
- Rejected non-public IP targets in the bot workflow.
- Added quarantine handling for results permanently rejected by the server.
- Corrected throttling classification for fast and unreachable targets.
- Restored TLS probe helpers.

### CI
- Added GitHub Actions CI for formatting, vetting, race-enabled tests, builds, database-backed integration tests, Compose validation, bot image builds, model-training smoke tests, and end-to-end tests.
- Added a release workflow that gates publication on CI, validates release archives, and publishes checksums and binaries.

---

## Commit references

- Unreleased documentation: [546c780](https://github.com/Trytonottry/CheckRKNTools/commit/546c78048029da787c42a188d8573ec7a0823c61), [dfb1b26](https://github.com/Trytonottry/CheckRKNTools/commit/dfb1b26427e338aed9d4929da2618d0279c963fa), [1f53ae1](https://github.com/Trytonottry/CheckRKNTools/commit/1f53ae1d705d97f166d07103459bdbfdd883c7ef)
- v0.1.6 packaging: [361fec9](https://github.com/Trytonottry/CheckRKNTools/commit/361fec926e5553d9d7b6b14ab4c3d0ef2c7cedee)
- v0.1.4 packaging fix: [f1da1f7](https://github.com/Trytonottry/CheckRKNTools/commit/f1da1f723f54c9bf44d2b8ba36f46fe09042aaa5)
- v0.1.3 license path: [69ac06d](https://github.com/Trytonottry/CheckRKNTools/commit/69ac06dc72fbe77449a03e774c70d3bdd7988ac9)
- v0.1.2 core implementation and CI: [9a48831](https://github.com/Trytonottry/CheckRKNTools/commit/9a4883179f276788ad1ea226e996a15808a8b817), [9303ce9](https://github.com/Trytonottry/CheckRKNTools/commit/9303ce91b64c86bdd753f20e62b211e871644abe), [6e44d7f](https://github.com/Trytonottry/CheckRKNTools/commit/6e44d7f78043ba2f5a0dae2266ca6b9949e52ccc), [ed49db3](https://github.com/Trytonottry/CheckRKNTools/commit/ed49db39dfe0d0c21e0228ecf63a85c1ef2f8fea), [00bcb2a](https://github.com/Trytonottry/CheckRKNTools/commit/00bcb2abb2e3188bc732e31b75e44cce6dbe5528)
