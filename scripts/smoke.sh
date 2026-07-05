#!/usr/bin/env sh
set -eu

go test ./...
make build-linux

STATE_DIR=$(mktemp -d)
PORT=$(python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
)
BASE="http://127.0.0.1:${PORT}"
SERVER_LOG="${STATE_DIR}/server.log"

cleanup() {
  if [ "${SERVER_PID:-}" ]; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$STATE_DIR"
}
trap cleanup EXIT INT TERM

F2BUI_STATE_DIR="$STATE_DIR" go run ./cmd/f2bui serve -listen "127.0.0.1:${PORT}" >"$SERVER_LOG" 2>&1 &
SERVER_PID=$!

ready=0
for _ in 1 2 3 4 5 6 7 8 9 10; do
  if curl -fsS "$BASE/api/health" >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 0.5
done
if [ "$ready" -ne 1 ]; then
  cat "$SERVER_LOG" >&2 || true
  echo "f2bui server did not become ready" >&2
  exit 1
fi

curl -fsS "$BASE/api/health" | python3 -c 'import json,sys; body=json.load(sys.stdin); assert body["status"] == "ok" and body["service"] == "f2bui"'
curl -fsS "$BASE/" | grep -q '/assets/app.js'
curl -fsS "$BASE/assets/app.js" | grep -q 'Guided Setup'

CODE=$(curl -sS -o /dev/null -w '%{http_code}' "$BASE/api/overview")
if [ "$CODE" != "401" ]; then
  echo "expected unauthenticated /api/overview to return 401, got $CODE" >&2
  exit 1
fi

SETUP_TOKEN=$(F2BUI_STATE_DIR="$STATE_DIR" go run ./cmd/f2bui init-token | awk '{print $3}')
curl -fsS -X POST "$BASE/api/setup/admin" \
  -H 'Content-Type: application/json' \
  -d '{"token":"'"$SETUP_TOKEN"'","username":"admin","password":"correct horse battery staple"}' >/dev/null

SESSION=$(curl -fsS -X POST "$BASE/api/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"correct horse battery staple"}' \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')

curl -fsS "$BASE/api/me" -H "Authorization: Bearer $SESSION" \
  | python3 -c 'import json,sys; assert json.load(sys.stdin)["username"] == "admin"'

curl -fsS "$BASE/api/settings" -H "Authorization: Bearer $SESSION" \
  | python3 -c 'import json,sys; body=json.load(sys.stdin); assert body["diagnostics"]["initialized"] is True; assert "local administrator is not initialized" not in body.get("diagnosticsNextSteps", "")'

echo "runtime smoke passed at $BASE"
