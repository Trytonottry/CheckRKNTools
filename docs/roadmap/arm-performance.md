# ARM performance and job sizing

**Priority:** P1  
**Parent:** [CheckRKNTools roadmap](../ROADMAP.md)  
**Status:** Performance sample collection and profile aggregation are folded into Methodology v2; this document remains the operator hardware-validation procedure and does not produce a separate release.

## Objective

Make constrained ARM boards reliable workers without reducing throughput for the rest of the fleet.

## Batch-size experiment

The completed-job throughput telemetry and `checkrkn-server analyze performance` command are part of Methodology v2. They provide observational baselines only; they do not prove that a smaller batch is more efficient. The hardware experiment below remains necessary before changing defaults.

The proposal to reduce ARM batches from 10,000 to 5,000 targets is a hypothesis. Do not change the global default before measuring.

Run the same target set and scan profile on representative hardware with 10,000- and 5,000-target jobs. Keep concurrency and timeouts constant. Repeat enough times to reduce noise.

Record:
- total targets completed per unit time (primary metric);
- p50/p95 job duration;
- CPU utilization and peak RSS;
- failures, retries and lease expirations;
- queue wait time and time to recover after agent loss;
- scheduler/API request rate and PostgreSQL write/query load.

A smaller job may reduce retry waste and improve scheduling fairness, but it can increase scheduling and database overhead. Compare end-to-end throughput, not only individual job duration.

## Hardware profiles

Potential profiles are starting points, not fixed contracts:

| Profile | Example | Initial experiment |
|---|---|---:|
| arm-small | Orange Pi Zero 3 | 5,000 |
| arm-medium | Faster ARM SBC | 5,000 / 10,000 |
| amd64-standard | General-purpose server | 10,000 |
| amd64-high | High-throughput server | Benchmark independently |

Keep batch size, max concurrency and timeout policy configurable. Hardware architecture alone is not a reliable performance classifier; allow explicit operator overrides and record the selected profile in job/run metadata.

## Build and runtime support

- CI cross-builds for supported Linux architectures (initially amd64 and arm64).
- Decide separately whether 32-bit ARM is supported; do not imply support merely because Go can compile it.
- Verify binary execution and runtime behavior on representative boards.
- Measure RAM/CPU under sustained workloads, not only short smoke tests.
- Test cancellation, restart, spool recovery and low-memory behavior.
- Keep build artifacts and release names unambiguous by component and architecture.

## Exit criteria

A profile is accepted only when benchmark results are recorded, sustained runtime is stable, error/retry rates are acceptable and total fleet throughput is not materially degraded.
