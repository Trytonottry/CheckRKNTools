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
   then run `systemctl restart checkrkn-agent`. Before enabling
   `job_scheduler.target_list`, ensure every scheduled agent runs a build
   that acknowledges job start through `POST /api/v1/agents/jobs/{id}/start`.
   Agents must report version 0.3.2 or newer before bulk target scheduling is
   enabled. The scheduler rejects a bulk scheduling pass if any eligible
   active agent reports an older, missing or unrecognized version. Older
   agents still depend on the legacy manual-rules endpoint and cannot see
   bulk IP-list entries.

## Compatibility notes

- The migration chain is linear through 011. Migrations run transactionally;
  a failed migration aborts startup without partial schema changes.
- Migration 011 adds versioned bulk exact-IP lists. Existing manual
  `scan_target_rules` remain intact; bulk imports do not rewrite them.
- Back up PostgreSQL/TimescaleDB before applying migration 011. Large bulk
  imports are separate operator actions after the server upgrade.
- After upgrading to v0.2.0, **all scan jobs require allowlist rules** —
  this is a behavior change, not a bug. Seed rules before creating jobs.

## Verified upgrade path

v0.1.6 → v0.2.0 was tested locally: schema initialized at v0.1.6
(migrations 001–004), seeded agent/scan/result/job rows, then started the
v0.2.0 binary which applied 005–009 and preserved all rows.
