# CheckRKNTools v0.3.0 release readiness

**Target version:** `v0.3.0`  
**Source branch:** `master`  
**Release status:** Candidate documentation prepared; tag and GitHub publication are pending.  
**Previous release:** [v0.2.1](https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.1).

This document tracks the v0.3.0 release candidate. Do not treat a successful CI run as proof of production acceptance. Record the final tag commit, workflow run and operator verification after publication.

## Scope

- Public aggregate research dashboard, served by the existing Go Control Plane.
- Dashboard temporal analytics, provider filters, verdict distribution and cross-agent comparison.
- Telegram self-service agent enrollment and ownership commands: `/connect`, `/agents`, `/agent-revoke`.
- One-time enrollment tokens with expiration and single-use redemption.
- Database migration `010_agent_ownership.sql`.
- Linux systemd agent installer for amd64 and arm64, including SHA-256 verification.
- English and Russian README updates and new operational documentation.

See [CHANGELOG.md](../CHANGELOG.md) for the release change summary.

## Release pipeline

The tag-triggered GitHub Actions workflow is configured to:

1. Validate semantic version syntax and require the tagged commit to be reachable from `master`.
2. Run the full CI workflow.
3. Build separate Server and Agent archives for Linux amd64 and arm64.
4. Validate archive contents and ELF architectures.
5. Generate and verify `SHA256SUMS`.
6. Publish the four archives and checksums as a GitHub Release.

Expected assets:

- `checkrntools_0.3.0_server_linux_amd64.tar.gz`
- `checkrntools_0.3.0_server_linux_arm64.tar.gz`
- `checkrntools_0.3.0_agent_linux_amd64.tar.gz`
- `checkrntools_0.3.0_agent_linux_arm64.tar.gz`
- `SHA256SUMS`

**Packaging boundary:** the Server archive contains `checkrkn-server`, server configuration example and systemd unit. The Agent archive contains `checkrkn-agent`, `ip_checker`, agent configuration example and systemd unit. The Telegram bot binary is not included in either archive and must be built and deployed separately.

## Historical pre-publication checklist

- [ ] Documentation changes merged into `master`.
- [ ] Full CI is green on the exact commit to be tagged.
- [ ] Review the final `v0.2.1..master` diff and confirm no intended feature commits are missing.
- [ ] Create and push annotated tag `v0.3.0` pointing to the verified `master` commit.
- [ ] Confirm the release workflow succeeds.
- [x] Confirm all four archives and `SHA256SUMS` are attached to the GitHub Release.
- [ ] Download the Linux amd64 Server archive and verify its checksum and contents.
- [x] Build and deploy the Telegram bot separately from the Server archive.

## Production upgrade procedure

1. Record the currently deployed server, bot and agent versions.
2. Take a consistent PostgreSQL/TimescaleDB backup and verify that the backup is readable. Keep the existing configuration and systemd unit files.
3. Download the matching Server archive and verify it using `sha256sum --check SHA256SUMS`.
4. Stop the server service, replace the server binary, and start it again. Do not overwrite the production configuration with the example file.
5. Server startup applies pending database migrations. Confirm migration 010 completed successfully in logs and that the server remains healthy.
6. Build/deploy the bot separately, preserving its existing configuration and Telegram credentials. Restart it and verify `/start`, `/help` and the self-service commands in a private chat.
7. Verify the dashboard, public API, agent polling, job execution and result delivery.
8. Enroll a disposable test agent through `/connect`; confirm it appears in `/agents`, then test revocation.
9. Verify existing agents continue to poll and submit results. The `v0.2.1..master` file comparison shows no changes under `agent/`, in the scanner entry point, or in the agent's shared model/allowlist code. Existing v0.2.1 agents therefore do not need a binary update for this release; keep them running and verify compatibility after the server upgrade. The new installer is for newly enrolled agents.

## Database and ownership considerations

- Migration 010 adds Telegram ownership metadata to agents and enrollment tokens.
- Existing agent rows are not automatically assigned to a Telegram account. A pre-existing agent with a null owner remains registered, but it will not appear in an account-scoped `/agents` response and cannot be revoked through that owner's command until ownership is established.
- Do not delete and re-enroll a working production agent merely to make it appear in the bot. First establish a supported ownership-transfer/recovery procedure or leave it under operator-managed administration.
- Back up the database before applying migrations. Test restore capability, not only backup creation.

## Post-deployment acceptance

- [ ] Server health endpoint returns success.
- [ ] Migration 010 is applied and schema is correct.
- [ ] Dashboard loads over HTTPS and its API returns expected aggregate data.
- [ ] Public API does not expose agent identifiers, hostnames, raw target addresses, raw observations or credentials.
- [ ] Existing agents heartbeat, poll jobs and submit results.
- [ ] Bot responds and can issue an enrollment token.
- [ ] A new test agent installs, enrolls, appears in `/agents`, receives a job and can be revoked.
- [ ] Agent behavior is verified on both amd64 and arm64 where available.
- [ ] Logs, metrics, backup and rollback procedures are checked.

## Rollback

If the new server fails after migration:

1. Stop the new server and bot.
2. Preserve logs and the failed database state for diagnosis.
3. Restore the database from the pre-upgrade backup if migration or application behavior requires it.
4. Restore the previous server and bot binaries/configuration.
5. Start services and verify health, existing agent polling and result delivery.

Do not assume that rolling back only the binary is sufficient after a schema migration.

## Release record

Fill these fields after publication:

- Tag commit SHA: pending.
- GitHub Actions release workflow URL: pending.
- GitHub Release URL: pending.
- Production deployment timestamp: pending.
- Database backup reference: record in the operator's secure runbook, not in this public document.
- Operator acceptance: pending.
