#!/usr/bin/env bash
# Neon live test. Requires the env documented for postgres.sh, with a Neon
# direct endpoint (no -pooler suffix) and port 5432.
set -Eeuo pipefail
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=tests/live/lib.sh
source "$script_dir/lib.sh"

live_require_env PGHOST PGPORT
[[ "$PGPORT" == "5432" ]] || live_die "Neon direct endpoints use port 5432"
case "$PGHOST" in
  *.neon.tech) ;;
  *) live_die "PGHOST must be a Neon direct endpoint (*.neon.tech)" ;;
esac
case "$PGHOST" in
  *-pooler.*) live_die "use the Neon direct endpoint, not the pooled endpoint" ;;
esac

export DBRAFT_LIVE_SOURCE=postgres DBRAFT_LIVE_PROVIDER=neon
exec bash "$script_dir/postgres.sh"
