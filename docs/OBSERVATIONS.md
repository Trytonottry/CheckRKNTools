# Observations and run configuration

What is stored with each measurement, and how readers should treat it so that it can grow without breaking.

## Two layers

| Layer | Where | Used for |
|---|---|---|
| `results.observations` (JSONB), schema 1 | database, per result | legacy TCP/TLS envelope **plus** the typed `ProbeResult.Observations` payload when the agent sends one |
| `models.Observation` (typed) | `ProbeResult.Observations` | protocol-neutral envelope; validated by the report model and persisted inside the same JSONB object under the `observations` key |

They do not replace each other. The legacy keys (`schema`, `probe`, `dpi`, `throttle`, `http_status`, `http_block_page`, `error_detail`) keep their meaning for older readers. The typed payload is stored as an additional `observations` array inside the same envelope; readers must ignore keys they do not know, so older code reading the legacy keys is unaffected.

## `results.observations`, legacy schema 1

| Key | Meaning |
|---|---|
| `schema` | layout version; raise it only when an existing key changes meaning |
| `probe` | measurement kind (currently always `tcp_tls`) |
| `dpi`, `throttle` | TLS attempt outcomes and latency measurements |
| `http_status`, `http_block_page` | HTTP response, when probed |
| `error_detail` | connection error details |
| `observations` | optional array of typed `models.Observation` payloads (tcp/http today); absent in rows written before typed persistence |

Readers must ignore unknown keys: adding a key does not change `schema`.

## Agent control measurements

Control measurements are independent of per-target `results` rows. The agent
runs a bounded check set on the configured network-poll interval and sends it
with its authenticated heartbeat. The server stores each check in
`agent_control_checks` as one JSONB observation bundle, avoiding duplication
across large target batches.

Each configured hostname is resolved through the system resolver. At most one
public IPv4 and one public IPv6 address are tested per endpoint. DNS resolution,
TCP/443 connection and TLS handshake have separate outcomes, durations and
error metadata. The endpoint hostname is used as TLS SNI and normal certificate
verification remains enabled. The defaults are operated by Cloudflare, Google
and Microsoft; they are corroborating signals, not infallible ground truth.

The check status is `healthy` when every endpoint succeeds, `degraded` when
some succeed, and `unavailable` when none succeeds. At scan persistence time,
the latest control status from the previous 30 minutes is copied to
`scans.control_health`. `measurement_quality` is `normal` for healthy
controls, `potentially_unreliable` for degraded or unavailable controls, and
`unknown` when no fresh sample exists. This is a quality caveat, not a
blocking verdict, and historical scans are not retroactively changed.

## Bounded TCP repeat measurements

The scanner retries only transient TCP transport failures classified as
`TIMEOUT`, `HOST_UNREACH`, `NET_UNREACH`, `CONN_RESET` or
`CONN_ABORTED`. Connection refusal, local measurement errors and unknown
errors are not retried. The default is two total attempts; the hard maximum is
three. The per-target backoff starts at 500 ms and doubles for a third attempt.
A shared ticker limits retries across all worker goroutines in one scanner
process (one agent); the default interval is 20 ms (50 retries/second).
Context cancellation interrupts both the backoff and rate-limit wait.

Each attempt is persisted as a separate TCP observation with a sequential
`attempt` number. The report validator rejects duplicate, out-of-order,
mixed legacy/numbered or over-limit attempts and requires the final attempt to
agree with the result's `is_alive` field. The effective retry policy is
recorded in `scans.run_config`. If attempts disagree, the derived verdict is
`UNSTABLE`; repeated transient failures remain `INDETERMINATE`. Neither is
a confirmed blocking verdict. Historical observations without attempt numbers
remain valid as legacy records.

## Cross-agent comparison

The `vantage_comparison` view and `/compare` command use the latest result
per agent, target, methodology version and compatible measurement profile
within the last 24 hours. The profile includes probe kind, timeout, worker
count, DPI/throttle settings and repeat policy, so unlike configurations are
not silently compared.

The comparison reports observed overlap (`vantages`), conclusive sample size,
majority agreement and disagreement counts, indeterminate outcomes,
unknown-quality samples, provider/ASN diversity and a coarse
`independence_hint`. A `potentially_unreliable` measurement is treated as
indeterminate even if its raw verdict is `OK`.

Provider/ASN diversity is only a network-metadata proxy; it does not prove
independent routes or upstreams. Agreement between agents is corroboration,
not proof of blocking. The current schema has no per-target expected-agent
assignment ledger, so absent observations are not inferred as a numeric
"missing" count; `vantages` is the actual observed sample size.

## Typed observation model: current implementation

`models.Observation` is nested in `models.ProbeResult.Observations`, validated by `ProbeResult.Validate`, emitted by the scanner for the measurements it already performs, and persisted by `rawObservations` inside the same `results.observations` JSONB envelope. The TCP/TLS/HTTP scanner emits typed tcp observations and conditional http observations. Typed TLS handshake details (version, cipher, ALPN) are extracted and persisted as independent handshake observations. The distributed DNS executor emits a typed dns observation containing query type/name, resolver IP, actual transport, response code, parsed answers and TTL, timing, raw question and answer data, and error information. DNS uses the existing ProbeResult.Observations payload and is persisted under the existing results.observations JSONB envelope; it introduces no separate table or migration. The job validator checks the single result against resolver:53 and the assigned query name/type, and bounds the answer count. UDP, stream and ICMP model structs do not mean those measurement executors are implemented.

## `scans.run_config` (JSONB, may be NULL)

The effective configuration of a run, i.e. how the numbers were produced. NULL for reports from older agents and
for the legacy `/report` endpoint. Values are strings. Only settings that influenced the run are included
(a control domain without DPI is not written).

| Key | Meaning |
|---|---|
| `timeout`, `workers`, `throttle`, `dpi`, `targetDomain` | keys written by earlier versions; format unchanged |
| `config_schema` | version of this key set |
| `methodology_version` | scanner methodology version |
| `repeat_max_attempts` | hard-bounded TCP attempt count (default 2, maximum 3) |
| `repeat_interval` | base per-target retry backoff |
| `repeat_rate_limit` | shared scanner-process rate-limit interval |
| `probe` | measurement kind as executed by the scanner |
| `job_kind` | measurement kind as requested by the job |
| `agent_version` | agent version |
| `rdns`, `whois`, `ports` | enrichment and port settings |
| `control_domain` | only with DPI |
| `throttle_samples`, `throttle_interval` | effective values, only with throttling analysis |
| `requested_timeout`, `effective_timeout`, `requested_workers`, `effective_workers`, `agent_cpu_count` | requested and CPU/control-adjusted execution limits |
| `requested_do_throttle`, `effective_do_throttle`, `requested_throttle_samples`, `effective_throttle_samples`, `requested_throttle_interval`, `effective_throttle_interval` | requested and adaptive throttle settings |
| `control_health`, `control_median_rtt_ms`, `control_observed_at`, `adaptive_policy_version`, `adaptive_reasons` | control snapshot and reasons for effective settings |
| `speed_url`, `speed_control_url`, `speed_bytes`, `speed_timeout` | only with a speed test |

Limits: at most 64 entries; keys up to 64 bytes (letters, digits, `_ - .`); values up to 512 bytes with no control
characters. The agent **sanitizes** the map before sending (drops bad keys, replaces bad bytes with `?`,
truncates), so describing a run can never cost the measurements. The server validates strictly and answers
400 `invalid_run_config` on violations.

## Measurement kind in a job

`ScanJobSpec.kind`. Empty means `tcp_tls` and is **not serialized**: agents that do not know the field receive the
job exactly as before. An agent rejects a kind it does not know (`unsupported probe kind`).

Capability negotiation is implemented: agents advertise `AgentMetadata.capabilities` (a sorted list from
`models.SupportedProbeKinds()`) in every heartbeat and at enrollment. The server stores them in `agents.capabilities`
(JSONB), drops kinds this build does not know, and leases a job only when its effective kind is in the agent's set.
Agents that never advertised capabilities — and agents whose stored list is empty — are treated as supporting only
`tcp_tls`, so older agents keep receiving jobs exactly as before. A job's effective kind is `spec.kind` with the
legacy default `tcp_tls` applied to an absent or empty value, matching the agent-side `EffectiveKind()`.

Residual limitation: an agent released before the `kind` field existed ignores `kind` and would run any job as
TCP/TLS. This is harmless while there is one kind. Before the first non-`tcp_tls` job can be issued, every deployed
agent must be new enough to send `capabilities` and reject unknown kinds.

## Error types (`results.error_type`)

`TIMEOUT`, `CONN_REFUSED`, `CONN_RESET`, `CONN_ABORTED`, `HOST_UNREACH`, `NET_UNREACH`, `EOF`, `TLS_ERROR`,
`DNS_NXDOMAIN`, `DNS_TIMEOUT`, `DNS_ERROR`, `SYSCALL_ERROR`, `NET_ERROR`, `UNKNOWN`.

`LOCAL_DENIED` and `LOCAL_RESOURCE` mean the failure happened on the measuring host (permissions, firewall, file
descriptors or buffers exhausted). They are not evidence of interference and must be excluded from conclusions
about blocking. They used to fall under `SYSCALL_ERROR`, as did `ENETUNREACH`.

`CANCELED` means the probe was interrupted. It is not a measurement: the scanner writes it neither to the
journal nor to the report.

## Interrupting a run

On SIGINT/SIGTERM the scanner stops issuing probes, writes no partial report, and exits with status 130.
The `-jsonl` journal holds every finished probe, and re-running with the same journal resumes. A probe that is
already running finishes on its own timeout. Under the agent, cancellation is handled by the process-group kill
in `agent/process_linux.go`.

## Public dashboard interpretation

The public dashboard's suspected-outcome rate is not a confirmed blocking rate. Its numerator is restricted to the explicit suspected verdict set; generic non-`OK` outcomes are not counted as suspected blocks. Network errors, indeterminate outcomes, potentially unreliable measurement vantage points and closed ports are exposed as separate aggregate categories.

The methodology-quality table groups these categories by the persisted `results.methodology_version` (new scans use `methodology-v2`; historical `2026-12-1` and empty legacy values remain unchanged, with empty values labeled `legacy`). It also reports control-health status per scan and repeated TCP outcome consistency. Repeat-sequence inspection is bounded to the latest 24 hours. Cross-agent agreement/disagreement comes from the latest-24-hour `vantage_comparison` view and is grouped by methodology version and compatible measurement profile; it is an all-provider summary. General volume/provider charts are explicitly labeled as all-version aggregates. The public API returns aggregate data only.
