# Backup and Restore

PostgreSQL is the single source of truth. Agents keep a local JSONL spool of
undelivered results — those are transient and safe to lose (the job lease
expires and the job is retried), but backing them up avoids re-scans.

## What to back up

| Data | Where | Priority |
|---|---|---|
| All scan data, agents, jobs, datasets, allowlist | PostgreSQL DB | Required |
| Server `config.yaml` | server host | Required |
| Agent `state.json` (agent token) + `enrollment.token` | agent hosts | Required — losing it means re-enrollment |
| Agent spool dir | agent hosts | Optional |

## PostgreSQL backup

Logical dump (simple, portable):

    pg_dump -Fc checkrkn > checkrkn-$(date +%F).dump

For continuous protection use WAL archiving / PITR if the deployment needs
it — TimescaleDB supports standard PostgreSQL backup methods.

## Restore (verified procedure)

1. Create a fresh database:

       createdb checkrkn_restore
       psql checkrkn_restore -c 'CREATE EXTENSION timescaledb'

2. Restore:

       pg_restore -d checkrkn_restore checkrkn-YYYY-MM-DD.dump

   `pg_restore` may print a few foreign-key ordering warnings — constraints
   are recreated at the end; verify with the checks below rather than
   treating warnings as failure.

3. Verify integrity:

       psql checkrkn_restore -c "SELECT COUNT(*) FROM scans"
       psql checkrkn_restore -c "SELECT COUNT(*) FROM results"
       psql checkrkn_restore -c "SELECT COUNT(*) FROM scan_jobs"
       psql checkrkn_restore -c "SELECT version FROM app_schema_migrations ORDER BY version"
       psql checkrkn_restore -c "SELECT COUNT(*) FROM agents"

   Row counts must match the source; all 9 migration versions must be
   present (v0.2.0).

4. Point `database.url` at the restored DB (or rename databases) and restart
   the server.

## Agent state

Agent credentials live in `state.json` (mode 0600). Back it up with the
host or accept re-enrollment: revoke the old agent
(`checkrkn-server agents revoke --id <uuid>`), create a new enrollment
token, and restart the agent.

## RPO/RTO expectations

- Logical dump taken nightly → RPO ≤ 24h, RTO ≈ minutes (restore + restart).
- WAL/PITR → RPO ≈ minutes; requires archive configuration not included in
  the default deployment.
