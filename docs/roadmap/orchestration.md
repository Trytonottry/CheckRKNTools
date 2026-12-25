# Container orchestration evaluation

**Priority:** P3 — deferred and gated  
**Parent:** [CheckRKNTools roadmap](../ROADMAP.md)

## Decision statement

K3s/Kubernetes is not required to provide agent failover. The existing application scheduler, leases, attempt fencing and retry mechanism must own work recovery regardless of whether an agent runs under systemd, Docker or Kubernetes.

Kubernetes can restart or reschedule a container onto a surviving node. It cannot restore a powered-off board, repair a failed network link or guarantee that a physical SBC is available.

## Prerequisites before evaluation

- Demonstrated application-level reassignment after agent heartbeat loss and lease expiry.
- Idempotent result delivery and fencing of stale attempts.
- A defined pool of container-capable nodes with spare capacity.
- A concrete operational requirement for placement, rollout or replica management.
- Resource measurements showing that control-plane overhead is acceptable.
- A comparison against simpler systemd/container deployment and existing scheduler behavior.

## Evaluation questions

- Which agents are suitable for container scheduling, and which remain standalone physical SBCs?
- Is a control plane available independently of the workload nodes?
- What happens during control-plane loss or network partition?
- How are credentials, configuration and spool persistence handled?
- What are the resource, backup, upgrade and security costs?
- Does orchestration materially improve recovery time or fleet utilization?

## Exit criteria

Adopt K3s/Kubernetes only if a documented trial demonstrates a measurable benefit that cannot be achieved more simply. Otherwise retain the current pull-based agent architecture and scheduler-driven reassignment.
