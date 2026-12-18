#!/usr/bin/env bash
set -Eeuo pipefail

# Live MinIO S3-compatible storage validation (#53).
# Runs against a TLS-enabled MinIO server with a prefix-scoped least-privilege user,
# verifying encrypted backup, direct object inspection (ciphertext only), offline recovery kit,
# empty-target PostgreSQL restore, row/schema/RLS equality, and fail-closed negative paths.

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/dbraft-minio-live-XXXXXX")"

PG_BIN=""
for v in 18 17 16 15 14; do
  if [ -x "/usr/lib/postgresql/$v/bin/initdb" ]; then
    PG_BIN="/usr/lib/postgresql/$v/bin"
    break
  fi
done
if [ -z "$PG_BIN" ]; then
  echo "PostgreSQL server binaries (initdb/pg_ctl) are required" >&2
  exit 1
fi

MINIO_CONTAINER="dbraft-minio-live-$$"
PG_DATA="$WORK_DIR/pgdata"

cleanup() {
  if [ -d "$PG_DATA" ]; then
    su -s /bin/sh postgres -c "$PG_BIN/pg_ctl -D '$PG_DATA' -m immediate stop" >/dev/null 2>&1 || true
  fi
  docker rm -f "$MINIO_CONTAINER" >/dev/null 2>&1 || true
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

chmod 755 "$WORK_DIR"
mkdir -p "$WORK_DIR/tls/CAs" "$WORK_DIR/pgcerts" "$PG_DATA"
chmod 755 "$WORK_DIR/tls" "$WORK_DIR/tls/CAs" "$WORK_DIR/pgcerts"

# 1. Generate TLS CA and server cert for MinIO (127.0.0.1) + PostgreSQL (127.0.0.1).
printf 'subjectAltName=IP:127.0.0.1,DNS:localhost\nextendedKeyUsage=serverAuth\n' > "$WORK_DIR/ext.cnf"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=dbraft-minio-ca \
  -keyout "$WORK_DIR/ca.key" -out "$WORK_DIR/ca.crt" >/dev/null 2>&1
openssl req -new -newkey rsa:2048 -nodes -subj /CN=127.0.0.1 \
  -keyout "$WORK_DIR/tls/private.key" -out "$WORK_DIR/server.csr" >/dev/null 2>&1
openssl x509 -req -days 1 -in "$WORK_DIR/server.csr" -CA "$WORK_DIR/ca.crt" \
  -CAkey "$WORK_DIR/ca.key" -CAcreateserial -extfile "$WORK_DIR/ext.cnf" \
  -out "$WORK_DIR/tls/public.crt" >/dev/null 2>&1
cp "$WORK_DIR/ca.crt" "$WORK_DIR/tls/CAs/ca.crt"
cp "$WORK_DIR/tls/public.crt" "$WORK_DIR/pgcerts/server.crt"
cp "$WORK_DIR/tls/private.key" "$WORK_DIR/pgcerts/server.key"
chmod 644 "$WORK_DIR/ca.crt" "$WORK_DIR/tls/public.crt" "$WORK_DIR/tls/CAs/ca.crt" "$WORK_DIR/pgcerts/server.crt"
chmod 644 "$WORK_DIR/tls/private.key"
chmod 600 "$WORK_DIR/pgcerts/server.key"

# 2. Start disposable TLS-enabled MinIO container on loopback.
MINIO_ROOT_USER="minioadmin"
MINIO_ROOT_PASSWORD="$(openssl rand -hex 20)"
MINIO_PORT="${DBRAFT_MINIO_PORT:-19000}"

docker run -d --rm --name "$MINIO_CONTAINER" \
  -p "127.0.0.1:${MINIO_PORT}:9000" \
  -e "MINIO_ROOT_USER=${MINIO_ROOT_USER}" \
  -e "MINIO_ROOT_PASSWORD=${MINIO_ROOT_PASSWORD}" \
  -v "${WORK_DIR}/tls:/root/.minio/certs:ro" \
  "${DBRAFT_MINIO_IMAGE:-coollabsio/minio:RELEASE.2025-10-15T17-29-55Z}" \
  server /data --address :9000 >/dev/null

for _ in $(seq 1 60); do
  if curl -fsS --cacert "$WORK_DIR/ca.crt" "https://127.0.0.1:${MINIO_PORT}/minio/health/live" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done
curl -fsS --cacert "$WORK_DIR/ca.crt" "https://127.0.0.1:${MINIO_PORT}/minio/health/live" >/dev/null

# 3. Create bucket and a least-privilege prefix-scoped MinIO user using mc container.
APP_ACCESS_KEY="dbraftminioapp"
APP_SECRET_KEY="$(openssl rand -hex 20)"
cat > "$WORK_DIR/policy.json" <<'EOF'
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": ["s3:GetBucketLocation"],
      "Resource": ["arn:aws:s3:::dbraft-minio-test"]
    },
    {
      "Effect": "Allow",
      "Action": ["s3:ListBucket"],
      "Resource": ["arn:aws:s3:::dbraft-minio-test"],
      "Condition": {"StringLike": {"s3:prefix": ["backups/*", "backups"]}}
    },
    {
      "Effect": "Allow",
      "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"],
      "Resource": ["arn:aws:s3:::dbraft-minio-test/backups/*"]
    }
  ]
}
EOF

mkdir -p "$WORK_DIR/mc-cfg/certs/CAs"
cp "$WORK_DIR/ca.crt" "$WORK_DIR/mc-cfg/certs/CAs/ca.crt"
chmod -R 777 "$WORK_DIR/mc-cfg"

docker run --rm --network host \
  -v "${WORK_DIR}/mc-cfg:/tmp/mc-cfg" \
  -v "${WORK_DIR}/policy.json:/tmp/policy.json:ro" \
  --entrypoint /bin/sh \
  "${DBRAFT_MINIO_MC_IMAGE:-bitnamilegacy/minio-client:2025.7.21-debian-12-r3}" -c "
    set -eu
    mc --config-dir /tmp/mc-cfg alias set localminio 'https://127.0.0.1:${MINIO_PORT}' '${MINIO_ROOT_USER}' '${MINIO_ROOT_PASSWORD}' >/dev/null
    mc --config-dir /tmp/mc-cfg mb --ignore-existing localminio/dbraft-minio-test >/dev/null
    mc --config-dir /tmp/mc-cfg admin policy create localminio dbraft-prefix-only /tmp/policy.json >/dev/null
    mc --config-dir /tmp/mc-cfg admin user add localminio '${APP_ACCESS_KEY}' '${APP_SECRET_KEY}' >/dev/null
    mc --config-dir /tmp/mc-cfg admin policy attach localminio dbraft-prefix-only --user '${APP_ACCESS_KEY}' >/dev/null
  "

# 4. Start disposable TLS PostgreSQL instance with source + empty target databases.
PG_PORT="${DBRAFT_MINIO_PG_PORT:-15439}"
PG_PASS="$(openssl rand -hex 16)"
printf '%s\n' "$PG_PASS" > "$WORK_DIR/pgpw"
chmod 644 "$WORK_DIR/pgpw"
mkdir -p "$WORK_DIR/pgrun"
chown -R postgres:postgres "$PG_DATA" "$WORK_DIR/pgcerts" "$WORK_DIR/pgrun"
su -s /bin/sh postgres -c "$PG_BIN/initdb -D '$PG_DATA' -U postgres --auth=scram-sha-256 --pwfile='$WORK_DIR/pgpw'" >/dev/null
cat > "$PG_DATA/postgresql.auto.conf" <<EOF
listen_addresses = '127.0.0.1'
port = ${PG_PORT}
ssl = on
ssl_cert_file = '${WORK_DIR}/pgcerts/server.crt'
ssl_key_file = '${WORK_DIR}/pgcerts/server.key'
unix_socket_directories = '${WORK_DIR}/pgrun'
EOF
chown postgres:postgres "$PG_DATA/postgresql.auto.conf"
su -s /bin/sh postgres -c "$PG_BIN/pg_ctl -D '$PG_DATA' -l '$WORK_DIR/pgrun/pg.log' start" >/dev/null

export PGHOST=127.0.0.1 PGPORT="$PG_PORT" PGUSER=postgres
export PGPASSFILE="$WORK_DIR/pgpass"
printf '127.0.0.1:%s:*:postgres:%s\n' "$PG_PORT" "$PG_PASS" > "$PGPASSFILE"
chmod 600 "$PGPASSFILE"
unset PGPASSWORD
export PGSSLMODE=verify-full PGSSLROOTCERT="$WORK_DIR/ca.crt"
psql -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE minio_src;" -c "CREATE DATABASE minio_dst;" >/dev/null
psql -d minio_src -v ON_ERROR_STOP=1 -f "$ROOT_DIR/tests/live/postgres-fixture.sql" >/dev/null
export PGDATABASE=minio_src

# 5. Build dbraft and configure verified TLS rclone MinIO remote (scoped user).
DBRAFT_BIN="${DBRAFT_TEST_BIN:-$WORK_DIR/dbraft}"
if [ ! -x "$DBRAFT_BIN" ]; then
  (cd "$ROOT_DIR" && go build -o "$DBRAFT_BIN" ./cmd/dbraft)
fi

AGE_ID="$WORK_DIR/age-identity.txt"
age-keygen -o "$AGE_ID" >/dev/null 2>&1
chmod 600 "$AGE_ID"
export DBRAFT_AGE_RECIPIENT="$(awk '/^# public key:/ {print $4}' "$AGE_ID")"
export DBRAFT_MANIFEST_KEY_FILE="$WORK_DIR/manifest.key"
openssl rand -hex 32 > "$DBRAFT_MANIFEST_KEY_FILE"
chmod 600 "$DBRAFT_MANIFEST_KEY_FILE"

export RCLONE_CONFIG="$WORK_DIR/rclone.conf"
export SSL_CERT_FILE="$WORK_DIR/ca.crt"
cat > "$RCLONE_CONFIG" <<EOF
[miniobackup]
type = s3
provider = Minio
env_auth = false
access_key_id = ${APP_ACCESS_KEY}
secret_access_key = ${APP_SECRET_KEY}
endpoint = https://127.0.0.1:${MINIO_PORT}
region = us-east-1
force_path_style = true
no_check_bucket = true
EOF
chmod 600 "$RCLONE_CONFIG"
export DBRAFT_REMOTE="miniobackup:dbraft-minio-test/backups"
rclone lsf "$DBRAFT_REMOTE" >/dev/null

# 6. Check config, run encrypted backup, inspect MinIO object directly, generate Recovery Kit, restore & verify.
"$DBRAFT_BIN" check-config -source postgres >/dev/null
BACKUP_JSON="$("$DBRAFT_BIN" backup -source postgres)"
BACKUP_ID="$(jq -er '.ID' <<<"$BACKUP_JSON")"
BACKUP_PATH="$(jq -er '.Path' <<<"$BACKUP_JSON")"
BACKUP_MANIFEST="$(jq -er '.Manifest' <<<"$BACKUP_JSON")"
test -n "$BACKUP_ID"

# Direct MinIO inspection: verify ciphertext header (no plaintext SQL/PGDMP) and manifest presence.
rclone cat -- "$BACKUP_PATH" | head -n 1 | grep -Fq "age-encryption.org/v1"
rclone cat -- "$BACKUP_MANIFEST" > "$WORK_DIR/manifest.age.json"
"$DBRAFT_BIN" verify -manifest "$WORK_DIR/manifest.age.json" >/dev/null

# Build Offline Recovery Kit from the real verified MinIO manifest.
"$DBRAFT_BIN" recovery-kit -manifest "$WORK_DIR/manifest.age.json" -output "$WORK_DIR/recovery-kit.zip" -engine postgres -verify-signature >/dev/null
test -s "$WORK_DIR/recovery-kit.zip"

# Restore into empty minio_dst database and verify rows/schema/RLS match fixture.
"$DBRAFT_BIN" restore -id "$BACKUP_ID" -identity "$AGE_ID" -target-db minio_dst >/dev/null
psql -d minio_dst -v ON_ERROR_STOP=1 -f "$ROOT_DIR/tests/live/postgres-verify.sql" >/dev/null

# 7. Fail-closed negative checks:
#    a) Populated target database must be rejected.
if "$DBRAFT_BIN" restore -id "$BACKUP_ID" -identity "$AGE_ID" -target-db minio_dst >/dev/null 2>&1; then
  echo "FAIL: restore into populated target unexpectedly succeeded" >&2
  exit 1
fi
#    b) Tampered manifest must fail verification.
jq '.Bytes += 1' "$WORK_DIR/manifest.age.json" > "$WORK_DIR/tampered.json"
if "$DBRAFT_BIN" verify -manifest "$WORK_DIR/tampered.json" >/dev/null 2>&1; then
  echo "FAIL: tampered manifest unexpectedly verified" >&2
  exit 1
fi
#    c) Wrong MinIO secret key must fail closed.
BAD_RCLONE="$WORK_DIR/bad-rclone.conf"
sed "s/${APP_SECRET_KEY}/wrongsecretkey1234567890/" "$RCLONE_CONFIG" > "$BAD_RCLONE"
chmod 600 "$BAD_RCLONE"
if RCLONE_CONFIG="$BAD_RCLONE" "$DBRAFT_BIN" backup -source postgres >/dev/null 2>&1; then
  echo "FAIL: backup with wrong MinIO secret key unexpectedly succeeded" >&2
  exit 1
fi
#    d) Prefix outside policy (other-prefix/) must fail closed.
if DBRAFT_REMOTE="miniobackup:dbraft-minio-test/other-prefix" "$DBRAFT_BIN" backup -source postgres >/dev/null 2>&1; then
  echo "FAIL: backup outside prefix-scoped MinIO policy unexpectedly succeeded" >&2
  exit 1
fi

echo "PASS: live MinIO S3-compatible TLS backup, ciphertext inspection, recovery-kit, empty-target restore, and fail-closed checks passed"
