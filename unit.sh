PROJECT_DIR="$(realpath ~/CheckRKNTools)"
SERVICE_USER="$(id -un)"

sudo tee /etc/systemd/system/checkrkn-server.service >/dev/null <<EOF
[Unit]
Description=CheckRKNTools Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${SERVICE_USER}
Group=${SERVICE_USER}
WorkingDirectory=${PROJECT_DIR}
ExecStart=${PROJECT_DIR}/checkrkn-server -config ${PROJECT_DIR}/config.yaml
Restart=on-failure
RestartSec=5
KillSignal=SIGINT
TimeoutStopSec=30
NoNewPrivileges=true
PrivateTmp=true
UMask=0077

[Install]
WantedBy=multi-user.target
EOF
