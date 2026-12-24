# Automated diagnostics and ML data pipeline

**Priority:** P2  
**Parent:** [CheckRKNTools roadmap](../ROADMAP.md)

## 1. Event-to-diagnostic workflow

Target chain:

scan → anomaly → diagnostic request → traceroute run → persisted path observations → portal analysis

A diagnostic request must reference the originating scan/result/observation, destination, agent/vantage and triggering condition. Preserve timestamps and the exact diagnostic parameters.

## 2. Traceroute

- Implement bounded IPv4/IPv6 traceroute for Linux agents.
- Support explicitly selected probe methods (ICMP/UDP, with TCP considered separately).
- Record each hop's TTL, responder address, RTT samples, response type and timeout.
- Preserve destination, address family, probe method, max hops, per-hop timeout and run timestamp.
- Store a path-run record linked to the source result/job and structured hop observations.
- Allow repeated runs and compare routes across agents and time.
- Enrich ASN/provider metadata only with timestamped source provenance.

Traceroute is not proof of the location or cause of filtering. Non-response may reflect filtering/rate limiting of TTL-exceeded messages, asymmetric routing, ECMP, tunnels, MPLS, NAT or anycast. The portal must display uncertainty and raw observations.

## 3. Automatic scheduling and safety

- Trigger diagnostics only for defined anomaly classes.
- Deduplicate repeated triggers for the same target/result window.
- Apply per-agent, per-target and global rate limits.
- Bound concurrent diagnostics, hop count, retries and execution time.
- Respect target authorization policy; never treat dataset membership or a discovered hop as authorization.
- Persist diagnostic request state, attempts and terminal outcome.
- Make retries idempotent and observable.
- Do not automatically run Nmap or service scans against traceroute hops. Such inspection remains a separate opt-in workflow requiring explicit authorization.

## 4. Result processing worker

Use a separate worker process/command for heavy analytics; do not run batch processing in the server request path.

- Read from PostgreSQL with bounded, incremental queries.
- Track a durable processing watermark/checkpoint.
- Make transformations idempotent and safe to retry.
- Support replay/reprocessing for a selected time range and transformation version.
- Record failures and expose worker health.
- Avoid locking or starving the primary measurement workload.

## 5. Dataset generation

- Define the research question and ML target labels before feature engineering.
- Normalize and validate source observations; preserve missingness and error categories.
- Deduplicate using documented keys without erasing independent vantage/time observations.
- Build features with a versioned schema and transformation code revision.
- Export immutable Parquet dataset versions.
- Record source-result IDs, time range, source snapshot references, schema/feature version, transformation revision, row counts, quality checks and checksums.
- Support scheduled generation and manual replay.
- Keep training, validation and test splits leakage-safe (especially temporal and cross-vantage leakage).
- Establish a baseline model and metrics before attempting automated retraining.

## Exit criteria

A diagnostic run can be traced back to the exact anomaly and source result. A dataset can be regenerated from persisted source records and the same transformation version with reproducible metadata. Model metrics are reported against documented labels and holdout methodology.
