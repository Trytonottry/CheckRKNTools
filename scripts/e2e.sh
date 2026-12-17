#!/usr/bin/env bash
# End-to-end check: server + agent + checker + TimescaleDB.
# Requires TEST_DB_URL and outbound TCP 443.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${TEST_DB_URL:?TEST_DB_URL is required}"

WORK="$(mktemp -d)"
PIDS=()
cleanup() {
  status=$?
  for pid in "${PIDS[@]}"; do kill "$pid" 2>/dev/null || true; done
  if [[ $status -ne 0 ]]; then
    echo '--- server log'; cat "$WORK/server.log" 2>/dev/null || true
    echo '--- agent log'; cat "$WORK/agent.log" 2>/dev/null || true
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT

go build -o "$WORK/ip_checker" .
go build -o "$WORK/server" ./server
go build -o "$WORK/agent" ./agent

echo '9.9.9.9' > "$WORK/scheduled.txt"
cat > "$WORK/server.yaml" <<EOF
database:
  url: "$TEST_DB_URL"
server:
  listen_addr: "127.0.0.1:18080"
  metrics_listen_addr: "127.0.0.1:19091"
job_scheduler:
  enabled: true
  target_file: "scheduled.txt"
  times_utc: ["$(date -u -d '+1 minute' +%H:%M)"]
  profile: "quick"
EOF

"$WORK/server" -config "$WORK/server.yaml" > "$WORK/server.log" 2>&1 &
PIDS+=($!)
for _ in $(seq 30); do
  curl -fs http://127.0.0.1:18080/health >/dev/null && break
  sleep 1
done
curl -fs http://127.0.0.1:18080/health >/dev/null

# Isolate from jobs left queued by earlier test runs sharing TEST_DB_URL.
psql "$TEST_DB_URL" -c "UPDATE scan_jobs SET status='cancelled', completed_at=NOW() WHERE status IN ('queued','leased','running')" >/dev/null

# Stage 3: jobs are default-deny; seed allowlist for e2e targets.
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind cidr --value 1.1.1.1/32 --action allow --list e2e --by e2e
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind cidr --value 8.8.8.8/32 --action allow --list e2e --by e2e
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind cidr --value 9.9.9.9/32 --action allow --list e2e --by e2e
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind domain --value speed.cloudflare.com --action allow --list e2e --by e2e
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind domain --value one.one.one.one --action allow --list e2e --by e2e
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind domain --value example.com --action allow --list e2e --by e2e
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind domain --value youtube.com --action allow --list e2e --by e2e

(umask 077; "$WORK/server" enroll create --config "$WORK/server.yaml" --name "e2e-$$" \
  | grep '^enr_' > "$WORK/enrollment.token")
cat > "$WORK/agent.yaml" <<EOF
server:
  url: "http://127.0.0.1:18080"
agent:
  name: "e2e-$$"
  allow_insecure_http: true
  enrollment_token_file: "$WORK/enrollment.token"
  state_file: "$WORK/state/state.json"
  heartbeat_interval: "10s"
  job_poll_interval: "5s"
  checker_binary: "$WORK/ip_checker"
EOF
"$WORK/agent" -config "$WORK/agent.yaml" > "$WORK/agent.log" 2>&1 &
PIDS+=($!)

# Manual jobs go to every agent that has reported in, so wait for the first heartbeat.
for _ in $(seq 30); do
  [[ "$(psql "$TEST_DB_URL" -tAc "SELECT COUNT(*) FROM agents WHERE last_seen_at IS NOT NULL")" -ge 1 ]] && break
  sleep 1
done

# Target only this run's agent: stale agents from previous runs stay
# 'active' for 24h and would otherwise receive jobs that never complete.
AGENT_ID="$(psql "$TEST_DB_URL" -tAc "SELECT id FROM agents WHERE name = 'e2e-$$' ORDER BY created_at DESC LIMIT 1")"

"$WORK/server" jobs create --config "$WORK/server.yaml" --agent-id "$AGENT_ID" --ips 1.1.1.1,8.8.8.8 \
  --profile standard --domain one.one.one.one \
  --speed-url 'https://speed.cloudflare.com/__down?bytes=1000000' \
  --speed-control-url 'https://speed.cloudflare.com/__down?bytes=1000000'

# One manual job and one scheduled job must both complete.
for _ in $(seq 48); do
  jobs="$("$WORK/server" jobs list --config "$WORK/server.yaml")"
  if [[ "$(awk '$3 == "completed"' <<<"$jobs" | wc -l)" -ge 2 ]]; then
    echo "$jobs"
    query() { psql "$TEST_DB_URL" -tAc "$1"; }
    [[ "$(query "SELECT COUNT(*) FROM results WHERE ip IN ('1.1.1.1','8.8.8.8','9.9.9.9') AND verdict <> ''")" -ge 3 ]]
    [[ "$(query 'SELECT COUNT(*) FROM scans WHERE speed_control_kbps IS NOT NULL')" -ge 1 ]]
    # Target and control are the same URL, so this must not look throttled.
    [[ "$(query 'SELECT COUNT(*) FROM scans WHERE speed_throttled')" -eq 0 ]]
    query "SELECT ip, verdict FROM results ORDER BY time DESC LIMIT 3"
    query 'SELECT speed_target_kbps, speed_control_kbps, speed_throttled FROM scans WHERE speed_control_kbps IS NOT NULL'
    "$WORK/server" analyze vantage --config "$WORK/server.yaml"
    curl -fs http://127.0.0.1:19091/metrics | tee /dev/stderr | grep -q '^checkrkn_jobs{status="completed"}'
    exit 0
  fi
  sleep 5
done
echo "$jobs"
echo 'jobs did not complete in time' >&2
exit 1
