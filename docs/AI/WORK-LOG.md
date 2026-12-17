# Work Log — production-readiness push

## 2026-12-16 — Baseline + Stage 2/3 integration

Checked:
- origin/master was at 81c904e (PRs #15–#18 merged: typed observations, capability negotiation, README refresh).
- PR #12 (docs alignment) already closed — nothing to merge.
- No open PRs; no gh CLI / GitHub API token available (repo is public; SSH push works). PR creation not possible programmatically — branch pushed instead, merged locally to master and pushed (f841b72).

Changed (branch ai/dataset-ingest-foundation, merged to master as f841b72):
- Dataset ingestion foundation: pkg/dataset normalize/import, cmd/dataset-import, manifest+checksums.
- Migration 007: dataset_snapshots/dataset_records/dataset_import_errors; TSDBStore.ImportDatasetSnapshot (transactional, idempotent on source_id+normalized_sha256).
- Migration 008: dataset_refresh_state; server refresh loop (dataset_refresh config), per-source failure isolation.
- Registry adapters: hxehex + kort0881 pinned commits; snapshot diff via SQL EXCEPT/INTERSECT.
- Migration 009: scan_target_rules; pkg/allowlist matcher; CreateScanJob allowlist gate; agent verifyJobAllowed with DNS resolution of all answers; admin CLI allowlist add|list|remove; GET /api/v1/agents/allowlist.

Tests run (TEST_DB_URL against real PostgreSQL 18 + TimescaleDB 2.32.3):
- go test -race ./... — all packages pass on master f841b72.
- gofmt -l clean, go vet clean, go build clean.

Fixed during integration:
- Test pollution: allowlist rules and stale queued scan_jobs leaked between tests; added per-test cleanup and unique list names; purged stale rows in local test DB.

Remaining:
- Clean-install verification from release-like archives (local simulation; real VM pending).
- DB upgrade test from v0.1.6 schema/data.
- Backup/restore verification.
- docs/RELEASE-READINESS.md + ops docs (install/upgrade/backup/troubleshooting).
- Tag v0.2.0 → release workflow publishes archives.
- Production-like multi-network validation — requires operator infrastructure; document procedure.
