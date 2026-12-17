# Release readiness — v0.2.0

**Release date:** 2026-12-17  
**Tag commit:** `9bf4b5840e91ca48b74f1a3ff64706c079aa527f`  
**Reviewed master:** `4eaaf63c34351acacb6a0f11930fb9b6989110fc`

## Release contents

GitHub Release: https://github.com/Trytonottry/CheckRKNTools/releases/tag/v0.2.0

Five assets:
- Server Linux amd64 archive
- Server Linux arm64 archive
- Agent Linux amd64 archive
- Agent Linux arm64 archive
- `SHA256SUMS`

The Server archive includes the server binary, server config example, license/readme and systemd unit. The Agent archive includes agent and scanner binaries, agent config example, license/readme and systemd unit.

## Changes since v0.1.6

- Dataset ingestion pipeline: normalization, provenance manifest, checksums, pinned upstream adapters, PostgreSQL snapshots (migration 007), automatic refresh state (migration 008), snapshot diff.
- Target allowlist: `pkg/allowlist`, `scan_target_rules` (migration 009), IP/CIDR/domain rules, deny-wins/default-deny matching, server-side job-creation enforcement, agent-side per-job re-check, CLI and API endpoint.
- Breaking behavior change: jobs are default-deny. Operators must seed allowlist rules before creating jobs.
- Typed TCP/HTTP observation persistence and agent capability negotiation.
- Reliability and E2E isolation fixes described below.

## CI issues found and fixed

1. **PostgreSQL 15 SQL compatibility:** a subquery in `FROM` lacked an alias in dataset diff SQL. Local PostgreSQL 18 did not expose the same failure; CI TimescaleDB uses PostgreSQL 15. Added the required alias.
2. **Integration-test database contamination:** DB integration tests left queued jobs in the shared test database. The E2E agent could claim those jobs instead of the intended E2E job. Added cleanup/isolation in tests and E2E scripts.
3. **Agent-side allowlist/CDN behavior:** hostname authorization no longer requires every resolved CDN IP to have an individual IP rule. The domain rule authorizes the hostname; IP literals remain checked directly.

## Verified

| Check | Result | Evidence |
|---|---|---|
| Tag CI | Pass | Release workflow completed successfully on v0.2.0 |
| Master CI | Pass | Run 50011504314 on master commit 4eaaf63 |
| Unit/race tests | Pass | Local operator run and CI |
| DB integration tests | Pass | CI TimescaleDB/PostgreSQL 15; local PostgreSQL 18 |
| E2E | Pass | `scripts/e2e.sh` |
| Recovery E2E | Pass | `scripts/e2e_resume.sh` |
| Upgrade v0.1.6 → v0.2.0 | Pass locally | Migrations 005–009 applied; seeded rows preserved |
| Logical backup/restore | Pass locally | pg_dump/pg_restore to fresh DB; row counts checked |
| Release checksums | Pass | All published assets match SHA256SUMS |
| Archive contents | Pass | Four role/architecture archives inspected |
| Packaged server clean-DB smoke test | Pass locally | Server started and applied all nine migrations; allowlist exercised |

The local clean-database smoke test is not the same as a clean-VM installation of the complete Server and Agent services.

## Not yet verified — requires operator infrastructure

- Clean-VM installation of actual GitHub Release archives, including service ownership, permissions, systemd startup and a full agent scan.
- Multi-network production run with agents on at least two independent networks behind the intended TLS reverse proxy.
- Sustained-load observability and alert delivery under controlled failures.
- WAL archiving/PITR and point-in-time restore. Only logical backup/restore was exercised.

## Known limitations

- Dataset-to-measurement correlation (Stage 7) is not implemented.
- Nmap service inspection is not implemented and remains gated.
- Forward DNS, UDP and QUIC/HTTP3 distributed probes are not implemented.
- Typed TLS handshake metadata (version, cipher, certificate and ALPN) is not yet emitted.
- Only `tcp_tls` is registered as a distributed probe kind.
- Domain allowlist rules authorize the hostname. Resolved CDN addresses are not each required to have separate IP allow rules. DNS answers are not pinned through the subsequent connection.
- Linux process-group cancellation and parent-death cleanup are implemented; the non-Linux fallback does not provide the same process-group guarantee.
- The Telegram bot uses a local scanner path and does not dispatch through remote agents.

## Release gate status

- [x] Unit/race tests and CI
- [x] DB integration tests on CI PostgreSQL 15
- [x] E2E and recovery E2E
- [x] v0.1.6 → v0.2.0 schema upgrade (local)
- [x] Logical backup/restore drill (local)
- [x] Release archives published; checksums and contents verified
- [x] Packaged server starts on clean DB; all nine migrations applied
- [ ] Clean-VM install of Server and Agent release archives
- [ ] Multi-network production validation
- [ ] Sustained-load alert validation
- [ ] WAL/PITR configuration and restore drill
