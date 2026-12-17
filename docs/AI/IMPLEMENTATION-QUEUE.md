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
| Dataset import + persistence | Done | `pkg/dataset` + migration 007 + `TSDBStore.ImportDatasetSnapshot` + `cmd/dataset-import -db`; schema rationale in `docs/AI/DATASET-PERSISTENCE.md` |
| Dataset adapters (hxehex, kort0881) | Done | `pkg/dataset/registry.go` VerifiedSources with pinned commits + per-file Transform; `FetchSourceFile`; `dataset-import -preset/-path-in-repo/-all-files` |
| Upstream adapters (zapret2 catalogue etc.) | Not started | add sources only after format + license verification |
| Automatic refresh scheduler | Done | migration 008 `dataset_refresh_state`; `server/dataset_refresh.go` tick loop honoring `next_run_at`; `dataset_refresh` config block; per-source failure isolation; integration test with stubbed fetcher |
| Snapshot diff/change detection | Done | `DiffDatasetSnapshots` + `ListDatasetDiffValues` (SQL EXCEPT/INTERSECT, paginated); integration test covers added/removed/unchanged, empty snapshot, self-diff, missing snapshot |
| Stage 7 correlation with measurements | Blocked on adapters+diff | records correlation-ready; CIDR containment deferred |

## Stage 3 — target allowlists / Nmap authorization

- [ ] Allowlist schema and matching engine — Done: `pkg/allowlist` (ip/cidr/domain rules, canonicalization defeats IPv4-mapped-IPv6 bypass, deny-wins, default-deny) + migration 009 `scan_target_rules` + `TSDBStore` CRUD
- [ ] Server-side enforcement — Done: `CreateScanJob` rejects any spec whose targets/hostnames aren't covered (`CheckScanJobAllowed`); admin CLI `allowlist add|list|remove`; agent endpoint `GET /api/v1/agents/allowlist`
- [ ] Agent-side re-check — Done: `verifyJobAllowed` fetches active rules per job, checks targets + resolves every hostname and requires ALL resolved IPs allowed (DNS-rebinding protection)
- [ ] Integration tests — Done: unit (matcher bypass/case/subdomain), DB (CRUD, deny-beats-allow, domain fields, empty-deny), agent (httptest allowlist endpoint, resolved-IP check)
- [ ] Nmap probe kind — Not started; requires allowlist + capability negotiation first
- [ ] Measurement-target allowlist distinct from research datasets — enforced by design (separate table, never auto-populated from datasets)

- Stage 3 probe expansion: DNS first; requires typed persistence (done for tcp/http) + capability negotiation (done). TLS observation extraction still open.
- Stage 10 Nmap inspection: gated P3; requires Stage 9 path diagnostics first.

## Nmap / allowlist audit result

- **No Nmap code or allowlist exists in the repo.** References are documentation-only (`docs/ROADMAP.md`, `docs/IMPLEMENTATION_PLAN.md`, README). The only "allowlist" is the Telegram admin whitelist in `bot/config.go` and the implicit public-IP check in `ParseScanTarget` (`pkg/models/jobs.go:108`). There is no target-authorization allowlist for measurements — that is Stage 3/P3 work ("Target policy and allowlists", IMPLEMENTATION_PLAN.md).

## Next task

1. **Stage 3 — target allowlists** (server-side check before job enqueue + agent-side re-check; separate from dataset permissions), then Nmap probe integration behind capability negotiation. Stage 7 dataset↔measurement correlation follows once allowlists exist.
