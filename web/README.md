# CheckRKNTools Web

Node.js public website and same-origin gateway for the CheckRKNTools public research dashboard.

## Responsibilities

- Serves the project website and dashboard frontend.
- Proxies only `/api/v1/public/dashboard/*` to the Go server.
- Does not connect to PostgreSQL/TimescaleDB.
- Does not proxy agent enrollment, job, report, or administrative API routes.
- Uses Node.js built-in modules; no runtime npm dependencies.

## Requirements

- Node.js 22 or newer.
- CheckRKNTools Go server listening on a private interface, normally `127.0.0.1:8080`.

## Local run

From the repository root:

```sh
cd web
npm test
GO_API_ORIGIN=http://127.0.0.1:8080 HOST=127.0.0.1 PORT=3000 npm start
```

Open `http://127.0.0.1:3000`. The public research dashboard is at `/dashboard/`.

## Configuration

| Variable | Default | Description |
|---|---|---|
| `HOST` | `127.0.0.1` | Bind address. Keep loopback behind a local TLS reverse proxy. |
| `PORT` | `3000` | HTTP listen port. |
| `GO_API_ORIGIN` | `http://127.0.0.1:8080` | Private Go server origin. |

## Production topology

```text
Internet
   |
TLS reverse proxy (Nginx/Caddy; rate limit public API)
   |
Node.js web :3000 (loopback)
   |  /api/v1/public/dashboard/*
Go checkrkn-server :8080 (loopback)
   |
PostgreSQL / TimescaleDB (private)
```

The Go server remains the sole owner of measurements, agents, jobs, migrations and database access. Do not expose its listener directly to the Internet. Node.js is not a security boundary for the Go agent API: keep the Go listener private and allow only the local web gateway and trusted administration paths to reach it.

## systemd

Install the repository under `/opt/CheckRKNTools`, create a dedicated unprivileged `checkrkn-web` account, and install `deploy/checkrkntools-web.service`. Put overrides in `/etc/checkrkntools/web.env`:

```ini
HOST=127.0.0.1
PORT=3000
GO_API_ORIGIN=http://127.0.0.1:8080
```

Then:

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now checkrkntools-web
curl -fsS http://127.0.0.1:3000/healthz
```

Configure TLS and rate limiting at the reverse proxy. Do not publish port 3000 directly.
