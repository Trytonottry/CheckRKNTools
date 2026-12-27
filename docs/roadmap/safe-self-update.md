# Safe self-update and recovery tooling

## Release requirement

This workstream is an explicit prerequisite to Methodology v2 release v0.4.0. It must be implemented, accepted and published as **v0.3.6** first. Do not create the v0.4.0 tag/release until v0.3.6 is published and its updater behavior is accepted. This is a required release-order exception to the usual roadmap milestone version assignment.

## Goal

Provide a repeatable, operator-invoked update command for the CheckRKNTools Server and Agent. The operator should not need to locate release assets, copy binaries, preserve credentials manually, or reconstruct rollback steps for every release.

The initial supported deployment target is Linux with systemd:
- Server: linux/amd64 and linux/arm64.
- Agent: linux/amd64 and linux/arm64.

Windows and OpenWrt remain release build targets but are not part of the first updater implementation.

## User interface

The intended interface is:

```bash
checkrkn-server --update
checkrkn-agent --update
```

The update path is a one-shot administrative operation and must exit without starting the normal API or agent runtime. It must support an explicit config override for non-standard installations:

```bash
checkrkn-server --config /etc/checkrkntools/config.yaml --update
checkrkn-agent --config /etc/checkrkntools/agent.yaml --update
```

A `--check-update` or `--version` command may be added if it materially improves operability, but do not expand the CLI without need.

## Common update transaction

1. Determine the installed component, current version, OS and architecture.
2. Query the GitHub Releases API for the latest stable (non-draft, non-prerelease) release.
3. Select only the exact supported archive for this component/platform. Never infer asset names from arbitrary user input.
4. Download the archive and `SHA256SUMS` over HTTPS with bounded size/timeouts.
5. Verify the archive checksum before extraction. Reject missing, duplicate or mismatched checksum entries.
6. Validate archive paths and expected binary set; reject path traversal, unexpected layouts and empty binaries.
7. Stage new binaries on the same filesystem as the install destination, set ownership/mode, fsync and atomically rename.
8. Preserve a timestamped copy of the previous executable(s) and update manifest.
9. Restart the managed service and verify systemd state plus the component health check.
10. On failure, restore the previous executable(s), restart the previous version and report the backup/rollback locations.
11. Retain a bounded number/age of local update backups; never delete the only known-good version.

The updater must serialize concurrent invocations with an OS-level lock. It must never update itself while the service is running from the same executable: stop the service before replacement, then start and validate it.

## Agent-specific requirements

- Preserve the configured YAML file, enrollment token file, state file, spool and scanner configuration.
- The agent state file contains the permanent agent token and agent ID. Preserve it byte-for-byte and its restrictive permissions; never re-enroll as part of an update.
- Preserve pending spool data. Do not clear, migrate or rewrite the spool during binary replacement.
- Replace both `checkrkn-agent` and `ip_checker` from the same release archive as one transaction. If either replacement or health check fails, restore both.
- Verify heartbeat/registration after restart without exposing the token in logs.
- The initial implementation should support systemd-managed Linux agents. A non-systemd/manual mode may be considered only if the existing installation model requires it.

## Server-specific requirements

- Require root or the minimum privileges needed to stop/start the service, read protected configuration and write the install/backup directories.
- Discover the actual service unit, executable path, config path, environment overrides and working directory. Support explicit config/service/path overrides; do not assume the current working directory.
- Before stopping the server, create a timestamped backup directory with restrictive permissions.
- Back up:
  - PostgreSQL/TimescaleDB database using a consistent logical backup (`pg_dump`, custom format) and global roles/privileges where applicable;
  - server configuration and environment file(s);
  - enrollment and agent credential/token material stored outside the database;
  - current server binary and relevant service unit/drop-ins;
  - a manifest with version, timestamp, DB endpoint identity (redacted), schema/migration version, file hashes and backup tool versions.
- Do not print database URLs, passwords, agent tokens or other secrets.
- Verify backup completion and integrity before installing the new binary. A failed or partial backup aborts the update.
- Run database migrations only through the normal server startup path unless a dedicated migration command is introduced with equivalent safeguards.
- Check server health endpoint and systemd active state after restart.
- Keep the pre-update database backup until a later successful backup/retention cycle; never prune the only rollback point.

### Database rollback safety

Restoring a pre-update database is not automatically safe after the new version has accepted writes. The implementation must:
- define whether migrations are backward-compatible and whether the previous binary can run against the migrated schema;
- distinguish binary rollback from database restore;
- never automatically restore a database after post-update writes unless the server was kept in a maintenance window and data-loss implications are explicit;
- if health validation fails after migrations, stop the service and provide a deterministic recovery decision with the backup path and exact restore command;
- record schema version before and after the update.

The first version should prefer backward-compatible expand/contract migrations. It must fail closed if it cannot establish a safe rollback strategy for a migration.

## Security and integrity

- Use GitHub's HTTPS release API and asset download URLs.
- Verify `SHA256SUMS` before extraction. Checksums protect against corruption; they do not independently authenticate a compromised release publisher. Artifact signing can be added later if release signing is introduced.
- Reject symlinks, absolute paths, parent traversal and unexpected archive members.
- Use restrictive permissions for backups containing tokens or database data (directory 0700, files 0600).
- Never execute downloaded scripts or shell fragments from release archives.
- Do not use shell interpolation for service names, paths or URLs.
- Do not log secrets or raw configuration.
- Keep update operations auditable: version before/after, release URL, selected asset, checksum result, backup path, service health result.

## Acceptance criteria

The complete updater implementation and acceptance must ship in tag/release **v0.3.6**. v0.4.0 remains blocked until that release is published.

- Unit tests cover release selection, platform mapping, checksum parsing/verification, archive validation, staging, atomic replacement and rollback.
- Tests prove the agent state file and spool remain unchanged across successful and failed updates.
- Server tests prove that missing/invalid DB backup aborts before binary replacement.
- Failure injection covers download failure, checksum mismatch, corrupt archive, disk-full/staging failure, service restart failure and health-check timeout.
- CI builds and tests the updater for Linux amd64/arm64.
- On a disposable Linux VM, update from the previous published release to the new release and verify:
  - server DB contents and agent credentials remain intact;
  - agent identity remains unchanged and it resumes heartbeat/job polling;
  - backup artifacts are readable and restore procedure is documented;
  - rollback restores the previous binaries and service availability.
- Update documentation with exact commands, permissions, backup layout, supported platforms and recovery steps.

## Non-goals for the first implementation

- Silent background updates or unattended auto-update.
- Updating all agents remotely from the server.
- Windows service management and OpenWrt package integration.
- Automatic database restore that can discard writes without explicit operator approval.
- Package-manager integration.
