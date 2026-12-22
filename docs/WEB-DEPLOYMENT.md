# Node.js website deployment

The public site runs as a separate unprivileged Node.js process. The Go server remains the only backend and database client.

## Install

1. Install Node.js 22+.
2. Install the CheckRKNTools repository at `/opt/checkrkntools`.
3. Create a system account and make the application files readable:

   ```sh
   sudo useradd --system --home /nonexistent --shell /usr/sbin/nologin checkrkn-web
   sudo chown -R root:root /opt/checkrkntools/web
   sudo -u checkrkn-web node --version
   ```

4. Run tests:

   ```sh
   cd /opt/checkrkntools/web
   sudo -u checkrkn-web npm test
   ```

5. Install the service unit and environment:

   ```sh
   sudo install -d -m 0750 -o root -g checkrkn-web /etc/checkrkntools
   sudo install -m 0644 /opt/checkrkntools/deploy/checkrkntools-web.service /etc/systemd/system/
   sudo tee /etc/checkrkntools/web.env >/dev/null <<'EOF'
HOST=127.0.0.1
PORT=3000
GO_API_ORIGIN=http://127.0.0.1:8080
EOF
   sudo chmod 0640 /etc/checkrkntools/web.env
   sudo chown root:checkrkn-web /etc/checkrkntools/web.env
   ```

6. Enable the service:

   ```sh
   sudo systemctl daemon-reload
   sudo systemctl enable --now checkrkntools-web
   sudo systemctl status checkrkntools-web
   curl -fsS http://127.0.0.1:3000/healthz
   ```

## Reverse proxy

Proxy the public hostname to `http://127.0.0.1:3000`. Terminate TLS and apply rate limiting to `/api/v1/public/dashboard/` at Nginx/Caddy. Do not expose the Go listener or Node.js port directly to the Internet.

Example Nginx locations:

```nginx
location / {
    proxy_pass http://127.0.0.1:3000;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Real-IP $remote_addr;
}

location ^~ /api/v1/public/dashboard/ {
    limit_req zone=dashboard_api burst=20 nodelay;
    proxy_pass http://127.0.0.1:3000;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Real-IP $remote_addr;
}
```

Define `limit_req_zone $binary_remote_addr zone=dashboard_api:10m rate=5r/s;` in the Nginx `http` context. Configure certificate paths, TLS policy and trusted proxy handling separately.
