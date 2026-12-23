# Public research dashboard

## Status

The dashboard frontend is maintained in the public web tree and mirrored into the Go server's embedded `server/web` assets. The built `checkrkn-server` serves the dashboard and API. It is a read-only public research view over aggregate data from the existing PostgreSQL/TimescaleDB store.

Production deployment state is environment-specific and is not tracked by this repository. Automated CI verifies code and test scenarios; it does not prove that a live instance is deployed, connected to the intended production database, protected by the required reverse-proxy controls, or accepted for public disclosure. Before exposing the dashboard, the operator must review real aggregate output, TLS, rate limiting, database isolation and disclosure risk.

## Architecture

- Existing CheckRKNTools Server is the only backend and API.
- Existing PostgreSQL + TimescaleDB is the only data store.
- The frontend consists of embedded static HTML, CSS and vanilla JavaScript with inline SVG charts.
- No React, npm runtime, CDN assets, separate frontend service or browser-to-database connection is used.
- The frontend polls the API every 30 seconds; no SSE/WebSocket connection is required.
- Dashboard routes are registered by the existing server HTTP mux and served on `server.listen_addr`.

The browser must only call the public dashboard API. It must never receive database credentials or connect to PostgreSQL directly.

## User interface

The page at `GET /` currently displays:
- Overview counters: total scans, measurements, active agents and recent anomalies.
- A plain-language activity chart showing completed checks over time, with a visible count axis and separate legend.
- A percentage chart showing how often checks produced unusual results, using a fixed 0–100% scale.
- Short explanations next to charts for visitors without networking or infrastructure experience.
- Verdict distribution.
- Observed provider aggregates.
- Provider outcome comparison, including measurements, contributing agents and verdict share.
- A methodology/disclaimer note that heuristic verdicts are not proof of intentional blocking.

The UI provides quick ranges (`24h`, `7d`, `30d`, `90d`) and custom start/end timestamps. Chart axes show units and readable time labels; hover tooltips expose exact values. The measurement chart shows counts, while the anomaly chart shows percentages. These metrics use different scales and should not be compared directly. Browser-local date/time values are converted to RFC3339 UTC before requests. The provider selector is populated from provider labels observed in the selected period. Aggregation intervals are selectable (`15 minutes`, `1 hour`, `6 hours`, `1 day`). The UI refreshes automatically every 30 seconds.

## API

All endpoints are read-only and use the `/api/v1/public/dashboard/` prefix.

| Method and path | Purpose |
|---|---|
| `GET /api/v1/public/dashboard/overview` | Aggregate counters and update timestamp |
| `GET /api/v1/public/dashboard/timeseries?range=24h|7d|30d` | Bounded time buckets for measurements and anomalies |
| `GET /api/v1/public/dashboard/verdicts?range=24h|7d|30d` | Aggregate verdict distribution |
| `GET /api/v1/public/dashboard/providers?range=24h|7d|30d` | Provider-level scan aggregates |
| `GET /api/v1/public/dashboard/comparison?range=24h|7d|30d` | Legacy provider/verdict comparison across contributing agents |
| `GET /api/v1/public/dashboard/analytics?from=RFC3339&to=RFC3339&bucket=1+hour&provider=...` | Time series, anomalies and available provider labels |
| `GET /api/v1/public/dashboard/analytics/verdicts?...` | Filtered verdict distribution |
| `GET /api/v1/public/dashboard/analytics/providers?...` | Filtered provider activity |
| `GET /api/v1/public/dashboard/analytics/comparison?...` | Filtered provider/verdict comparison |

The analytics endpoints require `from` and `to` as either `YYYY-MM-DD` dates (the end date is inclusive) or RFC3339 timestamps (the end timestamp is inclusive to microsecond precision). They accept an optional provider label and a fixed aggregation interval. Ranges longer than 366 days, future ranges, invalid intervals, provider labels longer than 128 bytes, and requests that would exceed 2,000 time buckets are rejected with HTTP 400. SQL intervals are selected from a server-side allowlist and all values are bound parameters. Database operations have bounded server-side timeouts. API errors do not return SQL details. Responses are JSON.

## Aggregate disclosure controls

Public responses must not contain:
- Agent IDs, names or hostnames.
- Agent source/public IP addresses.
- Target IP addresses or raw target lists.
- Raw observations, per-target results or per-agent rows.
- Scan job specifications, enrollment information, tokens, credentials or internal failure details.

Small-cohort suppression is applied to public aggregates:
- Provider cohorts include measurements linked to at least one non-null agent.
- Provider/verdict groups include measurements linked to at least one non-null agent.
- Each published time bucket includes measurements linked to at least one non-null agent.
- Each published verdict group includes measurements linked to at least one non-null agent.
- Measurements not linked to a scan with a non-null agent are excluded from the protected time-series and verdict aggregates.
- Overview counters include data from any non-empty cohort of registered agents.

There is no minimum cohort-size suppression. Aggregates can therefore describe a single measurement vantage point. Although agent IDs, hostnames, source IPs, target IPs and raw observations remain excluded, provider labels and sparse aggregate values may identify the operator or network. This dashboard must be treated as an operator-facing research view unless that disclosure is explicitly accepted. It is not an anonymity guarantee.

## Build and local preview

From the repository root:

    go build -mod=readonly -o checkrkn-server ./server

Configure the existing server database connection and a loopback listener in `config.yaml`:

    database:
      url: "postgres://USER:PASSWORD@127.0.0.1:5432/checkrkn_db?sslmode=disable"
    server:
      listen_addr: "127.0.0.1:8080"

Start against a disposable database clone or a backed-up test database first. The server applies pending schema migrations at startup:

    ./checkrkn-server -config config.yaml

Open:

    http://127.0.0.1:8080/

From a remote workstation, keep the service bound to loopback and use an SSH tunnel:

    ssh -L 8080:127.0.0.1:8080 user@SERVER

Then browse to `http://127.0.0.1:8080/`.

Quick API smoke test:

    curl -fsS http://127.0.0.1:8080/api/v1/public/dashboard/overview
    curl -fsS 'http://127.0.0.1:8080/api/v1/public/dashboard/timeseries?range=24h'
    curl -fsS 'http://127.0.0.1:8080/api/v1/public/dashboard/verdicts?range=24h'
    curl -fsS 'http://127.0.0.1:8080/api/v1/public/dashboard/providers?range=24h'
    curl -fsS 'http://127.0.0.1:8080/api/v1/public/dashboard/comparison?range=24h'
    curl -fsS 'http://127.0.0.1:8080/api/v1/public/dashboard/analytics?from=2026-12-01T00:00:00Z&to=2026-12-22T00:00:00Z&bucket=6+hours'

## HTTP security headers

The server applies:
- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Referrer-Policy: strict-origin-when-cross-origin`
- `Permissions-Policy: camera=(), microphone=(), geolocation=()`
- Content Security Policy restricting scripts and connections to same-origin resources, denying objects/frames and limiting form actions.
- `Cache-Control: no-store` as a default; public dashboard API handlers set their own short-lived cache policy.

The CSP permits inline style attributes because the frontend adjusts chart bar widths at runtime. Scripts remain same-origin. Revisit this policy if frontend behavior changes.

## Public deployment

Do not expose the listener directly to the internet. Use a TLS reverse proxy and apply rate limiting to the public dashboard API. Keep PostgreSQL private and restrict access to the server host. The server currently applies schema migrations at startup, so a separate read-only database role is not suitable for this binary without an architectural change.

Example Nginx fragment (put `limit_req_zone` in the `http` context; configure certificates and TLS separately):

```nginx
limit_req_zone $binary_remote_addr zone=dashboard_api:10m rate=5r/s;

server {
    listen 443 ssl http2;
    server_name research.example.org;

    location ^~ /api/v1/public/dashboard/ {
        limit_req zone=dashboard_api burst=20 nodelay;
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

If the proxy is behind another proxy or NAT, configure trusted client-IP handling deliberately; otherwise all requests may share the proxy's source address for rate limiting. Do not trust arbitrary client-supplied forwarding headers.

## Verification and acceptance checklist

- [x] Frontend embedded in the server binary.
- [x] Aggregate API endpoints and fixed range validation.
- [x] Browser security headers.
- [x] Automated handler tests for JSON output, bounded ranges, embedded page and privacy-field absence.
- [x] SQL integration tests for public aggregate queries and single-agent cohort inclusion are present.
- [x] CI #217 passed after the test formatting/cleanup fix (2026-12-22).
- [ ] Run the integration tests against the operator's intended PostgreSQL/TimescaleDB version and database.
- [ ] Preview the UI with real, representative data and inspect empty/sparse-data behavior.
- [ ] Verify API response bodies contain no identifying fields using the real database.
- [ ] Validate SQL query plans and latency at expected data volume.
- [ ] Deploy behind TLS and rate limiting; verify external exposure and proxy client-IP handling.

## Interpretation

All displayed verdicts are measurements or heuristics. A timeout, DNS error, provider-level correlation or classifier result is not proof of intentional blocking. Time ranges use server-side measurement/receive timestamps as implemented by the API. Public aggregate data should be treated as research telemetry, not a privacy-preserving or authoritative censorship registry.


## Extended temporal and provider analytics

The public dashboard also exposes two filtered aggregate endpoints:

| Endpoint | Data |
| --- | --- |
| `GET /api/v1/public/dashboard/analytics/heatmap?from=...&to=...&provider=...` | A fixed 7×24 grid of measurement and anomaly counts by UTC weekday/hour. Empty cells are returned as zeroes. |
| `GET /api/v1/public/dashboard/analytics/provider-anomalies?from=...&to=...&provider=...` | Per-provider measurement count, non-OK anomaly count, anomaly percentage and most frequent non-OK verdict. |

Both endpoints use the same validated date/time and provider filters as the time-series analytics. Heatmap dimensions are fixed at 168 cells. Provider anomaly output is capped at 100 provider groups. A non-OK verdict is an analytical anomaly category, not proof of intentional blocking. These endpoints return aggregates and provider labels only; they do not return agent IDs, hostnames, target addresses or raw observations. The dashboard explicitly uses UTC for weekday/hour grouping.
