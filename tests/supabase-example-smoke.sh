#!/usr/bin/env bash
set -euo pipefail

# End-to-end verification of docs/supabase-example.md against a disposable
# TLS-enabled PostgreSQL server, real dbraft binary, age, and rclone.

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/dbraft-supabase-example-XXXXXX")"
PG_DATA="$WORK_DIR/pgdata"
PG_RUN="$WORK_DIR/pgrun"
REMOTE_DIR="$WORK_DIR/remote"
SECRETS_DIR="$WORK_DIR/secrets"

cleanup() {
  if [ -d "$PG_DATA" ] && [ -f "$PG_DATA/postmaster.pid" ]; then
    if [ "$(id -u)" -eq 0 ]; then
      su - postgres -c "$PG_BIN/pg_ctl -D '$PG_DATA' -m immediate stop" >/dev/null 2>&1 || true
    else
      "$PG_BIN/pg_ctl" -D "$PG_DATA" -m immediate stop >/dev/null 2>&1 || true
    fi
  fi
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

PG_BIN="$(dirname "$(command -v pg_ctl || find /usr/lib/postgresql -name pg_ctl 2>/dev/null | sort -V | tail -n 1)")"
export PATH="$PG_BIN:$PATH"

mkdir -p "$PG_DATA" "$PG_RUN" "$REMOTE_DIR" "$SECRETS_DIR"
chmod 700 "$SECRETS_DIR"

# Generate self-signed CA and localhost TLS certificate.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 \
  -keyout "$SECRETS_DIR/ca.key" -out "$SECRETS_DIR/ca.crt" \
  -subj "/CN=dbraft-supabase-example-ca" >/dev/null 2>&1
openssl req -newkey rsa:2048 -nodes \
  -keyout "$SECRETS_DIR/server.key" -out "$SECRETS_DIR/server.csr" \
  -subj "/CN=127.0.0.1" >/dev/null 2>&1
cat > "$SECRETS_DIR/server.ext" <<'EOF'
subjectAltName=IP:127.0.0.1,DNS:localhost
EOF
openssl x509 -req -in "$SECRETS_DIR/server.csr" \
  -CA "$SECRETS_DIR/ca.crt" -CAkey "$SECRETS_DIR/ca.key" -CAcreateserial \
  -out "$SECRETS_DIR/server.crt" -days 1 -extfile "$SECRETS_DIR/server.ext" >/dev/null 2>&1
chmod 600 "$SECRETS_DIR/server.key"

PG_PORT="5432"
SOURCE_ENGINE="supabase"
if ! python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",5432)); s.close()' 2>/dev/null; then
  PG_PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')"
  SOURCE_ENGINE="postgres"
fi

run_pg() {
  if [ "$(id -u)" -eq 0 ]; then
    su - postgres -c "$*"
  else
    bash -c "$*"
  fi
}

if [ "$(id -u)" -eq 0 ]; then
  chmod 755 "$WORK_DIR"
  chown -R postgres:postgres "$PG_DATA" "$PG_RUN"
fi

run_pg "$PG_BIN/initdb -D '$PG_DATA' -U postgres --auth=scram-sha-256 --pwfile=<(printf 'ownerpass\n') >/dev/null"
cp "$SECRETS_DIR/server.crt" "$SECRETS_DIR/server.key" "$PG_DATA/"
if [ "$(id -u)" -eq 0 ]; then
  chown postgres:postgres "$PG_DATA/server.crt" "$PG_DATA/server.key"
fi
chmod 600 "$PG_DATA/server.key"
cat >> "$PG_DATA/postgresql.conf" <<EOF
listen_addresses = '127.0.0.1'
port = $PG_PORT
unix_socket_directories = '$PG_RUN'
ssl = on
ssl_cert_file = '$PG_DATA/server.crt'
ssl_key_file = '$PG_DATA/server.key'
EOF
cat > "$PG_DATA/pg_hba.conf" <<'EOF'
hostssl all all 127.0.0.1/32 scram-sha-256
local   all all              trust
EOF
run_pg "$PG_BIN/pg_ctl -D '$PG_DATA' -l '$PG_RUN/pg.log' start >/dev/null"

OWNER_PGPASS="$SECRETS_DIR/owner.pgpass"
READER_PGPASS="$SECRETS_DIR/reader.pgpass"
printf "127.0.0.1:%s:*:postgres:ownerpass\n" "$PG_PORT" > "$OWNER_PGPASS"
printf "127.0.0.1:%s:postgres:dbraft_backup_reader:SyntheticReaderPass99\n" "$PG_PORT" > "$READER_PGPASS"
chmod 600 "$OWNER_PGPASS" "$READER_PGPASS"

# Create synthetic fixture table + scoped backup role + empty restore target
PGPASSFILE="$OWNER_PGPASS" PGSSLMODE="verify-full" PGSSLROOTCERT="$SECRETS_DIR/ca.crt" \
  psql -h 127.0.0.1 -p "$PG_PORT" -U postgres -d postgres -v ON_ERROR_STOP=1 <<'SQL'
CREATE TABLE IF NOT EXISTS public.dbraft_drill_items (
  id INTEGER PRIMARY KEY,
  sku TEXT NOT NULL,
  label TEXT NOT NULL
);
TRUNCATE TABLE public.dbraft_drill_items;
INSERT INTO public.dbraft_drill_items (id, sku, label) VALUES
  (1, 'DRILL-001', 'synthetic-alpha'),
  (2, 'DRILL-002', 'synthetic-beta'),
  (3, 'DRILL-003', 'synthetic-gamma');

CREATE ROLE dbraft_backup_reader LOGIN PASSWORD 'SyntheticReaderPass99';
GRANT CONNECT ON DATABASE postgres TO dbraft_backup_reader;
GRANT USAGE ON SCHEMA public TO dbraft_backup_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO dbraft_backup_reader;
GRANT SELECT ON ALL SEQUENCES IN SCHEMA public TO dbraft_backup_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO dbraft_backup_reader;

CREATE DATABASE restore_target;
SQL

# Build or locate dbraft binary
DBRAFT_BIN="${DBRAFT_LOCAL_BINARY:-$ROOT_DIR/dbraft}"
if [ ! -x "$DBRAFT_BIN" ]; then
  DBRAFT_BIN="$WORK_DIR/dbraft"
  (cd "$ROOT_DIR" && go build -o "$DBRAFT_BIN" ./cmd/dbraft)
fi

# Age keypair + manifest key + local rclone remote
age-keygen -o "$SECRETS_DIR/age-identity.txt" >/dev/null 2>&1
chmod 600 "$SECRETS_DIR/age-identity.txt"
AGE_RECIPIENT="$(awk '/^# public key: / {print $4}' "$SECRETS_DIR/age-identity.txt")"
openssl rand -base64 32 > "$SECRETS_DIR/manifest.key"
chmod 600 "$SECRETS_DIR/manifest.key"

cat > "$SECRETS_DIR/rclone.conf" <<'EOF'
[localdrive]
type = local
EOF
chmod 600 "$SECRETS_DIR/rclone.conf"

# Run dbraft check-config, backup (-source supabase), verify, and restore-archive using the scoped reader role
export PGHOST="127.0.0.1"
export PGPORT="$PG_PORT"
export PGUSER="dbraft_backup_reader"
export PGDATABASE="postgres"
export PGPASSFILE="$READER_PGPASS"
export PGSSLROOTCERT="$SECRETS_DIR/ca.crt"
export RCLONE_CONFIG="$SECRETS_DIR/rclone.conf"
export DBRAFT_REMOTE="localdrive:${REMOTE_DIR#/}"
export DBRAFT_AGE_RECIPIENT="$AGE_RECIPIENT"
export DBRAFT_MANIFEST_KEY_FILE="$SECRETS_DIR/manifest.key"

"$DBRAFT_BIN" check-config -source "$SOURCE_ENGINE"
"$DBRAFT_BIN" backup -source "$SOURCE_ENGINE" > "$SECRETS_DIR/backup-result.json"
BACKUP_ID="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d["ID"])' "$SECRETS_DIR/backup-result.json")"
MANIFEST_REMOTE="$(python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(d["Manifest"])' "$SECRETS_DIR/backup-result.json")"
test -n "$BACKUP_ID"
test -n "$MANIFEST_REMOTE"
rclone copyto "$MANIFEST_REMOTE" "$SECRETS_DIR/manifest.age.json"
"$DBRAFT_BIN" verify -manifest "$SECRETS_DIR/manifest.age.json"

# Confirm stored archive is encrypted ciphertext
ARCHIVE_REMOTE="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["Path"])' "$SECRETS_DIR/manifest.age.json")"
rclone cat "$ARCHIVE_REMOTE" | head -n 1 | grep -q '^age-encryption.org/v1$'

"$DBRAFT_BIN" restore-archive \
  -manifest "$SECRETS_DIR/manifest.age.json" \
  -identity "$SECRETS_DIR/age-identity.txt" \
  -output "$SECRETS_DIR/restored.dump"

pg_restore --list "$SECRETS_DIR/restored.dump" >/dev/null

# Restore into isolated empty target database
PGHOST="127.0.0.1" PGPORT="$PG_PORT" PGUSER="postgres" PGDATABASE="restore_target" \
  PGPASSFILE="$OWNER_PGPASS" PGSSLMODE="verify-full" PGSSLROOTCERT="$SECRETS_DIR/ca.crt" \
  pg_restore --single-transaction --exit-on-error --no-owner --no-privileges \
    --table=dbraft_drill_items --dbname="restore_target" "$SECRETS_DIR/restored.dump"

# Verify identical row count (3) and MD5 digest on source and target
VERIFY_SQL="SELECT count(*) || ':' || md5(string_agg(id || ':' || sku || ':' || label, '|' ORDER BY id)) FROM public.dbraft_drill_items;"
SRC_DIGEST="$(PGPASSFILE="$OWNER_PGPASS" PGSSLMODE="verify-full" PGSSLROOTCERT="$SECRETS_DIR/ca.crt" psql -h 127.0.0.1 -p "$PG_PORT" -U postgres -d postgres -XAt -v ON_ERROR_STOP=1 -c "$VERIFY_SQL")"
DST_DIGEST="$(PGPASSFILE="$OWNER_PGPASS" PGSSLMODE="verify-full" PGSSLROOTCERT="$SECRETS_DIR/ca.crt" psql -h 127.0.0.1 -p "$PG_PORT" -U postgres -d restore_target -XAt -v ON_ERROR_STOP=1 -c "$VERIFY_SQL")"

echo "pg_dump version: $(pg_dump --version)"
echo "source digest:   $SRC_DIGEST"
echo "target digest:   $DST_DIGEST"
test "$SRC_DIGEST" = "$DST_DIGEST"
case "$SRC_DIGEST" in
  3:*) ;;
  *) echo "unexpected row count: $SRC_DIGEST" >&2; exit 1 ;;
esac
echo "supabase-example-smoke: PASS"
