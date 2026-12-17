#!/usr/bin/env bash
# Failure scenarios: two agents get one manual job each; the server restarts
# mid-job; one agent is killed with SIGKILL and resumes from its JSONL journal.
# Targets are TEST-NET-3 addresses (RFC 5737): nothing answers there, and the
# probes only try to open one TCP connection each. Requires TEST_DB_URL.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${TEST_DB_URL:?TEST_DB_URL is required}"

WORK="$(mktemp -d)"
PIDS=()
cleanup() {
  status=$?
  for pid in "${PIDS[@]}"; do kill "$pid" 2>/dev/null || true; done
  pkill -f "$WORK/ip_checker" 2>/dev/null || true
  if [[ $status -ne 0 ]]; then
    for f in server.log agentA.log agentB.log; do echo "--- $f"; cat "$WORK/$f" 2>/dev/null || true; done
  fi
  rm -rf "$WORK"
}
trap cleanup EXIT
query() { psql "$TEST_DB_URL" -tAc "$1"; }

go build -o "$WORK/ip_checker" .
go build -o "$WORK/server" ./server
go build -o "$WORK/agent" ./agent

cat > "$WORK/server.yaml" <<EOF
database:
  url: "$TEST_DB_URL"
server:
  listen_addr: "127.0.0.1:18081"
EOF
start_server() {
  "$WORK/server" -config "$WORK/server.yaml" >> "$WORK/server.log" 2>&1 &
  SERVER_PID=$!
  PIDS+=($SERVER_PID)
  for _ in $(seq 30); do curl -fs http://127.0.0.1:18081/health >/dev/null && return; sleep 1; done
  echo 'server did not start' >&2; return 1
}
start_server

# Isolate from jobs left queued by earlier test runs sharing TEST_DB_URL.
psql "$TEST_DB_URL" -c "UPDATE scan_jobs SET status='cancelled', completed_at=NOW() WHERE status IN ('queued','leased','running')" >/dev/null

# Stage 3: jobs are default-deny; seed allowlist for the RFC 5737 test range.
"$WORK/server" allowlist add --config "$WORK/server.yaml" --kind cidr --value 203.0.113.0/24 --action allow --list e2e --by e2e

agent_config() { # name
  (umask 077; "$WORK/server" enroll create --config "$WORK/server.yaml" --name "resume-$1-$$" \
    | grep '^enr_' > "$WORK/$1.token")
  cat > "$WORK/$1.yaml" <<EOF
server:
  url: "http://127.0.0.1:18081"
agent:
  name: "resume-$1-$$"
  allow_insecure_http: true
  enrollment_token_file: "$WORK/$1.token"
  state_file: "$WORK/state-$1/state.json"
  spool_dir: "$WORK/spool-$1"
  heartbeat_interval: "10s"
  job_poll_interval: "5s"
  checker_binary: "$WORK/ip_checker"
EOF
}
start_agent() { # name
  "$WORK/agent" -config "$WORK/$1.yaml" >> "$WORK/agent$2.log" 2>&1 &
  echo $!
}
agent_config A; agent_config B
PID_A=$(start_agent A A); PID_B=$(start_agent B B)
PIDS+=($PID_A $PID_B)

for _ in $(seq 30); do
  [[ "$(query "SELECT COUNT(*) FROM agents WHERE name LIKE 'resume-%-$$' AND last_seen_at IS NOT NULL")" -ge 2 ]] && break
  sleep 1
done

TARGETS=$(printf '203.0.113.%d,' $(seq 1 12)); TARGETS=${TARGETS%,}
"$WORK/server" jobs create --config "$WORK/server.yaml" --ips "$TARGETS" \
  --profile quick --timeout 3s --workers 1 --run-timeout 10m
MATCH="spec->'targets' @> '\"203.0.113.12\"'"
[[ "$(query "SELECT COUNT(*) FROM scan_jobs WHERE $MATCH")" -ge 2 ]]

# Wait until agent A has measured something, then kill it hard (with its checker).
for _ in $(seq 60); do
  cat "$WORK"/spool-A/*.partial.jsonl 2>/dev/null | grep -q . && break
  sleep 1
done
SCANNER_PID="$(ps -o pid= --ppid "$PID_A" | awk 'NR == 1 {print $1}')"
[[ -n "$SCANNER_PID" ]] || { echo "scanner child process not found" >&2; exit 1; }
kill -9 "$PID_A"

# The scanner must not outlive its agent, even when the agent receives SIGKILL.
for _ in $(seq 50); do
  state="$(awk '{print $3}' "/proc/$SCANNER_PID/stat" 2>/dev/null || true)"
  [[ -z "$state" || "$state" == "Z" ]] && break
  sleep 0.1
done
state="$(awk '{print $3}' "/proc/$SCANNER_PID/stat" 2>/dev/null || true)"
if [[ -n "$state" && "$state" != "Z" ]]; then
  echo "scanner process $SCANNER_PID survived agent SIGKILL" >&2
  exit 1
fi

before=$(cat "$WORK"/spool-A/*.partial.jsonl | wc -l)
echo "agent A killed after $before journaled results"

# Server outage while agent B is still measuring.
kill "$SERVER_PID"; sleep 4; start_server
PID_A=$(start_agent A A); PIDS+=($PID_A)

for _ in $(seq 120); do
  done_jobs=$(query "SELECT COUNT(*) FROM scan_jobs WHERE $MATCH AND status = 'completed'")
  [[ "$done_jobs" -ge 2 ]] && break
  sleep 3
done
[[ "$done_jobs" -ge 2 ]] || { echo "jobs did not complete: $done_jobs/2" >&2; exit 1; }

grep -q 'resuming job' "$WORK/agentA.log"
# Each agent contributes its own 12 observations for the same targets.
[[ "$(query "SELECT COUNT(DISTINCT scan_id) FROM results WHERE ip = '203.0.113.12'")" -ge 2 ]]
[[ "$(query "SELECT COUNT(DISTINCT agent_id) FROM scans s JOIN results r ON r.scan_id = s.id WHERE r.ip = '203.0.113.1'")" -ge 2 ]]
[[ "$(query "SELECT COUNT(*) FROM results WHERE ip = '203.0.113.1' AND methodology_version <> '' AND observed_at IS NOT NULL")" -ge 2 ]]
echo 'resume scenarios passed'
