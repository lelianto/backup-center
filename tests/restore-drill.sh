#!/usr/bin/env bash
set -Eeuo pipefail
trap 'printf "Restore drill failed at line %s\n" "$LINENO" >&2' ERR

repo_dir="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$(pg_config --bindir):$PATH"
for tool in initdb pg_ctl pg_dump pg_restore psql openssl age age-keygen rclone jq curl python3; do
  command -v "$tool" >/dev/null
done
umask 077
fixture="$(mktemp -d "${TMPDIR:-/tmp}/dbraft-drill-XXXXXXXX")"
worker_pid=""
cleanup() {
  if [[ -n "$worker_pid" ]]; then
    kill "$worker_pid" 2>/dev/null || true
    wait "$worker_pid" 2>/dev/null || true
  fi
  if [[ -f "$fixture/pg/postmaster.pid" ]]; then
    pg_ctl -D "$fixture/pg" -m immediate -w stop >/dev/null || true
  fi
  rm -rf "$fixture"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

reserve_ports() {
  python3 - <<'PY'
from socket import AF_INET, SOCK_STREAM, socket

with socket(AF_INET, SOCK_STREAM) as database, socket(AF_INET, SOCK_STREAM) as worker:
    database.bind(("127.0.0.1", 0))
    worker.bind(("127.0.0.1", 0))
    print(database.getsockname()[1], worker.getsockname()[1])
PY
}

read -r postgres_port worker_port < <(reserve_ports)
unset PGSERVICE PGSERVICEFILE PGPASSWORD PGHOSTADDR PGOPTIONS
# Keep the worker on the disposable fixture even when invoked from a configured shell.
unset DBRAFT_REMOTE DBRAFT_AGE_RECIPIENT DBRAFT_MANIFEST_KEY_FILE DBRAFT_MANIFEST_KEYRING_FILE DBRAFT_SOURCE \
  DBRAFT_WORKER_TOKEN DBRAFT_MANAGEMENT_TOKEN DBRAFT_STATE_DIR DBRAFT_LISTEN_ADDR
export PGHOST=127.0.0.1 PGPORT="$postgres_port" PGUSER=backup_fixture PGDATABASE=postgres
export PGSSLMODE=verify-full PGCONNECT_TIMEOUT=3
export PGSSLROOTCERT="$fixture/pg/server.crt" PGPASSFILE="$fixture/pgpass"
touch "$PGPASSFILE"
initdb --pgdata="$fixture/pg" --username="$PGUSER" --auth-host=trust --auth-local=trust --no-locale >/dev/null
printf '%s\n' 'hostssl backup_source drill_reader 127.0.0.1/32 scram-sha-256' \
  'host all drill_reader 127.0.0.1/32 reject' >"$fixture/reader-hba.conf"
cat "$fixture/pg/pg_hba.conf" >>"$fixture/reader-hba.conf"
mv "$fixture/reader-hba.conf" "$fixture/pg/pg_hba.conf"
openssl req -new -x509 -newkey rsa:2048 -nodes -days 1 -subj '/CN=127.0.0.1' \
  -addext 'subjectAltName=IP:127.0.0.1' -out "$PGSSLROOTCERT" -keyout "$fixture/pg/server.key" \
  2>"$fixture/openssl.log"
pg_ctl -D "$fixture/pg" -l "$fixture/postgres.log" \
  -o "-p $PGPORT -c listen_addresses=127.0.0.1 -c unix_socket_directories= -c ssl=on" -w start >/dev/null
psql -X -v ON_ERROR_STOP=1 -c 'CREATE DATABASE backup_source' -c 'CREATE DATABASE restore_target' >/dev/null
export PGDATABASE=backup_source
expected='1:restore-check|2:second-fixture-row'
psql -X -v ON_ERROR_STOP=1 \
  -c 'CREATE TABLE drill_rows (id integer PRIMARY KEY, value text NOT NULL)' \
  -c "INSERT INTO drill_rows VALUES (1, 'restore-check'), (2, 'second-fixture-row')" >/dev/null
reader_password="$(openssl rand -hex 24)"
psql -X -v ON_ERROR_STOP=1 -v "reader_password=$reader_password" >/dev/null <<'SQL'
CREATE ROLE drill_reader LOGIN PASSWORD :'reader_password';
GRANT CONNECT ON DATABASE backup_source TO drill_reader;
GRANT USAGE ON SCHEMA public TO drill_reader;
GRANT SELECT ON TABLE drill_rows TO drill_reader;
SQL
printf '127.0.0.1:%s:backup_source:drill_reader:%s\n' "$PGPORT" "$reader_password" >"$PGPASSFILE"
unset reader_password
export PGUSER=drill_reader
[[ "$(psql -XAt -v ON_ERROR_STOP=1 -c 'SELECT current_user')" == "$PGUSER" ]]
if PGHOST=localhost PGHOSTADDR=127.0.0.1 psql -XAt -c 'SELECT 1' >"$fixture/check.log" 2>&1; then
  printf 'Connection accepted a mismatched TLS hostname\n' >&2
  exit 1
fi
grep -F 'does not match host name' "$fixture/check.log" >/dev/null
touch "$fixture/wrong-pgpass"
if PGPASSFILE="$fixture/wrong-pgpass" psql -XwAt -c 'SELECT 1' >"$fixture/check.log" 2>&1; then
  printf 'Connection accepted missing credentials\n' >&2
  exit 1
fi
grep -F 'no password supplied' "$fixture/check.log" >/dev/null

export BACKUP_WORKER_TOKEN="$(openssl rand -hex 32)"
export BACKUP_MANAGEMENT_TOKEN="$(openssl rand -hex 32)"
export BACKUP_SOURCE=postgres BACKUP_STATE_DIR="$fixture/state" BACKUP_LISTEN_ADDR="127.0.0.1:$worker_port"
export BACKUP_MANIFEST_KEY_FILE="$fixture/manifest.key"
export RCLONE_CONFIG="$fixture/rclone.conf" RCLONE_CONFIG_DRILL_TYPE=local
export BACKUP_REMOTE="drill:$fixture/remote"
mkdir "$BACKUP_STATE_DIR"
touch "$RCLONE_CONFIG"
openssl rand -out "$BACKUP_MANIFEST_KEY_FILE" 32
age-keygen -o "$fixture/identity" 2>"$fixture/age.log"
export BACKUP_AGE_RECIPIENT="$(age-keygen -y "$fixture/identity")"
(cd "$repo_dir" && go build -o "$fixture/dbraft" ./cmd/dbraft)
mkfifo "$fixture/worker-parent"
worker_files="$(mktemp -d "$fixture/dbraft-worker-XXXXXXXX")"
TMPDIR="$fixture" DBRAFT_EPHEMERAL_DIR="$worker_files" DBRAFT_SUPERVISED=1 DBRAFT_LISTEN_ADDR=127.0.0.1:0 DBRAFT_STATE_DIR="$fixture/supervised-state" \
  "$fixture/dbraft" serve <"$fixture/worker-parent" >"$fixture/supervised-address" 2>"$fixture/supervised.log" &
worker_pid=$!
exec 9>"$fixture/worker-parent"
for _ in {1..50}; do
  [[ -s "$fixture/supervised-address" ]] && break
  sleep 0.1
done
supervised_address="$(cat "$fixture/supervised-address")"
[[ "$supervised_address" == 127.0.0.1:* ]]
curl -fsS --max-time 5 -H "Authorization: Bearer $BACKUP_MANAGEMENT_TOKEN" \
  "http://$supervised_address/manage/history" | jq -e 'length == 0' >/dev/null
exec 9>&-
for _ in {1..50}; do
  kill -0 "$worker_pid" 2>/dev/null || break
  sleep 0.1
done
if kill -0 "$worker_pid" 2>/dev/null; then
  printf 'Supervised worker stayed alive after its parent stream closed\n' >&2
  exit 1
fi
wait "$worker_pid"
worker_pid=""
[[ ! -e "$worker_files" ]]
manual_remote="drill:$fixture/manual"
DBRAFT_REMOTE="$manual_remote" PGHOST="$fixture/no-database-socket" \
  "$fixture/dbraft" check-config -source postgres
[[ ! -e "$fixture/manual" ]]
if DBRAFT_REMOTE="dbraft-drill-unconfigured:$fixture/manual" \
  "$fixture/dbraft" check-config -source postgres >"$fixture/check.log" 2>&1; then
  printf 'Configuration check accepted an unknown remote\n' >&2
  exit 1
fi
grep -F 'remote missing from the rclone configuration' "$fixture/check.log" >/dev/null
manual_result="$(DBRAFT_REMOTE="$manual_remote" DBRAFT_MANIFEST_KEY_FILE="$BACKUP_MANIFEST_KEY_FILE" \
  "$fixture/dbraft" backup -source postgres)"
manual_name="$(jq -er --arg remote "$manual_remote/" '
  .Path | select(startswith($remote)) | ltrimstr($remote) |
  select(test("^postgres-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{32}[.]age$"))
' <<<"$manual_result")"
# Check that the command returns a matching manifest and can restore its pair.
jq -e --arg name "$manual_name" '.ID == ($name | rtrimstr(".age")) and .Manifest == (.Path + ".json") and .Bytes > 0' \
  <<<"$manual_result" >/dev/null
chmod 0644 "$BACKUP_MANIFEST_KEY_FILE"
if "$fixture/dbraft" restore-archive -manifest "$fixture/manual/$manual_name.json" \
  -identity "$fixture/identity" -output "$fixture/manual.dump" >"$fixture/check.log" 2>&1; then
  printf 'Restore accepted a publicly readable manifest key\n' >&2
  exit 1
fi
grep -F 'private regular file' "$fixture/check.log" >/dev/null
[[ ! -e "$fixture/manual.dump" ]]
chmod 0600 "$BACKUP_MANIFEST_KEY_FILE"
"$fixture/dbraft" restore-archive -manifest "$fixture/manual/$manual_name.json" \
  -identity "$fixture/identity" -output "$fixture/manual.dump" >/dev/null
pg_restore --list "$fixture/manual.dump" | grep -F 'TABLE DATA public drill_rows' >/dev/null
DBRAFT_REMOTE="$manual_remote" "$fixture/dbraft" restore-archive -id "${manual_name%.age}" \
  -identity "$fixture/identity" -output "$fixture/by-id.dump" >/dev/null
cmp "$fixture/manual.dump" "$fixture/by-id.dump"

worker_url="http://$BACKUP_LISTEN_ADDR"
delivery_auth="Authorization: Bearer $BACKUP_WORKER_TOKEN"
management_auth="Authorization: Bearer $BACKUP_MANAGEMENT_TOKEN"

start_worker() {
  "$fixture/dbraft" serve >>"$fixture/worker.log" 2>&1 &
  worker_pid=$!
  for _ in {1..100}; do
    if curl -fsS --max-time 2 -H "$management_auth" "$worker_url/manage/history" >/dev/null 2>&1; then
      return
    fi
    kill -0 "$worker_pid" || break
    sleep 0.1
  done
  cat "$fixture/worker.log" >&2
  return 1
}

stop_worker() {
  kill "$worker_pid"
  wait "$worker_pid" || true
  worker_pid=""
}

delivery_id() {
  local digest
  digest="$(printf '%s' "$1" | openssl dgst -sha256 -r)"
  printf 'smq-%s\n' "${digest%% *}"
}

await_status() {
  local id="$1" want="$2" status
  for _ in {1..150}; do
    status="$(curl -fsS --max-time 2 -H "$delivery_auth" -H "Idempotency-Key: $id" \
      "$worker_url/backup" | jq -er .Status)"
    case "$status" in
      "$want") return ;;
      failed|succeeded) break ;;
    esac
    sleep 0.2
  done
  printf 'Execution %s ended in %s, expected %s\n' "$id" "$status" "$want" >&2
  cat "$fixture/worker.log" >&2
  return 1
}

post_delivery() {
  curl -fsS --max-time 5 -o "$fixture/delivery.json" -w '%{http_code}' -X POST \
    -H "$delivery_auth" -H "X-SendMQ-Delivery-Id: $1" -H "X-SendMQ-Attempt: $2" "$worker_url/backup"
}

await_replay() {
  for _ in {1..25}; do
    if [[ "$(post_delivery "$1" 2)" == 200 ]]; then
      return
    fi
    sleep 0.1
  done
  printf 'Delivery %s never replayed its completed record\n' "$1" >&2
  return 1
}

seed_interrupted() {
  jq -n --arg id "$1" --arg uploadState "$2" \
    '{ID: $id, Status: "running", UploadState: $uploadState, Started: "2026-01-01T00:00:00Z", Finished: "0001-01-01T00:00:00Z"}' \
    >"$BACKUP_STATE_DIR/$1.json"
}

interrupted="$(delivery_id fixture-interrupted)"
seed_interrupted "$interrupted" pending
start_worker
await_status "$interrupted" succeeded
await_replay fixture-interrupted

fresh="$(delivery_id fixture-normal)"
[[ "$(post_delivery fixture-normal 1)" == 202 ]]
await_status "$fresh" succeeded
jq -e '.UploadState == "started"' "$BACKUP_STATE_DIR/$fresh.json" >/dev/null
await_replay fixture-normal
cmp "$fixture/delivery.json" "$BACKUP_STATE_DIR/$fresh.json"
curl -fsS --max-time 5 -H "$management_auth" "$worker_url/manage/backup-freshness?maxAgeSeconds=900" \
  | jq -e --arg id "$fresh" '.status == "fresh" and .id == $id' >/dev/null

original_manifest="$fixture/remote/$fresh.age.json"
cp "$original_manifest" "$fixture/original-manifest.json"
stop_worker
seed_interrupted "$fresh" started
start_worker
await_status "$fresh" succeeded
cmp "$original_manifest" "$fixture/original-manifest.json"
[[ "$(find "$fixture/remote" -type f | wc -l | tr -d ' ')" == 4 ]]

curl -fsS --max-time 15 -X POST -H "$management_auth" "$worker_url/manage/recovery?id=$fresh" \
  | jq -e '.manifest' >"$fixture/verified-manifest.json"
"$fixture/dbraft" restore-archive -manifest "$fixture/verified-manifest.json" \
  -identity "$fixture/identity" -output "$fixture/recovered.dump"
PGUSER=backup_fixture pg_restore --exit-on-error --no-owner --no-privileges --dbname=restore_target "$fixture/recovered.dump"
actual="$(PGUSER=backup_fixture psql -X -At -d restore_target -c "SELECT string_agg(id::text || ':' || value, '|' ORDER BY id) FROM drill_rows")"
[[ "$actual" == "$expected" ]]

cp "$fixture/remote/$fresh.age" "$fixture/fresh-original.age"
printf 'tampered' >>"$fixture/remote/$fresh.age"
[[ "$(curl -sS --max-time 15 -o "$fixture/verify.json" -w '%{http_code}' -X POST \
  -H "$management_auth" "$worker_url/manage/recovery?id=$fresh")" == 422 ]]
mv "$fixture/fresh-original.age" "$fixture/remote/$fresh.age"

mv "$fixture/remote" "$fixture/remote-saved"
touch "$fixture/remote"
[[ "$(post_delivery fixture-storage-failure 1)" == 202 ]]
storage_failed="$(delivery_id fixture-storage-failure)"
await_status "$storage_failed" failed
rm "$fixture/remote"
mv "$fixture/remote-saved" "$fixture/remote"
[[ ! -e "$fixture/remote/$storage_failed.age.json" ]]

pg_ctl -D "$fixture/pg" -m fast -w stop >/dev/null
[[ "$(post_delivery fixture-failure 1)" == 202 ]]
failed="$(delivery_id fixture-failure)"
await_status "$failed" failed
curl -fsS --max-time 5 -H "$management_auth" "$worker_url/manage/alerts" \
  | jq -e --arg id "$failed" '.items | any(.id == $id and .kind == "failed")' >/dev/null
printf 'Restore drill passed. TLS, credentials, replay, freshness, restore, tamper rejection, and failure alerts verified.\n'
