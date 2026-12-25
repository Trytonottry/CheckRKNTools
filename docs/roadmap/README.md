# Roadmap workstreams

The strategic roadmap is maintained in [../ROADMAP.md](../ROADMAP.md). This directory contains implementation-oriented workstream notes.

| Document | Scope | Priority |
|---|---|---:|
| [Reliability and agents](reliability-and-agents.md) | Watchdog, progress telemetry, lease recovery | P0/P1 |\n| [Shared dispatch and enrollment](dispatch-and-enrollment.md) | Shared pull queue, bounded concurrency, enrollment security and migration | P0/P1 |
| [Methodology v2](methodology-v2.md) | Evidence-aware verdicts, agent control checks, bounded repeats, cross-vantage verification and methodology versioning | P1 |
| [ARM performance](arm-performance.md) | Batch-size experiment, hardware profiles, cross-builds | P1 |
| [Portal and analytics](portal-and-analytics.md) | Operator dashboards, privacy boundary, drill-down | P1/P2 |
| [Diagnostics and ML](diagnostics-and-ml.md) | Traceroute correlation, automated processing, datasets | P2 |
| [Orchestration](orchestration.md) | K3s/Kubernetes evaluation gate | P3 |

## Maintenance rules

- The strategic roadmap defines direction and order; these documents define scope and acceptance criteria.
- GitHub Issues track actionable implementation units. Avoid duplicating an existing open issue.
- Mark work complete only after implementation, tests, documentation and any required operator acceptance.
- Record architecture decisions in docs/adr/ only when a concrete decision has been made.
- Do not turn proposed values (for example, 5,000 targets per ARM job) into defaults before benchmarking.
