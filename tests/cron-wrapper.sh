#!/usr/bin/env bash
set -euo pipefail

# End-to-end test for deploy/cron/dbraft-backup.sh (#13):
# - bash -n syntax validation
# - fails closed on missing or world/group-readable config file
# - prevents overlapping runs with flock
# - executes a real encrypted backup and manifest verification against a disposable SQLite database and local rclone remote

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
SCRIPT="$ROOT_DIR/deploy/cron/dbraft-backup.sh"
WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/dbraft-cron-test-XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

bash -n "$SCRIPT"

# Build dbraft if not supplied.
DBRAFT_BIN="${DBRAFT_TEST_BIN:-$WORK_DIR/dbraft}"
if [ ! -x "$DBRAFT_BIN" ]; then
  (cd "$ROOT_DIR" && go build -o "$DBRAFT_BIN" ./cmd/dbraft)
fi

# Create disposable SQLite DB with synthetic data.
SQLITE_DB="$WORK_DIR/sample.db"
sqlite3 "$SQLITE_DB" "CREATE TABLE orders (id INTEGER PRIMARY KEY, label TEXT NOT NULL); INSERT INTO orders VALUES (1, 'cron-alpha'), (2, 'cron-beta');"

# Create age keypair and local rclone remote.
AGE_ID="$WORK_DIR/age-identity.txt"
age-keygen -o "$AGE_ID" >/dev/null 2>&1
chmod 600 "$AGE_ID"
AGE_RECIPIENT="$(awk '/^# public key:/ {print $4}' "$AGE_ID")"
test -n "$AGE_RECIPIENT"

REMOTE_DIR="$WORK_DIR/remote"
mkdir -p "$REMOTE_DIR"
RCLONE_CONF="$WORK_DIR/rclone.conf"
cat > "$RCLONE_CONF" <<'EOF'
[localcron]
type = local
EOF
chmod 600 "$RCLONE_CONF"

MANIFEST_KEY="$WORK_DIR/manifest.key"
openssl rand -hex 32 > "$MANIFEST_KEY"
chmod 600 "$MANIFEST_KEY"

LOG_FILE="$WORK_DIR/cron.log"
LOCK_FILE="$WORK_DIR/cron.lock"
STATUS_FILE="$WORK_DIR/last-success.txt"
CFG_FILE="$WORK_DIR/backup.env"

cat > "$CFG_FILE" <<EOF
DBRAFT_BIN="$DBRAFT_BIN"
DBRAFT_SOURCE="sqlite"
DBRAFT_SQLITE_PATH="$SQLITE_DB"
DBRAFT_AGE_RECIPIENT="$AGE_RECIPIENT"
DBRAFT_REMOTE="localcron:$REMOTE_DIR"
DBRAFT_RCLONE_CONFIG="$RCLONE_CONF"
DBRAFT_MANIFEST_KEY_FILE="$MANIFEST_KEY"
DBRAFT_CRON_LOCK_FILE="$LOCK_FILE"
DBRAFT_CRON_LOG_FILE="$LOG_FILE"
DBRAFT_CRON_STATUS_FILE="$STATUS_FILE"
DBRAFT_CRON_VERIFY="1"
EOF

# 1. Fail closed when config file has loose permissions (0644).
chmod 644 "$CFG_FILE"
if "$SCRIPT" "$CFG_FILE" >/dev/null 2>&1; then
  echo "FAIL: loose config permissions (0644) should be rejected" >&2
  exit 1
fi

# 2. Succeed with private 0600 config file and verify encrypted backup + status file.
chmod 600 "$CFG_FILE"
"$SCRIPT" "$CFG_FILE"
test -s "$STATUS_FILE"
test -s "$LOG_FILE"
BACKUP_ID="$(awk -F= '$1 == "backup_id" {print $2}' "$STATUS_FILE")"
test -n "$BACKUP_ID"
test -f "$REMOTE_DIR/${BACKUP_ID}.age"
test -f "$REMOTE_DIR/${BACKUP_ID}.age.json"
head -n 1 "$REMOTE_DIR/${BACKUP_ID}.age" | grep -Fq "age-encryption.org/v1"

# Ensure no secret leaked into logs.
SECRET_VALUE="$(cat "$MANIFEST_KEY")"
if grep -Fq "$SECRET_VALUE" "$LOG_FILE"; then
  echo "FAIL: manifest key leaked into cron log" >&2
  exit 1
fi

# 3. Overlap protection: hold flock and verify second run exits with code 75 (skipped) without creating another archive.
BEFORE_COUNT="$(find "$REMOTE_DIR" -maxdepth 1 -name '*.age' | wc -l | tr -d ' ')"
(
  exec 9>"$LOCK_FILE"
  flock -x 9
  set +e
  "$SCRIPT" "$CFG_FILE"
  RC=$?
  set -e
  if [ "$RC" -ne 75 ]; then
    echo "FAIL: expected exit code 75 when lock held, got $RC" >&2
    exit 1
  fi
)
AFTER_COUNT="$(find "$REMOTE_DIR" -maxdepth 1 -name '*.age' | wc -l | tr -d ' ')"
test "$BEFORE_COUNT" = "$AFTER_COUNT"

echo "PASS: cron-wrapper test passed (permissions check, encrypted backup + verify, no secret leak, flock overlap prevention)"
