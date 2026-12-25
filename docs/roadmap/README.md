# Roadmap workstreams

The strategic roadmap is maintained in [../ROADMAP.md](../ROADMAP.md). This directory contains implementation-oriented workstream notes.

| Execution order | Document | Scope | Priority |
|---:|---|---|---:|
| 1 | [Methodology v2](methodology-v2.md) | Evidence-aware verdicts, control checks, bounded repeats, cross-vantage verification and versioning | P0/P1 |
| 2 | [Shared dispatch and enrollment](dispatch-and-enrollment.md) | Shared pull queue, bounded concurrency, enrollment security and migration | P0/P1 |
| 3 | [Reliability and agents](reliability-and-agents.md) | Progress telemetry, Watchdog, lease recovery and operational history | P1 |
| 4 | [ARM performance](arm-performance.md) | Batch sizing, hardware profiles and sustained ARM benchmarks | P1 |
| 5 | [Portal and analytics](portal-and-analytics.md) | Operator views, privacy boundary and methodology-aware drill-down | P1/P2 |
| 6 | [Diagnostics and ML](diagnostics-and-ml.md) | Traceroute, result processing, Parquet and ML data quality | P2, gated |
| 7 | [Orchestration](orchestration.md) | K3s/Kubernetes decision gate | P3, deferred |

## Maintenance rules

- The strategic roadmap defines direction and order; these documents define scope and acceptance criteria.
- GitHub Issues track actionable implementation units. Avoid duplicating an existing open issue.
- Mark work complete only after implementation, tests, documentation and any required operator acceptance.
- Record architecture decisions in docs/adr/ only when a concrete decision has been made.
- Do not turn proposed values (for example, 5,000 targets per ARM job) into defaults before benchmarking.
- Every completed top-level item in the strategic execution queue receives one immutable SemVer Git tag and one GitHub Release; assign the version only after acceptance.
- A workstream can contain multiple Issues and PRs; do not create a release for each subtask or intermediate merge.
- Before release, update the changelog and record tests, production acceptance evidence, compatibility/migration notes, limitations and rollback guidance.
- Do not begin the next top-level workstream until the current item's acceptance, changelog, tag and GitHub Release are complete.
- Roadmap/documentation maintenance PRs do not count as product milestones and do not trigger product releases.
