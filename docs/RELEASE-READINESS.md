# Release readiness — v0.2.0

**Date:** 2026-12-17
**Scope:** dataset pipeline (Stage 2), target allowlists (Stage 3 foundation),
ops documentation, release verification.

## What changed since v0.1.6

- Dataset ingestion: normalization, provenance manifest, SHA256 checksums,
  file export (`cmd/dataset-import`), pinned upstream adapters (hxehex,
  kort0881), PostgreSQL persistence (migration 007), automatic refresh with
  per-source state (migration 008), snapshot diff.
- Target allowlists: `pkg/allowlist` matcher, `scan_target_rules` (migration
  009), server-side `CreateScanJob` gate, agent-side per-job re-verification
  with hostname resolution, admin CLI `allowlist add|list|remove`,
  `GET /api/v1/agents/allowlist`.
- **Breaking change:** scan jobs are now default-deny. Every target IP and
  hostname must be covered by an active allowlist rule. Seed rules before
  creating jobs (see docs/INSTALL.md).
- Ops docs: docs/INSTALL.md, docs/UPGRADE.md, docs/BACKUP-RESTORE.md.

## Verified

| Check | Result | How |
|---|---|---|
| Unit + race tests | Pass | `go test -race ./...` on master |
| DB integration tests | Pass | `TEST_DB_URL` → real PostgreSQL 18 + TimescaleDB 2.32.3 |
| gofmt / vet / build | Clean | `gofmt -l .`, `go vet ./...`, `go build ./...` |
| E2E (server+agent+scanner) | Pass | `scripts/e2e.sh`: 2 jobs completed, metrics OK |
| Failure/recovery E2E | Pass | `scripts/e2e_resume.sh`: SIGKILL resume, server restart |
| DB upgrade v0.1.6 → v0.2.0 | Pass | v0.1.6 binary init + seed → v0.2.0 applies 005–009, data preserved |
| Backup/restore | Pass | pg_dump -Fc → fresh DB → pg_restore; counts match |
| Release archive build | CI-verified | release.yml builds+validates amd64/arm64, SHA256SUMS |

## Not yet verified (requires infrastructure)

- Clean-VM install of the actual GitHub Release archives (binaries verified
  locally; archive contents validated by CI).
- Multi-network production run behind a TLS reverse proxy (needs ≥2 agents
  on independent networks).
- Sustained-load observability/alerting validation.
- WAL/PITR backup (logical dump verified; PITR not configured).

## Known limitations

- Nmap probe: not implemented (Stage 10, gated).
- Dataset→measurement correlation (Stage 7): not implemented.
- DNS/UDP/QUIC probes: not implemented.
- TLS handshake details not yet extracted into typed observations.
- Allowlist domain rules authorize the name; resolved IPs are not
  individually checked (CDN/multi-IP names would be unusable otherwise).
  IP-literal targets are always checked directly.
- Agent hostname check resolves DNS at verification time; a name that
  changes answers between check and connect is not re-pinned (acceptable
  for current probe types which connect by name).

## Release gates status

- [x] Tests green incl. race + DB integration
- [x] E2E + failure-scenario E2E
- [x] DB upgrade from previous release
- [x] Backup/restore drill
- [x] Docs match code
- [x] CI green on release tag; GitHub Release published (5 assets)
- [x] Release artifacts verified: checksums, contents, server boots from archive on clean DB
- [ ] Clean-VM install of release archives (artifacts verified locally; VM run pending)
- [ ] Multi-vantage production validation (needs operator networks)
