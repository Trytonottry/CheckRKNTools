# Changelog

All notable changes to CheckRKNTools are documented in this file.

The changelog is curated from the Git commit history and release verification. Release sections describe changes included in the corresponding tagged source revision; unreleased changes are listed separately. v0.2.0 release and validation details are recorded in `docs/RELEASE-READINESS.md`.

## [Unreleased]

Node.js public website and Dashboard gateway integration; public research dashboard; distributed DNS measurements; operator acceptance and v0.2.1 release preparation.

## [0.2.1] - Unreleased

### Added
- Unified the existing project website and public Dashboard under a Node.js HTTP service; copied the previous GitHub Pages site into the main repository and exposed the dashboard at `/dashboard/`.
- Added a same-origin gateway that proxies only the five public Dashboard API endpoints to the Go server; Node.js has no database connection or access to agent/admin API routes.
- Added Node.js built-in test coverage, CI execution, a systemd unit and deployment documentation.
- Embedded read-only public research dashboard served by `checkrkn-server`, with overview, time series, verdict distribution, provider aggregates and provider comparison.
- Aggregate dashboard API with fixed time ranges, 30-second frontend polling, browser security headers and small-cohort suppression based on three distinct agents.
- Distributed DNS jobs with explicit query name/type and resolver, UDP/TCP transport, TCP fallback for truncated UDP responses, typed DNS observations, result validation, CLI and scheduler integration.

### Fixed
- Disabled automatic updates of Grafana preinstalled plugins in Compose to prevent datasource readiness checks racing plugin registration.

### Notes
- DNS observations use the existing result JSONB persistence envelope; no new database migration was introduced.
- DNS query names are checked by the target allowlist. The configured resolver is treated as measurement infrastructure.
- Dashboard aggregates do not expose agent identifiers, hostnames, source/target IPs, raw observations, job specifications or credentials. A three-agent threshold reduces small-cohort disclosure but is not a formal anonymity guarantee.
- Dashboard and Node.js website are implemented in master; the Node.js tests pass in CI, but the complete CI pipeline and operator acceptance against the production database are still pending. The site has not been deployed publicly.
- v0.2.1 is not published until the release tag workflow succeeds.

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
