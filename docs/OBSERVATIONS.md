# Observations and run configuration

What is stored with each measurement, and how readers should treat it so that it can grow without breaking.

## Two layers

| Layer | Where | Used for |
|---|---|---|
| `results.observations` (JSONB), schema 1 | database, per result | raw data of the existing TCP/TLS checks, kept apart from the verdict |
| `models.Observation` (typed) | `ReportPayload.Observations` | envelope for new probe kinds (DNS, UDP, stream, ...); validated, not yet persisted |

They do not replace each other. The first describes what the scanner produces today; the second is the format
new probe kinds will report in. Persisting the second is part of the probe work, and should keep
reading existing `results.observations` rows unchanged.

## `results.observations`, schema 1

| Key | Meaning |
|---|---|
| `schema` | layout version; raise it only when an existing key changes meaning |
| `probe` | measurement kind (currently always `tcp_tls`) |
| `dpi`, `throttle` | TLS attempt outcomes and latency measurements |
| `http_status`, `http_block_page` | HTTP response, when probed |
| `error_detail` | connection error details |

Readers must ignore unknown keys: adding a key does not change `schema`.

## `scans.run_config` (JSONB, may be NULL)

The effective configuration of a run, i.e. how the numbers were produced. NULL for reports from older agents and
for the legacy `/report` endpoint. Values are strings. Only settings that influenced the run are included
(a control domain without DPI is not written).

| Key | Meaning |
|---|---|
| `timeout`, `workers`, `throttle`, `dpi`, `targetDomain` | keys written by earlier versions; format unchanged |
| `config_schema` | version of this key set |
| `methodology_version` | scanner methodology version |
| `probe` | measurement kind as executed by the scanner |
| `job_kind` | measurement kind as requested by the job |
| `agent_version` | agent version |
| `rdns`, `whois`, `ports` | enrichment and port settings |
| `control_domain` | only with DPI |
| `throttle_samples`, `throttle_interval` | only with throttling analysis |
| `speed_url`, `speed_control_url`, `speed_bytes`, `speed_timeout` | only with a speed test |

Limits: at most 64 entries; keys up to 64 bytes (letters, digits, `_ - .`); values up to 512 bytes with no control
characters. The agent **sanitizes** the map before sending (drops bad keys, replaces bad bytes with `?`,
truncates), so describing a run can never cost the measurements. The server validates strictly and answers
400 `invalid_run_config` on violations.

## Measurement kind in a job

`ScanJobSpec.kind`. Empty means `tcp_tls` and is **not serialized**: agents that do not know the field receive the
job exactly as before. An agent rejects a kind it does not know (`unsupported probe kind`).

Known limitation: an agent released before the field existed ignores `kind` and would run any job as TCP/TLS.
This is harmless while there is one kind. **Before the first non-`tcp_tls` job can be issued, agents must declare
the kinds they support and the server must lease only matching jobs.**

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
