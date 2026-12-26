# Methodology v2 — measurement reliability and evidence quality

**Priority:** P1, high  
**Parent:** [CheckRKNTools roadmap](../ROADMAP.md)  
**Scope:** scanner classification, agent control measurements, repeatability, cross-vantage verification, dashboard interpretation and observational performance benchmarking.

**Implementation status (2026-12-26):** implementation is merged to `master` at `9f7a11023c4ba496be7c9c78ae2b5195f3100ba7`; master CI #810 passed all seven jobs. DNS result metadata and job `run_config` versioning are included. Code and CI acceptance are complete, but release acceptance remains pending the controlled ARM 5,000-vs-10,000-target hardware experiment described in `arm-performance.md`. No tag or release has been published. The experiment must use the same target set/profile and record CPU, peak RSS, job/queue timing, retries, lease expirations and database load; do not change batch defaults without measured evidence.

## Goal

Prevent an unreachable IP address from being automatically interpreted as a blocked IP address. Make results reproducible across agents, networks and time while retaining raw evidence and uncertainty.

## Current problem statement

- The observed share of `UNREACHABLE` has reached 97% in some runs.
- TCP `TIMEOUT` is a major contributing outcome.
- Initial comparisons show substantial agreement between agents on overlapping IPs, but the complete overlap population and its statistical properties have not yet been established.
- Current outcomes do not reliably distinguish intentional blocking from routing failure, host/network unavailability, absence of a listening service, local agent problems or transient faults.

These are investigation inputs, not proof that the scanner or network is responsible for every failure. Establish baselines from persisted raw observations before changing thresholds.

## Work plan

### 1. Evidence-aware result classification

- Preserve and distinguish `UNREACHABLE`, `TIMEOUT`, `CONNECTION_REFUSED`, `HOST_UNREACH` and `NET_UNREACH`.
- Preserve the originating stage, errno/error class and raw diagnostic details where safe.
- Do not treat TCP timeout as standalone evidence of blocking.
- Introduce an explicit indeterminate/insufficient-evidence category.
- Keep transport observations separate from derived classifications; document the evidence required for any stronger verdict.

### 2. Agent connectivity control measurements

- Define a small configurable set of stable public TCP/443 control endpoints.
- Record DNS resolution, TCP connect and TLS handshake as separate outcomes and timings.
- Record endpoint identity, address family, resolver and timestamp.
- If controls fail or degrade, mark measurements from the affected interval/agent as potentially unreliable; do not silently discard them.
- Avoid depending on a single control endpoint or treating a public endpoint as infallible. Use bounded checks and document endpoint ownership/selection.

### 2a. Control measurement implementation notes

- The agent sends control results through its authenticated heartbeat, not once
  per target batch. This keeps storage bounded for large target lists.
- The default set is three independently operated public services; operators
  can configure up to five DNS hostnames. Each endpoint is resolved through
  the system resolver and at most one address per family is measured.
- TLS certificate verification remains enabled. Certificate or interception
  failures are retained as TLS-stage failures.
- Control checks are stored separately and the latest fresh (30-minute) status
  is attached to scans. A degraded/unavailable control set marks the scan as
  potentially unreliable; it never becomes a block verdict.

### 3. Bounded repeat measurements

Implemented in the scanner and report validator:

- Retry only transient transport failures that contribute to indeterminate
  outcomes: timeout, host/network unreachable, connection reset and abort.
  Connection refusal, local errors and unknown errors are terminal.
- Default is two total attempts; the hard maximum is three.
- Per-target backoff starts at 500 ms and doubles for the third attempt.
- A shared ticker rate-limits retries across all workers in one agent scanner
  process; default interval 20 ms (50 retries/second).
- Cancellation interrupts both backoff and limiter waits.
- Every attempt is persisted as a typed TCP observation with its sequence
  number. The server validates ordering, uniqueness, maximum count and final
  outcome consistency.
- A mixed sequence produces `UNSTABLE`; repeated transient failures remain
  `INDETERMINATE`. The effective policy is recorded in `run_config`.

- Persistence of a failure is still not proof of intentional blocking.

The limiter is process-wide per agent, not a cross-agent cluster-wide quota.
The server scheduler's job concurrency remains the cluster-level workload
control; do not describe the per-agent limiter as a global cluster limit.

### 4. Cross-agent verification

Implemented in `vantage_comparison`, `checkrkn-server analyze vantage` and
the bot's `/compare` command:

- Select the latest result per agent/target within 24 hours.
- Group by methodology version and compatible measurement profile (probe,
  timeout, workers, DPI/throttle and retry settings).
- Report observed overlap, conclusive sample size, majority agreement,
  disagreement, indeterminate and unknown-quality counts.
- Track provider and ASN diversity and expose an `independence_hint`.
- Treat `potentially_unreliable` measurements as indeterminate.

Provider/ASN diversity is a proxy, not proof of independent network paths.
Agreement is corroboration only, not proof of blocking. The schema does not
record the expected agent set for each target, so numeric missing-observation
counts are intentionally not fabricated; `vantages` is the actual sample
size. A future target-assignment ledger would be required to calculate true
missing observations.

### 5. Agent performance benchmark and adaptive parameters

- Record a performance sample for each completed TCP/TLS scan with valid target count and duration.
- Group samples by a comparable profile key: OS/architecture, CPU count, probe kind, scan profile, DPI/throttle settings, effective workers/timeout, provider and ASN. Do not use agent IDs or public IPs as profile dimensions.
- Persist sample version, target count, duration, targets/second and profile key in the private scan `run_config`; retain the raw scan and its original observations.
- Aggregate reliable `methodology-v2` samples by profile and report sample count, distinct agents, p50 and p95 targets/second. Include only scans with fresh healthy control measurements (`measurement_quality=normal`); exclude unknown and potentially unreliable quality. Label small samples and do not infer a stable baseline from fewer than five samples.
- Expose the aggregate through `checkrkn-server analyze performance`; this is an operator analysis command, not part of the public dashboard.
- Expose benchmark baselines as operator evidence for per-profile tuning of `timeout`, `workers` and `throttle`. The current automatic policy remains CPU/control-health based; do not claim throughput-driven adaptation until a separately tested feedback rule exists. Never increase operator-requested load automatically.
- Treat completed-job throughput as an observational benchmark, not a controlled 5k-vs-10k batch experiment. Batch-size changes require a same-target, same-profile comparison and operator-side CPU/RSS/queue/database measurements.
- Current policy only reduces requested load: cap workers at twice the CPU count; halve throttle samples and enforce at least a 100 ms interval on degraded controls/high RTT; use one throttle sample and at least 250 ms when controls are unavailable. Cap the throttle interval at 1 second.
- Persist requested and effective timeout, workers, throttle enablement, sample count and interval in `run_config`, together with control health, adaptive reasons and benchmark metadata.

### 6. Stage-level measurement model

Record independent outcomes for:
1. DNS resolution.
2. TCP connect.
3. TLS handshake.
4. TLS/SNI and any authorized DPI-related analysis.

A failure at one stage must not be rewritten as a result from a later stage. Preserve successful earlier stages and the exact failure stage.

### 7. Dashboard and analytics

- Separate supported blocking evidence from network/transport errors and indeterminate results.
- Do not display `UNREACHABLE` as a blocking percentage.
- Show indeterminate share, control-check health, repeat stability and cross-agent agreement/disagreement. The public dashboard reports these as aggregate counts/rates, with the cross-agent window clearly labeled.
- Display sample count, freshness and measurement-quality indicators.
- Make the evidence and limitations behind a classification inspectable.
- Filter or explicitly label aggregates by methodology version; do not silently mix versions.

Implemented dashboard behavior:
- The public dashboard's anomaly series and provider anomaly rates count only suspected outcomes (`SNI_BLOCK_SUSPECTED`, `TLS_FINGERPRINT_SUSPECTED`, `TLS_BLOCK_SUSPECTED`, `HTTP_BLOCKPAGE`). They do not treat every non-`OK` result as a suspected block, and they exclude scans marked `potentially_unreliable`; those samples contribute to indeterminate instead.
- A methodology-quality table groups measurements by the persisted `methodology_version` and separates suspected outcomes, network errors, indeterminate outcomes, potentially unreliable vantage points and closed ports. The primary outcome categories are mutually exclusive; potentially unreliable is a disclosed subset of indeterminate.
- Existing general-purpose volume and provider charts remain explicitly labeled as aggregates across all methodology versions. The methodology-quality table and cross-vantage comparison keep versions separate.
- Public dashboard responses remain aggregate-only; no agent IDs, hostnames, target IPs or raw observations are exposed.

### 8. Methodology versioning

- Add a `methodology_version` identifier to each scan/run context, including distributed DNS results.
- Persist the effective methodology version, config schema and probe kind in every agent job report's `run_config`, together with relevant effective parameters.
- New scanner observations use the explicit identifier `methodology-v2`; historical `2026-12-1` and empty legacy versions remain unchanged.
- Keep historical results immutable; do not retroactively relabel old scans as v2.
- Support explicit comparison between versions with clear labels and compatible denominators.
- Document classification rules and changes for each version.

## Recommended implementation sequence

1. Audit current classification code, persisted values and dashboard queries; quantify outcome distribution and agent overlap.
2. Implement evidence-aware classification and stage-level observations.
3. Add control endpoint measurements and quality flags.
4. Add bounded repeat measurements.
5. Add cross-agent agreement metrics with network-independence caveats.
6. Record per-job throughput samples and aggregate p50/p95 baselines by hardware/network/workload profile. Treat these as observational evidence for operator tuning; the current automatic policy remains CPU/control-health based and does not use throughput feedback.
7. Update dashboard and introduce methodology versioning before publishing mixed-version comparisons.

The first useful release should stop false certainty: separate timeout/network errors from confirmed evidence and identify unhealthy measurement vantage points. Do not block this on a sophisticated statistical model.

## Acceptance criteria

- TCP timeout is not independently classified as confirmed blocking.
- DNS, TCP connect and TLS handshake outcomes are independently observable.
- Control-check failures flag potentially unreliable agent/time windows. The
  initial implementation attaches the latest fresh 30-minute status to each
  scan as `measurement_quality`; dashboard exposure and historical interval
  analysis remain in the dashboard/analytics work below.
- Repeats are bounded, cancellable and rate-limited.
- Cross-agent comparison reports overlap, agreement, disagreement and sample size.
- Dashboard separates supported blocking evidence, network unavailability and indeterminate outcomes.
- Every scan, including distributed DNS scans, records `methodology_version` and an observation timestamp; each agent job report records `config_schema`, `methodology_version` and probe kind in `run_config`; cross-version comparisons are explicit.
- Completed TCP/TLS scans persist versioned performance samples with a stable profile key; aggregate analysis reports sample count, distinct agents and p50/p95 targets per second, excluding potentially unreliable intervals.
- Performance sample and aggregation tests pass; the operator can inspect profiles with `checkrkn-server analyze performance`.
- Classification rules, benchmark semantics and known limitations are documented and covered by tests.

## Non-goals and constraints

- No complex correlation engine in the first increment.
- No unbounded retries or automatic workload escalation.
- No claim that control endpoints are universally reachable or authoritative.
- No claim that cross-agent agreement alone proves blocking.
- No retroactive reinterpretation of historical observations without an explicit versioned reprocessing operation.
