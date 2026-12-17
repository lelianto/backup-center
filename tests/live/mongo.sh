#!/usr/bin/env bash
# Live MongoDB test for self-hosted MongoDB and MongoDB Atlas.
#
# The configured URIs supply connections. Each run creates its own databases.
set -Eeuo pipefail
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=tests/live/lib.sh
source "$script_dir/lib.sh"

live_require_env DBRAFT_MONGO_URI DBRAFT_MONGO_TARGET_URI
live_require_tools mongosh mongodump mongorestore

mongo_run_uri() {
  local uri="$1" run_db="$2" authority path query auth_db
  [[ "$uri" =~ ^(mongodb(\+srv)?://[^/?#]+)(/[^/?#]*)?(\?[^#]*)?$ ]] \
    || live_die "invalid MongoDB connection URI"
  authority="${BASH_REMATCH[1]}"
  path="${BASH_REMATCH[3]}"
  query="${BASH_REMATCH[4]}"
  case "$uri" in
    *\"*|*\\*|*$'\n'*|*$'\r'*) live_die "invalid character in MongoDB connection URI" ;;
  esac
  # Keep the original authentication database when replacing the URI path.
  if [[ "$authority" == *@* && ! "${query,,}" =~ [\?\&]authsource= ]]; then
    [[ "$authority" != mongodb+srv://* ]] \
      || live_die "set an explicit authSource for an authenticated MongoDB SRV URI"
    auth_db="${path#/}"
    auth_db="${auth_db:-admin}"
    [[ "$auth_db" =~ ^[A-Za-z0-9_.%\$-]+$ ]] \
      || live_die "set an explicit authSource for this MongoDB URI"
    query="${query:+$query&}authSource=$auth_db"
    [[ "$query" == \?* ]] || query="?$query"
  fi
  printf '%s/%s%s' "$authority" "$run_db" "$query"
}

provider_label="${DBRAFT_LIVE_PROVIDER:-mongodb}"
live_require_tools openssl
run_id="$(openssl rand -hex 16)" || live_die "cannot generate MongoDB fixture identifier"
[[ "$run_id" =~ ^[0-9a-f]{32}$ ]] || live_die "invalid MongoDB fixture identifier"
source_db="dbraft_live_${run_id}_source"
target_db="dbraft_live_${run_id}_target"
source_uri="$(mongo_run_uri "$DBRAFT_MONGO_URI" "$source_db")" || exit 1
target_uri="$(mongo_run_uri "$DBRAFT_MONGO_TARGET_URI" "$target_db")" || exit 1

mongo_create_fixture_database() {
  mongosh "$1" --norc --quiet --eval '
    if (db.getCollectionInfos().length !== 0) quit(1);
    if (db.createCollection("dbraft_live_fixture").ok !== 1) quit(1);
  ' >/dev/null
}

live_extra_cleanup() {
  if [[ -n "${live_mongo_seeded:-}" ]]; then
    mongosh "$source_uri" --norc --quiet --eval 'db.dropDatabase()' >/dev/null 2>&1 || true
  fi
  if [[ -n "${live_mongo_target_used:-}" ]]; then
    mongosh "$target_uri" --norc --quiet --eval 'db.dropDatabase()' >/dev/null 2>&1 || true
  fi
}

live_setup
live_info "Provider: $provider_label (source=$source_db target=$target_db)"

export DBRAFT_MONGO_CONFIG="$live_dir/mongodump.yml"
printf 'uri: "%s"\n' "$source_uri" >"$DBRAFT_MONGO_CONFIG"
chmod 0600 "$DBRAFT_MONGO_CONFIG"

"$DBRAFT_TEST_BIN" check-config -source mongo || live_die "check-config failed"

mongo_create_fixture_database "$source_uri" || live_die "cannot create empty MongoDB source fixture"
live_mongo_seeded=1
mongosh "$source_uri" --norc --quiet --file "$script_dir/mongo-fixture.js" >/dev/null \
  || live_die "cannot seed the MongoDB fixture"
source_state="$(mongosh "$source_uri" --norc --quiet --file "$script_dir/mongo-verify.js")" \
  || live_die "source verification query failed"
[[ -n "$source_state" ]] || live_die "source verification returned no data"

live_remote_roundtrip mongo "recovered.archive.gz"

mongo_create_fixture_database "$target_uri" || live_die "cannot create empty MongoDB target fixture"
live_mongo_target_used=1
target_mongo_config="$live_dir/mongorestore.yml"
printf 'uri: "%s"\n' "$target_uri" >"$target_mongo_config"
chmod 0600 "$target_mongo_config"
mongorestore --config "$target_mongo_config" --gzip --archive="$live_restored_archive" \
  --nsInclude "$source_db.records" \
  --nsFrom "$source_db.*" --nsTo "$target_db.*" --stopOnError >"$live_dir/mongorestore.log" 2>&1 \
  || { cat "$live_dir/mongorestore.log" >&2; live_die "mongorestore into the target database failed"; }

target_state="$(mongosh "$target_uri" --norc --quiet --file "$script_dir/mongo-verify.js")" \
  || live_die "target verification query failed"
printf '%s\n' "$source_state" >"$live_dir/source-state.txt"
printf '%s\n' "$target_state" >"$live_dir/target-state.txt"
if ! diff -u "$live_dir/source-state.txt" "$live_dir/target-state.txt" >&2; then
  live_die "restored documents differ from the source fixture"
fi

live_print_summary "$provider_label"
