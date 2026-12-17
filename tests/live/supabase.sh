#!/usr/bin/env bash
# Supabase live test. Requires the env documented for postgres.sh. Use a direct
# connection or the session pooler on port 5432, never the transaction pooler.
set -Eeuo pipefail
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=tests/live/lib.sh
source "$script_dir/lib.sh"

live_require_env PGPORT
[[ "$PGPORT" == "5432" ]] || live_die "Supabase requires the direct connection or session pooler on port 5432 (not 6543)"

export DBRAFT_LIVE_SOURCE=supabase DBRAFT_LIVE_PROVIDER=supabase
exec bash "$script_dir/postgres.sh"
