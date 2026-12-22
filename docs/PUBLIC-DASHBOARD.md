# Public research dashboard

The CheckRKNTools server serves a read-only public research dashboard at `/` and aggregate JSON endpoints under `/api/v1/public/dashboard/`.

## Endpoints

- `GET /api/v1/public/dashboard/overview` — aggregate scan, result, active-agent and recent anomaly counters.
- `GET /api/v1/public/dashboard/timeseries?range=24h|7d|30d` — bounded measurement and anomaly time buckets.
- `GET /api/v1/public/dashboard/verdicts?range=24h|7d|30d` — verdict counts.
- `GET /api/v1/public/dashboard/providers?range=24h|7d|30d` — provider scan aggregates.
- `GET /api/v1/public/dashboard/comparison?range=24h|7d|30d` — provider-level verdict comparison with distinct-agent suppression.

The public API is read-only. It does not expose agent identifiers, names, hostnames, public IP addresses, target IP addresses, raw observations, job specifications, enrollment data, credentials, or failure details. Provider groups with fewer than three distinct agents are suppressed. The overview's active-agent count is an aggregate count of active agents seen in the last 24 hours.

## Deployment

The dashboard is embedded in the `checkrkn-server` binary and is served by the existing HTTP listener. No separate frontend runtime, database, or public database listener is required. The server applies restrictive browser security headers (CSP, frame denial, referrer policy and permissions policy). The stylesheet policy permits inline style attributes because the chart bars use measured widths; scripts remain restricted to same-origin files. Put the API listener behind a TLS reverse proxy and expose only HTTPS.

Example Nginx configuration (place `limit_req_zone` in the `http` context):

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

Apply request-rate limits at the reverse proxy before exposing the service publicly. Keep the PostgreSQL listener private and use a database role limited to the application's required operations. The current server process applies schema migrations at startup, so a separate read-only database role is not yet suitable for the existing server binary.

## Interpretation

Verdicts are measurements and heuristics, not proof of intentional blocking. Time ranges use server-side receive timestamps. Provider suppression is a basic aggregation threshold, not a formal anonymity guarantee. Review publication policy and aggregation thresholds before advertising the portal as an anonymized dataset.


## Provider-level vantage comparison

`GET /api/v1/public/dashboard/comparison?range=24h|7d|30d` returns classified measurement aggregates grouped by the provider label recorded with each scan. It is intended for coarse comparison of outcomes across network vantage cohorts, not attribution of an individual connection.

Privacy suppression is applied at two levels:
- A provider cohort must contain at least three distinct non-null agent IDs in the selected period.
- A provider/verdict bucket is returned only when at least three distinct agents contributed that verdict.

The response contains provider label, verdict, distinct-agent count, measurement count and the verdict's share of classified measurements for that provider. It does not contain agent IDs, hostnames, source addresses, target addresses or raw observations. This threshold reduces small-cohort disclosure but is not a formal anonymity guarantee; provider labels and cohort sizes can still be identifying in sparse deployments.


## Aggregate suppression across public charts

The public time series and verdict distribution now require at least three distinct, non-null agents in each published time bucket or verdict group. Results are joined to their parent scan to establish the contributing agent cohort; measurements without an associated agent are excluded from these public aggregates.

This is a small-cohort disclosure reduction, not formal anonymity. A provider label, rare verdict, or combination of public values may still be identifying in a sparse deployment. The public dashboard should be treated as aggregate research telemetry, not as a privacy-preserving publication guarantee.
