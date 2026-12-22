# Release readiness — v0.2.1

**Code baseline:** master at f29e2c2200e63e206f1911c72043dab7c83f6a58 (2026-12-22). Documentation reconciliation committed through 680120f6d16158f153cce76b4a3cee960c6e9d59.  
**Previous published release:** https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.0  
**Intended next tag:** v0.2.1.

This document tracks the v0.2.1 release gate. After publication, record the final tag commit, workflow run and published asset list. Do not treat a planned version as published.

## Changes intended for v0.2.1

- Embedded public research dashboard: read-only aggregate overview, time series, verdicts, provider aggregates and provider comparison; fixed ranges, 30-second polling, browser security headers and three-distinct-agent suppression. Operator DB acceptance and public deployment remain outstanding.
- Distributed DNS job kind: DNS query name/type and resolver configuration; UDP/TCP transport; UDP truncation fallback to TCP; typed DNS observation; job-specific result validation; CLI and scheduler integration.
- DNS observations use the existing ProbeResult.Observations and results.observations JSONB path. No new database migration or table is required.
- DNS query names are checked through the existing target allowlist. The configured resolver is treated as measurement infrastructure, not as the queried target.
- Grafana Compose startup-race fix: automatic updates of preinstalled Grafana plugins are disabled to prevent a datasource health check from racing plugin registration.

## Build and publication

The release workflow is tag-triggered and performs:
1. Semver tag validation and verifies the tag commit is an ancestor of origin/master.
2. Full CI gate.
3. Builds Server and Agent archives for Linux amd64 and arm64.
4. Validates ELF architecture, required binaries, config examples and systemd units.
5. Generates and verifies SHA256SUMS.
6. Publishes the GitHub Release with four archives and SHA256SUMS.

Expected assets:
- checkrntools_0.2.1_server_linux_amd64.tar.gz
- checkrntools_0.2.1_server_linux_arm64.tar.gz
- checkrntools_0.2.1_agent_linux_amd64.tar.gz
- checkrntools_0.2.1_agent_linux_arm64.tar.gz
- SHA256SUMS

## Current verification evidence

- PR #21 (DNS measurements) merged into master.
- PR #22 (Grafana plugin startup race) merged into master.
- The master CI run after these merges passed, including Go checks, database integration/E2E scenarios and Compose deployment-stack validation.
- The published v0.2.0 assets predate the DNS and Grafana changes and must not be used as evidence for v0.2.1 contents.

## Operator acceptance still outstanding

- Public dashboard: preview against a disposable/backup copy of the operator database; verify real aggregate output, sparse/empty states, privacy fields and query latency. Public deployment remains blocked on this acceptance plus TLS/rate limiting.
- Dedicated DNS acceptance on a real PostgreSQL database: create job, execute via agent, persist and retrieve typed DNS observation; test UDP, forced TCP, allowlist behavior and failure classification.
- Clean-VM installation of the actual v0.2.1 archives.
- Multi-network operation with at least two agents on independent networks behind the intended TLS reverse proxy.
- Sustained-load monitoring and alert delivery.
- WAL/PITR configuration and point-in-time restore drill.

CI validates code and deployment-stack behavior; it does not establish these operator/environment acceptance items.

## Release checklist

- [x] PR #21 DNS changes merged to master.
- [x] PR #22 Grafana startup fix merged to master.
- [x] Current master CI passed after both merges.
- [x] Documentation reconciliation committed to master.
- [ ] v0.2.1 tag created on the CI-green master commit.
- [ ] Tag-triggered release workflow passed.
- [ ] Four role/architecture archives and SHA256SUMS published and verified.
- [ ] Clean-VM installation and lab acceptance recorded.
