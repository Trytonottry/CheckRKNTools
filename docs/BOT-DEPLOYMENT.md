# Telegram bot deployment

The Telegram bot is a separate process built from `./bot`. It can run alongside
`checkrkn-server` and uses the existing PostgreSQL/TimescaleDB database. It does
not require a separate database or a second Telegram bot.

Public bot: [@mokerknbot](https://t.me/mokerknbot).

## User commands

In a private chat:

- `/start` and `/help` — show available commands.
- `/connect NAME` — create a one-time enrollment token and installation command.
- `/agents` — list agents owned by the current Telegram account.
- `/agent-revoke AGENT_ID` — revoke an agent owned by the current Telegram account.

Enrollment tokens expire after 30 minutes and can be redeemed once. Each Telegram
account is limited to three active or pending enrollments. Ownership is determined
from Telegram's sender ID; users cannot list or revoke another account's agents.

Administrative scanner commands remain restricted to IDs in `telegram.admins`.

## Build

Build on a machine with the Go version specified in `go.mod`:

```bash
go build -mod=readonly -trimpath -o rkn_bot ./bot
```

Copy the resulting binary to the server, for example:

```bash
sudo install -o root -g checkrkn -m 0750 rkn_bot /opt/CheckRKNTools/rkn_bot
```

The bot reads the shared application configuration. Keep secrets out of the
repository and preserve the existing production configuration.

## systemd

Create `/etc/systemd/system/checkrkn-bot.service`:

```ini
[Unit]
Description=CheckRKNTools Telegram Bot
After=network-online.target checkrkn-server.service
Wants=network-online.target

[Service]
Type=simple
User=checkrkn
Group=checkrkn
WorkingDirectory=/opt/CheckRKNTools
ExecStart=/opt/CheckRKNTools/rkn_bot -config /etc/checkrkntools/config.yaml -interval 0
Restart=always
RestartSec=10
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ProtectHome=true

[Install]
WantedBy=multi-user.target
```

Then enable it:

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now checkrkn-bot
sudo systemctl status checkrkn-bot --no-pager
```

The bot uses the existing database configuration and the existing Telegram token.
Its database store currently performs schema initialization and applies pending
migrations at startup. Deploy the server/schema migration first and retain normal
database backup and rollback procedures.

## Outbound proxy

If the host cannot reach Telegram directly, configure an already available local
HTTP proxy through a systemd drop-in. Example for a proxy listening on
`127.0.0.1:2080`:

```bash
sudo mkdir -p /etc/systemd/system/checkrkn-bot.service.d
sudo tee /etc/systemd/system/checkrkn-bot.service.d/proxy.conf >/dev/null <<'EOF'
[Service]
Environment="HTTPS_PROXY=http://127.0.0.1:2080"
Environment="HTTP_PROXY=http://127.0.0.1:2080"
EOF
sudo systemctl daemon-reload
sudo systemctl restart checkrkn-bot
```

Use the proxy address that is actually available on the host. Do not copy this
example if no local proxy is running. Verify access from the service account and
inspect logs:

```bash
sudo journalctl -u checkrkn-bot -n 50 --no-pager
```

Do not publish Telegram tokens, enrollment tokens, database URLs or proxy
credentials in logs, issue reports or documentation.
