# v0.2.1 release record and operator acceptance

**Release:** [v0.2.1](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.1)  
**Publication status:** Published (confirmed by the project maintainer on 2026-12-22).  
**Previous release:** [v0.2.0](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.0).

This document is now a post-release record. It must not be used as a pre-publication checklist for v0.2.1. The release tag is immutable; fixes made after publication belong to a subsequent release.

## Changes included in v0.2.1

- Distributed DNS job kind: DNS query name/type and resolver configuration; UDP/TCP transport; UDP truncation fallback to TCP; typed DNS observation; job-specific result validation; CLI and scheduler integration.
- DNS observations use the existing `ProbeResult.Observations` and `results.observations` JSONB path. No new database migration or table is required.
- DNS query names are checked through the existing target allowlist. The configured resolver is treated as measurement infrastructure, not as the queried target.
- Grafana Compose startup-race fix: automatic updates of preinstalled Grafana plugins are disabled to prevent a datasource health check from racing plugin registration.

## Release pipeline

The tag-triggered release workflow is designed to:
1. Validate the semantic version and verify that the tag commit is an ancestor of `master`.
2. Run the CI gate.
3. Build Server and Agent archives for Linux amd64 and arm64.
4. Validate ELF architecture, required binaries, configuration examples and systemd units.
5. Generate and verify `SHA256SUMS`.
6. Publish the GitHub Release with four archives and checksums.

Expected asset names:
- `checkrntools_0.2.1_server_linux_amd64.tar.gz`
- `checkrntools_0.2.1_server_linux_arm64.tar.gz`
- `checkrntools_0.2.1_agent_linux_amd64.tar.gz`
- `checkrntools_0.2.1_agent_linux_arm64.tar.gz`
- `SHA256SUMS`

Publication is confirmed by the maintainer. The exact tag commit SHA and workflow run URL should be added here when captured from GitHub; they are intentionally not guessed.

## Operator acceptance still outstanding

- [ ] Install the published v0.2.1 archives on the existing lab hosts using the installation guide.
- [ ] Verify server startup and database migrations against a backed-up existing database.
- [ ] Enroll an agent and verify heartbeat, capability reporting and polling.
- [ ] Execute a DNS job and verify the typed observation is persisted and retrievable.
- [ ] Verify TCP/TLS jobs and target allowlist enforcement.
- [ ] Exercise restart/retry behavior with server, agent and database interruptions.
- [ ] Validate operation with agents on at least two independent networks.
- [ ] Configure sustained-load monitoring and alert delivery.
- [ ] Configure WAL/PITR and complete a point-in-time restore drill.

CI validates code and automated deployment scenarios; it does not establish these operator/environment acceptance items.

## Known release metadata discrepancy

The `v0.2.1` tag's `agent/main.go` declares `agentVersion = "0.3.0"`. This value is sent as agent metadata and does not match the release tag. The published tag cannot be changed retroactively. Correct version injection in the source/build pipeline before the next release (prefer linker-injected build metadata with a development fallback), and add a release test that verifies the reported version.

## Related documents

- [Installation](INSTALL.md)
- [System requirements](SYSTEM-REQUIREMENTS.md)
- [Upgrade](UPGRADE.md)
- [Backup and restore](BACKUP-RESTORE.md)
