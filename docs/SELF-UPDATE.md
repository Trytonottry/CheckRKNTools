# Self-update and recovery

Linux amd64/arm64 systemd deployments only. Run as root. **Bootstrap note:** releases before v0.3.6 do not contain the updater. Install v0.3.6 once using the normal release installation procedure; subsequent updates can be run with these flags.

## Commands

Server:

```bash
sudo /opt/CheckRKNTools/checkrkn-server --config /etc/checkrkntools/config.yaml --update
```

Agent:

```bash
sudo /usr/local/bin/checkrkn-agent --config /etc/checkrkntools-agent/agent.yaml --update
```

Use `--version` to print the embedded release version. The updater selects the latest stable GitHub Release, verifies the exact archive against `SHA256SUMS`, validates archive members, stages binaries beside their destinations, and updates the systemd service. Agent update replaces `checkrkn-agent` and `ip_checker` together without rewriting the state file or spool.

## Backups

Backups are stored under `/var/backups/checkrkntools/update-<component>-<timestamp>-*` with restrictive permissions. After a successful update, the updater retains the three newest backup directories for that component; failed-update backups are left in place until a later successful update applies retention.

- Server: PostgreSQL/TimescaleDB custom-format dump, global-role export when permitted, config, captured systemd unit/drop-ins and referenced `EnvironmentFile` contents, and previous executable. The manifest records file hashes, the release archive checksum, database endpoint identity (without credentials), and the latest recorded application migration.
- Agent: config, state/enrollment token files, captured unit/drop-ins, and previous executables. The live spool is left untouched.

A failed server database dump aborts before stopping the service or replacing binaries. After replacement, the updater checks systemd activation; the server also requires `GET /health`, and the agent requires a successful heartbeat in the journal.

## Recovery

On replacement or health-check failure, the updater restores the previous binaries and attempts to restart the previous service. The backup path is printed.

Database restore is deliberately not automatic. The dump is a consistent snapshot from the time `pg_dump` ran; writes after that snapshot are not included. Do not restore it merely because binary rollback occurred. Stop the server, assess subsequent writes, and make an explicit restore decision. Review `database-globals.sql` separately if it exists; the manifest records when global roles could not be exported.

Example (review the target before running):

```bash
pg_restore --clean --if-exists --no-owner --dbname='postgres://USER@HOST:PORT/DB' /var/backups/checkrkntools/<backup>/database.dump
```

## Limitations

- Requires root, systemd, GitHub connectivity, and a writable backup directory; Server requires `pg_dump`, Agent requires `journalctl`.
- Windows and OpenWrt builds are not supported by this updater.
- SHA256SUMS detects corruption but is not a publisher signature.
- The updater does not run schema migrations; normal server startup does.
