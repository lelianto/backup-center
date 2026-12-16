#!/usr/bin/env bash
set -Eeuo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
fixture="$(mktemp -d)"
container=""
cleanup() {
  if [[ -n "$container" ]]; then
    docker rm -f "$container" >/dev/null
  fi
  rm -rf "$fixture"
}
trap cleanup EXIT

cat >"$fixture/Caddyfile" <<'EOF'
import /fixture/trigger.caddy
import /fixture/managed-trigger.caddy

:18081 {
	bind 127.0.0.1
	@authorized header Authorization "Bearer synthetic-test-token"
	respond @authorized 202
	respond 401
}
EOF

cp "$root/deploy/sendmq-trigger.caddy" "$fixture/trigger.caddy"
cp "$root/deploy/managed-trigger.caddy" "$fixture/managed-trigger.caddy"
container="$(docker run --rm -d -p 127.0.0.1::18080 \
  -p 127.0.0.1::18082 \
  -e DBRAFT_PUBLIC_HOST=:18080 -e DBRAFT_WORKER_UPSTREAM=127.0.0.1:18081 \
  -e DBRAFT_MANAGED_PUBLIC_HOST=:18082 -e DBRAFT_DASHBOARD_UPSTREAM=127.0.0.1:18081 \
  -v "$fixture:/fixture:ro" caddy:2-alpine caddy run --config /fixture/Caddyfile)"
origin="http://$(docker port "$container" 18080/tcp)"
status() {
  curl -sS --max-time 2 -o /dev/null -w '%{http_code}' "$@"
}
for _ in {1..50}; do
  if [[ "$(status "$origin/" 2>/dev/null)" == 404 ]]; then break; fi
  sleep 0.1
done

auth='Authorization: Bearer synthetic-test-token'
delivery='X-SendMQ-Delivery-Id: synthetic-delivery'
[[ "$(status -H "$auth" "$origin/backup")" == 404 ]]
[[ "$(status -H "$auth" "$origin/manage/history")" == 404 ]]
[[ "$(status -X POST -H "$auth" -H 'Idempotency-Key: manual-id' "$origin/backup")" == 404 ]]
[[ "$(status -X POST -H "$auth" -H "$delivery" "$origin/manage/recovery")" == 404 ]]
[[ "$(status -X POST -H "$delivery" "$origin/backup")" == 401 ]]
[[ "$(status -X POST -H "$auth" -H "$delivery" "$origin/backup")" == 202 ]]
managed="http://$(docker port "$container" 18082/tcp)"
managed_path="/api/delivery/managed-00000000-0000-0000-0000-000000000000"
[[ "$(status -H "$auth" "$managed$managed_path")" == 404 ]]
[[ "$(status -X POST -H "$auth" -H "$delivery" "$managed/api/manage")" == 404 ]]
[[ "$(status -X POST -H "$auth" "$managed$managed_path")" == 404 ]]
[[ "$(status -X POST -H "$auth" -H "$delivery" "$managed$managed_path")" == 202 ]]
printf 'SendMQ trigger routing and public/private route isolation passed.\n'
