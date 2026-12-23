# Work Log — production-readiness push

## 2026-12-23 — Scalable bulk IP target lists

- Added migration 011 with immutable, versioned bulk IP lists and indexed PostgreSQL INET entries.
- Added strict streaming import using PostgreSQL COPY; IP validation is bounded-memory, duplicates are collapsed in SQL, and source SHA-256 plus provenance/count metadata are retained.
- Activation and rollback are atomic. Prior versions remain available; the global authorization lock is held only during the activation transition, not during the large import/indexed insert.
- Added CLI commands: allowlist import-ips, versions and rollback.
- Scheduler can select job_scheduler.target_list, pins the active list version and streams it into existing target/check-bounded jobs. A slot is processed once per server process to avoid rescanning millions of targets on every scheduler tick.
- Batch authorization uses indexed SQL for bulk membership and exact manual IP rules; only CIDR/domain rules are loaded into Go. Manual IP/CIDR/domain semantics remain compatible; deny wins globally across list names and sources.
- Added explicit bulk-list deactivation; retained versions remain available for rollback.
- Scheduler now filters exact-IP and CIDR-denied targets individually against the pinned active list version. A single denied address no longer discards the rest of a 10,000-target batch; a deactivated pinned version yields no targets.
- Agent protocol version is now 0.3.2. Bulk scheduling fails closed if any eligible active agent is older, missing a version or reports a development/non-semver version; this prevents legacy agents from silently rejecting bulk-only targets.
- Version history and CLI output expose source, provenance and confirmer metadata.
- Scheduler config now rejects simultaneous target_file + target_list and DNS + target_list; documented the mutually exclusive source selection.
- Moved final authorization to StartScanJob. The server validates the persisted job and starts/cancels it under a shared lock coordinated with allowlist mutations. Current agents no longer download the global allowlist; legacy endpoint remains for older agents.
- Added DB import/rollback/deny-precedence tests and scheduler batch-bound tests. Full-scale 4-million-entry acceptance/performance testing has not been run; storage, WAL, import time and batch latency still require measurement on a representative database.
- Added integration coverage for additive active lists, cross-list manual deny precedence, deactivation/reactivation, exact-IP allow+deny SQL decisions and configuration validation.
- CI is running against the implementation commits; do not treat this feature as production-accepted until the complete workflow is green and all agents are upgraded.

## 2026-12-22 — Public dashboard and CI verification

- Follow-up change: removed the three-agent minimum cohort from dashboard SQL aggregates so a single registered agent is visible. Updated DB integration coverage to assert single-agent time buckets, verdicts, providers and provider/verdict comparison. Updated both dashboard frontends and operator/public disclosure documentation.
- Single-agent aggregates are not anonymous; provider labels and sparse data can identify the measurement vantage point. Treat the endpoint as operator-facing unless this disclosure is accepted.

- Implemented the public research dashboard in the existing `checkrkn-server` process; static frontend assets are embedded in the Go binary.
- Added read-only aggregate API endpoints for overview, time series, verdict distribution, provider aggregates and provider comparison.
- Added fixed range validation, bounded query timeouts, 30-second frontend polling, browser security headers and three-distinct-agent cohort suppression.
- Added handler tests for JSON responses, privacy-field absence, range validation and embedded UI delivery.
- Added DB-backed query and small-cohort suppression tests.
- CI #216 initially failed at `gofmt` for `pkg/db/public_dashboard_test.go`; the same test also had an incorrect store cleanup order.
- Fixed formatting and changed test cleanup to `t.Cleanup(store.Close)` so fixture cleanup runs before the DB pool closes.
- Commit `f29e2c2200e63e206f1911c72043dab7c83f6a58` passed CI #217 on 2026-12-22.
- Dashboard remains unaccepted against the operator's production database and is not publicly deployed. Next: local preview against a disposable/backup DB clone, review aggregate output/privacy, inspect query plans and latency, then decide on public exposure.
- Latest published release remains v0.2.0; v0.2.1 is planned and must be tagged only from a CI-green master commit after documentation reconciliation.

# Work Log — production-readiness push

## 2026-12-17 — DNS and Grafana integration

- Merged PR #21 (distributed DNS measurements) into master at 91a489a.
- Merged PR #22 (disable Grafana preinstalled plugin auto-updates) into master at 8302745.
- The master CI run after both merges passed, including Go checks, database integration/E2E scenarios and Compose/deployment-stack validation.
- DNS executor is integrated into the agent job path; DNS observations use the existing report and JSONB persistence model. Dedicated operator DB-path acceptance remains outstanding.
- Documentation reconciliation is being prepared for current master. Latest published release remains v0.2.0; v0.2.1 is the intended next release and must pass tag CI.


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
- Migration 009: scan_target_rules; pkg/allowlist matcher; CreateScanJob allowlist gate; agent verifyJobAllowed with hostname resolution during validation; admin CLI allowlist add|list|remove; GET /api/v1/agents/allowlist. Domain rules authorize the hostname and do not require each CDN-resolved IP to have a separate IP rule.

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

## 2026-12-17 — Verification results

Done:
- e2e.sh PASS (2 jobs completed, metrics verified); e2e_resume.sh PASS (SIGKILL resume + server restart).
- DB upgrade v0.1.6→v0.2.0 PASS: migrations 005–009 applied, all seed rows preserved.
- Backup/restore PASS: pg_dump -Fc → fresh DB → pg_restore, counts match.
- Clean-install simulation PASS: packaged amd64 binaries (server+agent+ip_checker), fresh DB, auto-migrations, enroll, allowlist, job create→claim→execute→complete, verdict OK in DB.
- Release archives: all 6 binaries (server/agent/ip_checker × amd64/arm64) build; arm64 ELF aarch64 verified; tar structure + SHA256SUMS flow matches release.yml.
- Fixed: agent hostname allowlist check no longer requires each resolved IP allowlisted (CDN names); e2e scripts seed allowlist + target own agent.

Commits on master: f841b72 (merge), 0fa5ac4 (e2e/agent fixes+ops docs), db5342c (README/status/RELEASE-READINESS).

Not done (needs operator infra): clean-VM run of actual GitHub Release, multi-network production validation, sustained-load alerting.
Next: tag v0.2.0 → release workflow publishes; then Stage 7 correlation or remaining roadmap items.

## 2026-12-17 — v0.2.0 RELEASED

CI failures found and fixed:
1. pg15 incompatibility: subquery in FROM without alias (datasets.go) — CI uses timescaledb:pg15, local was pg18. Fixed in 1968916.
2. e2e flake: integration tests (pkg/db) left jobs queued in shared TEST_DB_URL DB; e2e agent claimed/rejected them, starving the scheduled job. Fixed in 9bf4b58: e2e.sh/e2e_resume.sh cancel leftover jobs after server start; allowlist tests clean up created_by='test' jobs.

Final state: master 9bf4b58, tag v0.2.0 → Release published with 5 assets (server/agent × amd64/arm64 + SHA256SUMS). CI green on tag. Release artifacts verified: checksums match, archive contents complete, server from release archive boots against clean DB (9 migrations, allowlist works).

Remaining unverified: clean-VM install of release archives, multi-network production validation behind TLS proxy, sustained-load alerting, WAL/PITR.
