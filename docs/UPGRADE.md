# Upgrade

Upgrades are rolling: replace binaries, restart services; the server applies
pending migrations automatically at startup inside transactions.

## Procedure

1. **Back up the database first** (see BACKUP-RESTORE.md). Migrations are
   additive and tested, but a backup is the recovery path.
2. Stop the server: `systemctl stop checkrkn-server`.
3. Replace `checkrkn-server` with the new binary (same path/config).
4. Start the server: `systemctl start checkrkn-server`. Watch the log for
   migration errors; the server refuses to start if a migration fails.
5. Verify `curl http://127.0.0.1:8080/health` and `checkrkn-server jobs list`.
6. Upgrade agents one at a time: replace `checkrkn-agent` + `ip_checker`,
   `systemctl restart checkrkn-agent`. Old agents keep working — the job
   protocol is backward compatible; new probe kinds are gated by capability
   negotiation, so a new server never assigns a probe an old agent lacks.

## Compatibility notes

- Migration chain is linear: 001–009 as of v0.2.0. Each migration runs in a
  transaction; a failed migration aborts startup without partial state.
- `dataset_*` tables and `scan_target_rules` are new in v0.2.0; empty on
  upgrade, populated by `dataset-import` / `allowlist add`.
- After upgrading to v0.2.0, **all scan jobs require allowlist rules** —
  this is a behavior change, not a bug. Seed rules before creating jobs.

## Verified upgrade path

v0.1.6 → v0.2.0 was tested locally: schema initialized at v0.1.6
(migrations 001–004), seeded agent/scan/result/job rows, then started the
v0.2.0 binary which applied 005–009 and preserved all rows.
