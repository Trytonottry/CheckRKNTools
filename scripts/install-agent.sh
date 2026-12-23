#!/usr/bin/env bash
set -Eeuo pipefail

REPO="Trytonottry/CheckRKNTools"
API_BASE="https://api.github.com/repos/${REPO}"
INSTALL_DIR="/usr/local/bin"
CONFIG_DIR="/etc/checkrkntools-agent"
STATE_DIR="/var/lib/checkrkntools-agent"
SERVICE_NAME="checkrkn-agent"
CONFIG_FILE="${CONFIG_DIR}/agent.yaml"
TOKEN_FILE="${STATE_DIR}/enrollment.token"
ALLOW_INSECURE_HTTP=false
FORCE_CONFIG=false
SERVER_URL=""
AGENT_NAME=""
ENROLLMENT_TOKEN=""

usage() {
  cat <<'EOF'
Usage:
  sudo ./install-agent.sh [options]

Options:
  --server-url URL       Public CheckRKNTools API URL
  --name NAME            Agent name (default: hostname)
  --allow-insecure-http  Permit plain HTTP (testing only; requires explicit opt-in)
  --force-config         Replace existing agent.yaml (state is never removed)
  -h, --help             Show this help

The enrollment token is requested interactively and is never placed in shell history.
EOF
}

die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
log() { printf '[%s] %s\n' "$(date '+%H:%M:%S')" "$*"; }

while (($#)); do
  case "$1" in
    --server-url) (($# >= 2)) || die "--server-url requires a value"; SERVER_URL="$2"; shift 2 ;;
    --name) (($# >= 2)) || die "--name requires a value"; AGENT_NAME="$2"; shift 2 ;;
    --allow-insecure-http) ALLOW_INSECURE_HTTP=true; shift ;;
    --force-config) FORCE_CONFIG=true; shift ;;
    -h|--help) usage; exit 0 ;;
    *) die "Unknown option: $1 (use --help)" ;;
  esac
done

[[ $EUID -eq 0 ]] || die "Run as root: sudo $0 ..."
[[ -r /etc/os-release ]] || die "Cannot identify Linux distribution"
[[ "$(uname -s)" == Linux ]] || die "Linux is required"

case "$(uname -m)" in
  aarch64|arm64) GOARCH=arm64 ;;
  x86_64|amd64) GOARCH=amd64 ;;
  *) die "Unsupported architecture: $(uname -m). Supported: amd64, arm64" ;;
esac

for cmd in curl tar sha256sum python3 systemctl install; do
  command -v "$cmd" >/dev/null 2>&1 || die "Missing dependency: $cmd"
done

if [[ -z "$SERVER_URL" ]]; then
  read -r -p "CheckRKNTools API URL (e.g. https://checkrkn.example.org): " SERVER_URL
fi
SERVER_URL="${SERVER_URL%/}"
[[ -n "$SERVER_URL" ]] || die "Server URL is required"

if [[ "$SERVER_URL" == http://* && "$ALLOW_INSECURE_HTTP" != true ]]; then
  die "HTTP is disabled by default. Configure HTTPS or explicitly pass --allow-insecure-http for isolated testing."
fi
[[ "$SERVER_URL" == https://* || ( "$SERVER_URL" == http://* && "$ALLOW_INSECURE_HTTP" == true ) ]] || die "URL must start with https:// (or explicitly enabled http://)"
python3 - "$SERVER_URL" <<'PY'
from urllib.parse import urlsplit
import sys
u = urlsplit(sys.argv[1])
if not u.hostname or u.username or u.password or u.path or u.query or u.fragment:
    raise SystemExit("Server URL must be an origin only: scheme://host[:port]")
try:
    if u.port is not None and not 1 <= u.port <= 65535:
        raise SystemExit("Server URL contains an invalid port")
except ValueError:
    raise SystemExit("Server URL contains an invalid port")
PY

if [[ -z "$AGENT_NAME" ]]; then AGENT_NAME="$(hostname -s)"; fi
[[ "$AGENT_NAME" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$ ]] || die "Invalid agent name; use 1-64 letters, digits, dot, underscore or hyphen"

if [[ -e "$CONFIG_FILE" && "$FORCE_CONFIG" != true ]]; then
  die "$CONFIG_FILE already exists. Review it manually or rerun with --force-config. Existing state will be preserved."
fi

read -r -s -p "One-time enrollment token: " ENROLLMENT_TOKEN
printf '\n'
[[ -n "$ENROLLMENT_TOKEN" ]] || die "Enrollment token cannot be empty"

TMP_DIR="$(mktemp -d)"
cleanup() { unset ENROLLMENT_TOKEN; rm -rf "$TMP_DIR"; }
trap cleanup EXIT

log "Checking API health at ${SERVER_URL}/health"
if ! curl --fail --silent --show-error --connect-timeout 5 --max-time 10 "${SERVER_URL}/health" >/dev/null; then
  die "API health check failed. Verify FRP forwarding, firewall and server listener."
fi

log "Resolving latest GitHub release"
RELEASE_JSON="${TMP_DIR}/release.json"
curl --fail --silent --show-error --retry 3 "${API_BASE}/releases/latest" -o "$RELEASE_JSON"
read -r TAG VERSION < <(python3 - "$RELEASE_JSON" <<'PY'
import json, re, sys
with open(sys.argv[1], encoding="utf-8") as f:
    release = json.load(f)
tag = release.get("tag_name", "")
if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(?:[.-][0-9A-Za-z.-]+)?", tag):
    raise SystemExit("Latest release has an invalid or missing semver tag")
print(tag, tag[1:])
PY
)

ARCHIVE="checkrntools_${VERSION}_agent_linux_${GOARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
log "Downloading ${ARCHIVE}"
curl --fail --location --silent --show-error --retry 3 "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl --fail --location --silent --show-error --retry 3 "${BASE_URL}/SHA256SUMS" -o "${TMP_DIR}/SHA256SUMS"

EXPECTED_HASH="$(python3 - "$TMP_DIR/SHA256SUMS" "$ARCHIVE" <<'PY'
import re, sys
manifest, wanted = sys.argv[1:]
for line in open(manifest, encoding="utf-8"):
    match = re.match(r"^([0-9a-fA-F]{64})\s+\*?(.+?)\s*$", line)
    if match and match.group(2).removeprefix("./") == wanted:
        print(match.group(1).lower())
        break
else:
    raise SystemExit(f"No checksum entry for {wanted}")
PY
)"
printf '%s  %s\n' "$EXPECTED_HASH" "$TMP_DIR/$ARCHIVE" | sha256sum --check --status || die "SHA256 verification failed"

log "Extracting and validating release archive"
tar -xzf "$TMP_DIR/$ARCHIVE" -C "$TMP_DIR"
PACKAGE_DIR="$(find "$TMP_DIR" -mindepth 1 -maxdepth 2 -type f -name checkrkn-agent -printf '%h\n' | head -n1)"
[[ -n "$PACKAGE_DIR" ]] || die "Release archive does not contain checkrkn-agent"
[[ -s "$PACKAGE_DIR/ip_checker" ]] || die "Release archive does not contain ip_checker"
[[ -s "$PACKAGE_DIR/checkrkn-agent.service" ]] || die "Release archive does not contain systemd unit"

log "Creating service account and directories"
getent group checkrkn-agent >/dev/null || groupadd --system checkrkn-agent
id checkrkn-agent >/dev/null 2>&1 || useradd --system --gid checkrkn-agent --home-dir "$STATE_DIR" --no-create-home --shell /usr/sbin/nologin checkrkn-agent
install -d -o checkrkn-agent -g checkrkn-agent -m 0700 "$STATE_DIR" "$STATE_DIR/spool"
install -d -o root -g checkrkn-agent -m 0750 "$CONFIG_DIR"

log "Installing agent binaries"
install -o root -g root -m 0755 "$PACKAGE_DIR/checkrkn-agent" "${INSTALL_DIR}/checkrkn-agent"
install -o root -g root -m 0755 "$PACKAGE_DIR/ip_checker" "${INSTALL_DIR}/ip_checker"

if [[ ! -e "$CONFIG_FILE" || "$FORCE_CONFIG" == true ]]; then
  if [[ -e "$CONFIG_FILE" ]]; then
    cp -a "$CONFIG_FILE" "${CONFIG_FILE}.bak.$(date +%Y%m%d%H%M%S)"
  fi
  cat > "$TMP_DIR/agent.yaml" <<EOF
# Managed by CheckRKNTools install-agent.sh
server:
  url: "$SERVER_URL"

agent:
  name: "$AGENT_NAME"
  enrollment_token_file: "$TOKEN_FILE"
  state_file: "$STATE_DIR/state.json"
  heartbeat_interval: "5m"
  network_poll_interval: "15m"
  job_poll_interval: "30s"
  checker_binary: "${INSTALL_DIR}/ip_checker"
  spool_dir: "$STATE_DIR/spool"
  allow_insecure_http: $ALLOW_INSECURE_HTTP
EOF
  install -o root -g checkrkn-agent -m 0640 "$TMP_DIR/agent.yaml" "$CONFIG_FILE"
fi

if [[ ! -s "$STATE_DIR/state.json" ]]; then
  umask 077
  printf '%s' "$ENROLLMENT_TOKEN" > "$TOKEN_FILE"
  chown checkrkn-agent:checkrkn-agent "$TOKEN_FILE"
  chmod 0600 "$TOKEN_FILE"
else
  log "Existing agent state found; preserving identity and skipping enrollment token installation"
fi

install -o root -g root -m 0644 "$PACKAGE_DIR/checkrkn-agent.service" "/etc/systemd/system/${SERVICE_NAME}.service"
systemctl daemon-reload
systemctl enable "$SERVICE_NAME"
log "Starting agent service"
systemctl restart "$SERVICE_NAME"

sleep 2
if systemctl is-active --quiet "$SERVICE_NAME"; then
  log "Agent service is active"
  systemctl --no-pager --full status "$SERVICE_NAME" || true
  log "Recent logs:"
  journalctl -u "$SERVICE_NAME" -n 20 --no-pager || true
else
  journalctl -u "$SERVICE_NAME" -n 50 --no-pager || true
  die "Agent service failed to start. Configuration and state were preserved for diagnosis."
fi

log "Installation complete. Follow logs with: journalctl -u ${SERVICE_NAME} -f"
