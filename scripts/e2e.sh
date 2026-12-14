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

"$WORK/server" jobs create --config "$WORK/server.yaml" --ips 1.1.1.1,8.8.8.8 \
  --profile standard --domain one.one.one.one

# One manual job and one scheduled job must both complete.
for _ in $(seq 48); do
  jobs="$("$WORK/server" jobs list --config "$WORK/server.yaml")"
  if [[ "$(awk '$3 == "completed"' <<<"$jobs" | wc -l)" -ge 2 ]]; then
    echo "$jobs"
    exit 0
  fi
  sleep 5
done
echo "$jobs"
echo 'jobs did not complete in time' >&2
exit 1
