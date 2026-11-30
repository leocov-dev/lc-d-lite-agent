#!/bin/sh
# End-to-end: start the management server locally (SQLite in a temp dir,
# embedded broker on a spare port), then run the agent e2e test against it.
set -eu
cd "$(dirname "$0")/.."
server=../../backend/server
tmp=$(mktemp -d)
port=${E2E_HTTP_PORT:-18080}
mport=${E2E_MQTT_PORT:-11883}
admin=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')

(cd "$server" && mise exec -- npm run -s build)
(cd "$server" && PORT=$port MQTT_PORT=$mport MQTT_HOST=127.0.0.1 SQLITE_PATH="$tmp/db.sqlite" \
  ADMIN_TOKEN=$admin PAIRING_SECRET=e2e-secret PUBLIC_BASE_URL=http://127.0.0.1:$port \
  MQTT_PUBLIC_URL=mqtt://127.0.0.1:$mport exec mise exec -- node dist/src/main.js) >"$tmp/server.log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null; rm -rf "$tmp"' EXIT
for _ in $(seq 50); do curl -fs "http://127.0.0.1:$port/api/v1/health" >/dev/null && break; sleep 0.2; done

E2E_BASE_URL=http://127.0.0.1:$port E2E_ADMIN_TOKEN=$admin \
  mise exec -- go test -tags e2e -count=1 -run TestE2E -v ./internal/agent
