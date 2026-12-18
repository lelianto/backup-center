#!/usr/bin/env bash
set -euo pipefail

# Self-hosted cron wrapper for encrypted DBRaft backups (#13).
# Usage: /usr/local/bin/dbraft-backup.sh /etc/dbraft/cron.env
#
# Security & reliability properties:
# - Fails closed if the config file is missing or readable by group/others (must be 0600).
# - Prevents overlapping runs using flock(1); exits 75 when a previous backup is still running.
# - Writes encrypted archives only, optionally re-verifies the uploaded manifest, and records
#   the last successful backup ID and UTC timestamp without logging secrets.

umask 077

if [ "$#" -ne 1 ]; then
  echo "Usage: $0 <private-config-file>" >&2
  exit 64
fi

CONFIG_FILE="$1"
if [ ! -f "$CONFIG_FILE" ] || [ -L "$CONFIG_FILE" ]; then
  echo "ERROR: config file must exist as a regular file: $CONFIG_FILE" >&2
  exit 1
fi

PERMS="$(stat -c '%a' "$CONFIG_FILE" 2>/dev/null || stat -f '%Lp' "$CONFIG_FILE")"
case "$PERMS" in
  600|400) ;;
  *)
    echo "ERROR: config file $CONFIG_FILE must have permissions 0600 or 0400 (got $PERMS)" >&2
    exit 1
    ;;
esac

set -a
# shellcheck disable=SC1090
source "$CONFIG_FILE"
set +a

DBRAFT_BIN="${DBRAFT_BIN:-/usr/local/bin/dbraft}"
DBRAFT_SOURCE="${DBRAFT_SOURCE:-postgres}"
DBRAFT_CRON_LOCK_FILE="${DBRAFT_CRON_LOCK_FILE:-/var/lock/dbraft-backup.lock}"
DBRAFT_CRON_LOG_FILE="${DBRAFT_CRON_LOG_FILE:-/var/log/dbraft/backup.log}"
DBRAFT_CRON_STATUS_FILE="${DBRAFT_CRON_STATUS_FILE:-/var/lib/dbraft/last-success.txt}"
DBRAFT_CRON_VERIFY="${DBRAFT_CRON_VERIFY:-1}"

if [ -n "${DBRAFT_RCLONE_CONFIG:-}" ] && [ -z "${RCLONE_CONFIG:-}" ]; then
  export RCLONE_CONFIG="$DBRAFT_RCLONE_CONFIG"
fi

if [ ! -x "$DBRAFT_BIN" ]; then
  echo "ERROR: DBRaft binary not executable: $DBRAFT_BIN" >&2
  exit 1
fi

mkdir -p "$(dirname "$DBRAFT_CRON_LOCK_FILE")" "$(dirname "$DBRAFT_CRON_LOG_FILE")" "$(dirname "$DBRAFT_CRON_STATUS_FILE")"

log() {
  printf '%s [%s] %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$DBRAFT_SOURCE" "$*" >> "$DBRAFT_CRON_LOG_FILE"
}

exec 9>"$DBRAFT_CRON_LOCK_FILE"
if ! flock -n 9; then
  log "SKIP previous backup still holds lock ($DBRAFT_CRON_LOCK_FILE)"
  exit 75
fi

log "START encrypted backup"
START_TS="$(date +%s)"

if ! BACKUP_JSON="$("$DBRAFT_BIN" backup -source "$DBRAFT_SOURCE" 2>>"$DBRAFT_CRON_LOG_FILE")"; then
  log "FAIL backup command exited non-zero"
  exit 1
fi

BACKUP_ID="$(jq -er '.ID' <<<"$BACKUP_JSON")"
BACKUP_MANIFEST="$(jq -er '.Manifest' <<<"$BACKUP_JSON")"
BACKUP_BYTES="$(jq -er '.Bytes' <<<"$BACKUP_JSON")"

if [ "$DBRAFT_CRON_VERIFY" = "1" ]; then
  TMP_MANIFEST="$(mktemp "${TMPDIR:-/tmp}/dbraft-cron-manifest.XXXXXX.json")"
  trap 'rm -f "$TMP_MANIFEST"' EXIT
  rclone cat -- "$BACKUP_MANIFEST" > "$TMP_MANIFEST" 2>>"$DBRAFT_CRON_LOG_FILE"
  if ! "$DBRAFT_BIN" verify -manifest "$TMP_MANIFEST" >/dev/null 2>>"$DBRAFT_CRON_LOG_FILE"; then
    log "FAIL manifest verification failed for backup_id=$BACKUP_ID"
    exit 1
  fi
fi

END_TS="$(date +%s)"
DURATION="$((END_TS - START_TS))"
FINISHED_UTC="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

TMP_STATUS="${DBRAFT_CRON_STATUS_FILE}.tmp.$$"
cat > "$TMP_STATUS" <<EOF
timestamp_utc=$FINISHED_UTC
source=$DBRAFT_SOURCE
backup_id=$BACKUP_ID
bytes=$BACKUP_BYTES
duration_seconds=$DURATION
verified=$DBRAFT_CRON_VERIFY
EOF
mv "$TMP_STATUS" "$DBRAFT_CRON_STATUS_FILE"

log "OK backup_id=$BACKUP_ID bytes=$BACKUP_BYTES duration_seconds=$DURATION verified=$DBRAFT_CRON_VERIFY"
