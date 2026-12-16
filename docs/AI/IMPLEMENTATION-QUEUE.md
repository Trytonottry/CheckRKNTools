# Implementation queue

**Baseline:** `master` at `56a2fdb` (merge of `ai/typed-observations-persistence`).  
**Source of truth for order:** `docs/ROADMAP.md` §18 and `docs/IMPLEMENTATION_PLAN.md`.  
**Rule:** one dependency chain at a time; an item leaves the queue only with implementation + tests + doc evidence, or an explicit "Not verified" record.

## Stage 0–1 status (P0/P1)

| Item | Status | Evidence / gap |
|---|---|---|
| Typed observation persistence (`ProbeResult.Observations` → `results.observations`) | Implemented, automated tests | tcp/http emitted; tls handshake fields not yet extracted; DNS/UDP/stream/ICMP payloads model-only |
| Agent capability negotiation | Implemented | `pkg/db/agent_registry.go`, `scan_jobs.go` claim filtering; tests incl. capability-filtered claims |
| Clean-host Server/Agent install | Not verified | needs real hosts + release archives |
| DB upgrade from previous release schema | Not verified | needs representative old DB |
| Two-network sustained run via TLS proxy | Not verified | needs deployment |
| Prometheus/Grafana alert validation | Partial | metrics exist; alert firing not exercised |

## Stage 2 — Dataset ingestion and provenance

| Item | Status | Notes |
|---|---|---|
| Normalization of IP/CIDR/domain records | Done this increment | `pkg/dataset`: `NormalizeRecord`, `ParsePortList`, `IsPublicIP` |
| Deterministic import + manifest | Done this increment | `ImportSnapshot` produces `Manifest` (source id/repo/commit/path, retrieval time, declared date, license, raw + normalized SHA256, per-kind counts, duplicates, errors) |
| Malformed record tracking | Done this increment | `ImportError` list, nothing silently dropped |
| Import CLI | Done this increment | `cmd/dataset-import`: `-url` or `-file`, writes `records.tsv`, `records.json`, `errors.tsv`, `manifest.json` |
| Repeatable re-import check | Done (unit test) | `TestImportSnapshotDeterministicAndDedup` |
| DB persistence of snapshots/records | **Next** | needs schema decision (new tables vs JSONB); do NOT add speculatively — review query needs first |
| Upstream adapters (hxehex, kort0881, zapret2 catalogue) | Not started | adapters only for verified formats; pin commit SHA per snapshot |
| Change detection between snapshots | Not started | diff manifests |
| Stage 7 correlation with measurements | Blocked on Stage 2 persistence | |

## Stage 3+ — blocked / later

- Stage 3 probe expansion: DNS first; requires typed persistence (done for tcp/http) + capability negotiation (done). TLS observation extraction still open.
- Stage 10 Nmap inspection: gated P3; requires Stage 9 path diagnostics first.

## Nmap / allowlist audit result

- **No Nmap code or allowlist exists in the repo.** References are documentation-only (`docs/ROADMAP.md`, `docs/IMPLEMENTATION_PLAN.md`, README). The only "allowlist" is the Telegram admin whitelist in `bot/config.go` and the implicit public-IP check in `ParseScanTarget` (`pkg/models/jobs.go:108`). There is no target-authorization allowlist for measurements — that is Stage 3/P3 work ("Target policy and allowlists", IMPLEMENTATION_PLAN.md).

## Next task

1. **Stage 2 continuation:** decide persistence schema for dataset snapshots/records (query needs: match IP/CIDR/domain against `results.ip`, join to scans by time window), then implement migration + store methods + round-trip tests. Alternatively, if schema review shows JSONB-per-snapshot suffices for Stage 7 correlation, document that choice.
2. Add one upstream adapter for `hxehex/russia-mobile-internet-whitelist` once its current format is re-verified (last verified 2026-12-15 in `docs/MODULE_GAP_ANALYSIS.md`; re-check before coding).
