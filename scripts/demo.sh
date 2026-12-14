#!/usr/bin/env bash
# End-to-end demo: starts 3 test backends and the balancer, sends traffic,
# makes one backend unhealthy, brings it back, prints /stats, then shuts
# everything down with SIGTERM.
#
#   ./scripts/demo.sh                       # round-robin
#   ALGO=weighted-round-robin ./scripts/demo.sh
set -euo pipefail

cd "$(dirname "$0")/.."
ALGO="${ALGO:-round-robin}"
BIN=./bin
TMP="$(mktemp -d)"
PIDS=()

cleanup() {
  for pid in "${PIDS[@]}"; do kill "$pid" 2>/dev/null || true; done
  wait 2>/dev/null || true
  rm -rf "$TMP"
}
trap cleanup EXIT

say() { printf '\n\033[1;36m== %s\033[0m\n' "$*"; }

wait_for() { # wait_for URL
  for _ in $(seq 50); do curl -fs -o /dev/null "$1" && return 0; sleep 0.1; done
  echo "timed out waiting for $1" >&2; exit 1
}

say "Building"
go build -o "$BIN/go-balancer" .
go build -o "$BIN/testserver" ./cmd/testserver

# Same backends as config.yaml, but health checks every second so the
# demo doesn't have to wait 10s for state changes.
cat > "$TMP/config.yaml" <<YAML
port: 8080
stats_port: 8081
algorithm: "$ALGO"
health_check: { interval_seconds: 1, timeout_seconds: 1, path: "/health" }
backends:
  - { url: "http://localhost:9001", weight: 3 }
  - { url: "http://localhost:9002", weight: 1 }
  - { url: "http://localhost:9003", weight: 1 }
YAML

say "Starting backends on 9001-9003"
for port in 9001 9002 9003; do
  "$BIN/testserver" -port="$port" 2>"$TMP/backend-$port.log" &
  PIDS+=($!)
done
for port in 9001 9002 9003; do wait_for "http://localhost:$port/health"; done

say "Starting go-balancer ($ALGO)"
"$BIN/go-balancer" -config="$TMP/config.yaml" 2>"$TMP/lb.log" &
LB_PID=$!
PIDS+=("$LB_PID")
wait_for "http://localhost:8081/stats"

say "10 requests through :8080"
for _ in $(seq 10); do curl -s http://localhost:8080/; done

say "Making 9002 unhealthy (POST /toggle), waiting for a health check"
curl -s -X POST http://localhost:9002/toggle
sleep 1.5
for _ in $(seq 4); do curl -s http://localhost:8080/; done

say "Bringing 9002 back"
curl -s -X POST http://localhost:9002/toggle
sleep 1.5
for _ in $(seq 3); do curl -s http://localhost:8080/; done

say "GET :8081/stats"
curl -s http://localhost:8081/stats

say "Sending SIGTERM to the balancer (graceful shutdown)"
kill -TERM "$LB_PID"
wait "$LB_PID" || true

say "Balancer log"
cat "$TMP/lb.log"
