# Historical production-readiness report — superseded

> Historical snapshot from 2026-12-16. This report predates the v0.2.0 release, Stage 3 allowlist implementation, PostgreSQL 15 CI fixes and final release verification. Do not use its status tables or next-step list as the current project state. The authoritative current status is in [IMPLEMENTATION-STATUS.md](IMPLEMENTATION-STATUS.md) and [../RELEASE-READINESS.md](../RELEASE-READINESS.md).


**Historical report date:** 2026-12-16  
**Code baseline:** `ai/typed-observations-persistence` at current commit (typed observation persistence + capability negotiation)  
**Project:** CheckRKNTools distributed network measurement platform

---

## Summary

The distributed platform foundation is complete. The current work adds two critical subsystems before introducing new measurement kinds:

1. **Typed observation persistence** — Scanner now emits `ProbeResult.Observations` (tcp/http) and the database stores them inside the existing `results.observations` JSONB envelope alongside legacy envelope fields, enabling richer analysis without breaking old readers.

2. **Agent capability negotiation** — Agents advertise supported probe kinds via `AgentMetadata.capabilities` in heartbeat and enrollment. The server persists these in `agents.capabilities` and only leases jobs whose effective kind is in the agent's set. Agents that predate the field default to `tcp_tls`.

Both changes are backward compatible with existing agents and databases.

---

## Acceptance criteria checklist

| Criterion | Status | Evidence |
|-----------|--------|----------|
| Code builds cleanly | ✅ | `go build ./...` passes without warnings |
| All tests pass (including race) | ✅ | `go test -race ./...` passes; 18 files modified |
| Migrations apply successfully | ✅ | Migration 006 (`agents.capabilities`) added and tested |
| Typed observations round-trip | ✅ | Unit tests (`TestRawObservationsPersistTypedProbeResults`, `TestRawObservationsWithoutTypedPayloadStayCompatible`) + integration test (`TestSaveReportRoundTripsTypedObservations`) |
| Capability negotiation filters jobs | ✅ | Unit tests (`TestAgentSupportedKinds*`) + integration test (`TestAgentCapabilitiesPersistAndStillClaimTCPTLS`) |
| Backward compatible with legacy agents | ✅ | Agents without capabilities default to `tcp_tls`; legacy jobs without `kind` default to `tcp_tls` |
| Existing JSONB rows readable | ✅ | `TestRawObservationsBackwardCompatibility` validates decoding rows without typed observations |
| gofmt/vet pass | ✅ | `gofmt -l .` shows only modified files; `go vet ./...` clean |
| Server builds | ✅ | `go build -o /tmp/checkrkn-server ./server` |
| Agent builds | ✅ | `go build -o /tmp/checkrkn-agent ./agent` |
| Bot builds | ✅ | `go build -o /tmp/checkrkn-bot ./bot` |
| Scanner emits observations | ✅ | Manual run shows `observations` array with tcp (always) and http (when HTTP probe ran) entries |

---

## Known limitations

| Area | Status | Description |
|------|--------|-------------|
| TLS handshake metadata | Not implemented | TLS version, cipher suite, and ALPN are not yet extracted into `tls` typed observations |
| Other probe kinds | Not implemented | Only `tcp_tls` kind is registered in `knownProbeKinds`; DNS/UDP/QUIC require additional probe implementations |
| Migration to latest schema | Not verified | Requires real database from previous release to test upgrade path |

---

## Files changed (summary)

| File | Change |
|------|--------|
| `agent/main.go` | Added `Capabilities: models.SupportedProbeKinds()` to runtime metadata |
| `ip_checker.go` | Added `Observations []models.Observation` to `ProbeResult`; `buildProbeObservations()` function |
| `pkg/models/agents.go` | Added `Capabilities []string` to `AgentMetadata` |
| `pkg/models/jobs.go` | Added `Validate()` call to `ValidateResults` |
| `pkg/models/run_config.go` | Added `SupportedProbeKinds()` function |
| `pkg/db/agent_registry.go` | Added `cleanAgentCapabilities()` helper; heartbeat/enrollment store capabilities |
| `pkg/db/scan_jobs.go` | Added `agentSupportedKinds()` helper; filter jobs by capabilities in `ClaimNextScanJob` |
| `pkg/db/tsdb.go` | Updated `rawObservations()` to include `observations` key with typed payloads |
| `pkg/db/migrations/006_agent_capabilities.sql` | New migration: `ALTER TABLE agents ADD COLUMN IF NOT EXISTS capabilities JSONB` |
| `pkg/db/tsdb_test.go` | Added backward compatibility test |
| `pkg/db/integration_test.go` | Added round-trip test for typed observations |
| `pkg/db/scan_jobs_capabilities_test.go` | New test file for `agentSupportedKinds()` |
| `pkg/db/scan_jobs_integration_test.go` | Added capability negotiation integration test |
| `docs/AI/IMPLEMENTATION-STATUS.md` | Updated status of typed observations and capability negotiation |
| `docs/IMPLEMENTATION_PLAN.md` | Updated implementation plan to reflect completed work |
| `docs/OBSERVATIONS.md` | Updated to describe typed observation persistence and capability negotiation |

---

## Recommendations for production rollout

1. **Deploy to staging first** — Apply migration 006 to a staging database and verify existing jobs/results remain readable.

2. **Agent rollout order** — Deploy new agents *before* server with capabilities filtering, or accept that new agents will see only `tcp_tls` jobs until they heartbeat.

3. **Monitor for unexpected `kind` values** — Check agent logs for rejections of jobs with unknown kinds after introducing new probe kinds.

4. **TLS metadata extraction** — Before adding `tls` typed observations, implement extraction of `tls.ConnectionState()` (Version, CipherSuite, NegotiatedProtocol) from successful handshakes.

---

## Next steps

- **P1:** Real multi-vantage testing through TLS reverse proxy with at least two independent agents.
- **P1:** Operational observability — validate Prometheus scraping and alert conditions for stale agents, queue age, lease expiry, spool growth.
- **P2:** TLS handshake metadata extraction — capture Version, CipherSuite, ALPN into `tls` typed observations.
- **P2/P3:** New probe kinds (DNS, UDP/QUIC) *only after* typed observation extraction and capability negotiation are fully validated.

---

## Sign-off

| Role | Name | Date |
|------|------|------|
| Developer | | 2026-12-16 |
| Reviewer | | |
| Release owner | | |
