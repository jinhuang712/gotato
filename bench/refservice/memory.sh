#!/usr/bin/env bash
# Measures the goal "Memory per task": the resident memory (RSS) of the
# reference service, idle and after 200 GET /healthz and 200 POST /v1/sessions.
# Prints one JSON object on stdout.
set -euo pipefail

health=200
sessions=200
settle=2

cd "$(dirname "$0")"
tmp=$(mktemp -d)
pid=
cleanup() {
  if [ -n "$pid" ]; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
  rm -rf "$tmp"
}
trap cleanup EXIT

go build -trimpath -ldflags='-s -w' -o "$tmp/refservice" .

# -addr 127.0.0.1:0 takes a free port; the service prints the one it got.
"$tmp/refservice" -addr 127.0.0.1:0 -store "$tmp/store" >"$tmp/out" 2>"$tmp/err" &
pid=$!

addr=
for _ in $(seq 100); do
  addr=$(sed -n 's/^listening //p' "$tmp/out" | head -n 1)
  [ -n "$addr" ] && curl -fs "http://$addr/healthz" >/dev/null 2>&1 && break
  kill -0 "$pid" 2>/dev/null || { echo "refservice exited: $(cat "$tmp/err")" >&2; exit 1; }
  addr=
  sleep 0.1
done
[ -n "$addr" ] || { echo "refservice did not answer /healthz" >&2; exit 1; }
url="http://$addr"

rss_kb() { ps -o rss= -p "$pid" | tr -d ' '; }

sleep "$settle"
idle=$(rss_kb)

for _ in $(seq "$health"); do
  curl -fs "$url/healthz" >/dev/null
done
for _ in $(seq "$sessions"); do
  curl -fs -X POST -H 'Content-Type: application/json' -d '{}' "$url/v1/sessions" >/dev/null
done
sleep "$settle"
loaded=$(rss_kb)

# MB as footprint.sh counts them: 10^6 bytes.
mb() { awk -v k="$1" 'BEGIN { printf "%.1f", k * 1024 / 1e6 }'; }

printf '{"idle_rss_kb": %s, "idle_rss_mb": %s, "loaded_rss_kb": %s, "loaded_rss_mb": %s, "health_requests": %s, "session_requests": %s, "go": "%s", "goos": "%s", "goarch": "%s"}\n' \
  "$idle" "$(mb "$idle")" "$loaded" "$(mb "$loaded")" "$health" "$sessions" \
  "$(go env GOVERSION)" "$(go env GOOS)" "$(go env GOARCH)"
