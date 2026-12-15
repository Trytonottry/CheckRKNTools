#!/usr/bin/env bash
set -uo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR" || exit 1
CONFIG="${CONFIG:-$ROOT_DIR/config.yaml}"
SERVER_BIN="$ROOT_DIR/checkrkn-server"
AGENT_BIN="$ROOT_DIR/checkrkn-agent"

pause() {
    printf '\nPress Enter to continue...'
    read -r _ || true
}

require_config() {
    if [[ ! -f "$CONFIG" ]]; then
        printf 'Config not found: %s\n' "$CONFIG" >&2
        printf 'Copy config.example.yaml to config.yaml and configure database.url.\n' >&2
        return 1
    fi
}

build_control_plane() {
    cd "$ROOT_DIR"
    go build -o "$SERVER_BIN" ./server || return 1
    go build -o "$AGENT_BIN" ./agent || return 1
    printf '\nServer and agent binaries built.\n'
}

create_agent_token() {
    require_config || return
    local name ttl
    read -r -p 'Agent name (e.g. home-isp-01): ' name
    [[ -n "$name" ]] || { echo 'Name is required.'; return 1; }
    read -r -p 'Token TTL [30m]: ' ttl
    ttl="${ttl:-30m}"
    if [[ ! -x "$SERVER_BIN" ]]; then
        build_control_plane || return 1
    fi
    "$SERVER_BIN" enroll create -config "$CONFIG" --name "$name" --ttl "$ttl"
}

list_agents() {
    require_config || return
    if [[ ! -x "$SERVER_BIN" ]]; then
        build_control_plane || return 1
    fi
    "$SERVER_BIN" agents list -config "$CONFIG"
}

revoke_agent() {
    require_config || return
    local id
    read -r -p 'Agent UUID to revoke: ' id
    [[ -n "$id" ]] || { echo 'Agent ID is required.'; return 1; }
    if [[ ! -x "$SERVER_BIN" ]]; then
        build_control_plane || return 1
    fi
    "$SERVER_BIN" agents revoke -config "$CONFIG" --id "$id"
}


create_scan_job() {
    require_config || return
    local target_file agent_id profile ports domain timeout workers run_timeout
    read -r -p "Target file [ips.txt]: " target_file
    target_file="${target_file:-ips.txt}"
    read -r -p "Target agent UUID (blank = every active agent): " agent_id
    read -r -p "Profile [quick/standard/full] (quick): " profile
    profile="${profile:-quick}"
    read -r -p "Ports [443]: " ports
    ports="${ports:-443}"
    read -r -p "DPI domain [youtube.com]: " domain
    domain="${domain:-youtube.com}"
    read -r -p "TCP timeout [3s]: " timeout
    timeout="${timeout:-3s}"
    read -r -p "Workers [20]: " workers
    workers="${workers:-20}"
    read -r -p "Maximum runtime [30m]: " run_timeout
    run_timeout="${run_timeout:-30m}"
    [[ -x "$SERVER_BIN" ]] || build_control_plane || return 1
    local args=(jobs create --config "$CONFIG" --file "$target_file" --profile "$profile" --ports "$ports" --domain "$domain" --timeout "$timeout" --workers "$workers" --run-timeout "$run_timeout")
    [[ -z "$agent_id" ]] || args+=(--agent-id "$agent_id")
    "$SERVER_BIN" "${args[@]}"
}

list_scan_jobs() {
    require_config || return
    [[ -x "$SERVER_BIN" ]] || build_control_plane || return 1
    "$SERVER_BIN" jobs list --config "$CONFIG"
}

server_status() {
    if command -v systemctl >/dev/null 2>&1; then
        systemctl --no-pager --full status checkrkn-server.service || true
    else
        echo 'systemctl is unavailable.'
    fi
}

start_server() {
    require_config || return
    if [[ ! -x "$SERVER_BIN" ]]; then
        build_control_plane || return 1
    fi
    "$SERVER_BIN" -config "$CONFIG"
}

while true; do
    clear 2>/dev/null || true
    cat <<'BANNER'
╔════════════════════════════════════════════════════════════╗
║                    CheckRKNTools                          ║
║                Control Plane Management                   ║
╠════════════════════════════════════════════════════════════╣
║  BUILD                                                     ║
║   1. Build server and agent                                ║
║                                                            ║
║  AGENT MANAGEMENT                                          ║
║   2. Create one-time enrollment token                      ║
║   3. List registered agents                                ║
║   4. Revoke agent                                          ║
║                                                            ║
║  SCAN JOBS                                                 ║
║   5. Create scan job                                       ║
║   6. List scan jobs                                        ║
║                                                            ║
║  SERVER                                                    ║
║   7. Start API server in foreground                        ║
║   8. Show systemd server status                             ║
║                                                            ║
║   0. Exit                                                  ║
╚════════════════════════════════════════════════════════════╝
BANNER
    printf 'Config: %s\n\n' "$CONFIG"
    read -r -p 'Select action: ' choice || exit 0
    case "$choice" in
        1) build_control_plane; pause ;;
        2) create_agent_token; pause ;;
        3) list_agents; pause ;;
        4) revoke_agent; pause ;;
        5) create_scan_job; pause ;;
        6) list_scan_jobs; pause ;;
        7) start_server; pause ;;
        8) server_status; pause ;;
        0) exit 0 ;;
        *) echo 'Unknown option.'; pause ;;
    esac
done
