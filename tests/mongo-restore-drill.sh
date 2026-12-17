#!/usr/bin/env bash
set -Eeuo pipefail
trap 'printf "MongoDB restore drill failed at line %s\n" "$LINENO" >&2' ERR

repo_dir="$(cd "$(dirname "$0")/.." && pwd)"
for tool in mongod mongosh mongodump mongorestore age age-keygen rclone openssl jq python3; do
  command -v "$tool" >/dev/null
done
umask 077
fixture="$(mktemp -d "${TMPDIR:-/tmp}/dbraft-mongo-drill-XXXXXXXX")"
mongo_pid=""
cleanup() {
  if [[ -n "$mongo_pid" ]]; then
    kill "$mongo_pid" 2>/dev/null || true
    wait "$mongo_pid" 2>/dev/null || true
  fi
  rm -rf "$fixture"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

port="$(python3 - <<'PY'
from socket import AF_INET, SOCK_STREAM, socket

with socket(AF_INET, SOCK_STREAM) as fixture:
    fixture.bind(("127.0.0.1", 0))
    print(fixture.getsockname()[1])
PY
)"
fixture_uri="mongodb://127.0.0.1:$port/?directConnection=true&serverSelectionTimeoutMS=1000"
mkdir "$fixture/mongo"
mongod --dbpath "$fixture/mongo" --bind_ip 127.0.0.1 --port "$port" --logpath "$fixture/mongo.log" &
mongo_pid=$!
for _ in {1..30}; do
  kill -0 "$mongo_pid"
  if mongosh "$fixture_uri" --norc --quiet --eval 'quit(db.adminCommand({ping: 1}).ok === 1 ? 0 : 1)' >/dev/null 2>&1; then
    break
  fi
  sleep 0.1
done
DBRAFT_MONGO_FIXTURE_PID="$mongo_pid" mongosh "$fixture_uri" --norc --quiet --eval '
  if (Number(db.serverStatus().pid) !== Number(process.env.DBRAFT_MONGO_FIXTURE_PID)) quit(1);
  const result = db.getSiblingDB("drill_source").records.insertMany([
    {_id: 1, value: "first-fixture"}, {_id: 2, value: "second-fixture"}
  ]);
  if (!result.acknowledged) quit(1);
' >/dev/null

dbraft="${DBRAFT_TEST_BIN:-$fixture/dbraft}"
if [[ -z "${DBRAFT_TEST_BIN:-}" ]]; then
  (cd "$repo_dir" && go build -o "$dbraft" ./cmd/dbraft)
fi
export DBRAFT_MONGO_CONFIG="$fixture/mongodump.yml"
printf 'uri: "mongodb://127.0.0.1:%s/drill_source?directConnection=true&serverSelectionTimeoutMS=1000"\n' \
  "$port" >"$DBRAFT_MONGO_CONFIG"
unset DBRAFT_MANIFEST_KEYRING_FILE
export DBRAFT_MANIFEST_KEY_FILE="$fixture/manifest.key"
openssl rand -out "$DBRAFT_MANIFEST_KEY_FILE" 32
age-keygen -o "$fixture/identity" 2>"$fixture/age.log"
export DBRAFT_AGE_RECIPIENT="$(age-keygen -y "$fixture/identity")"
export RCLONE_CONFIG="$fixture/rclone.conf" RCLONE_CONFIG_MONGODRILL_TYPE=local
export DBRAFT_REMOTE="mongodrill:$fixture/remote"
touch "$RCLONE_CONFIG"

result="$("$dbraft" backup -source mongo)"
id="$(jq -er '.ID | select(test("^mongo-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{32}$"))' <<<"$result")"
jq -e --arg path "$DBRAFT_REMOTE/$id.age" '.Path == $path and .Manifest == ($path + ".json")' <<<"$result" >/dev/null
"$dbraft" restore-archive -id "$id" -identity "$fixture/identity" -output "$fixture/recovered.archive.gz" >/dev/null
mongorestore --uri "$fixture_uri" --gzip --archive="$fixture/recovered.archive.gz" \
  --nsFrom 'drill_source.*' --nsTo 'drill_target.*' --stopOnError >"$fixture/restore.log" 2>&1 \
  || { cat "$fixture/restore.log" >&2; exit 1; }
actual="$(mongosh "$fixture_uri" --norc --quiet --eval '
  const restored = db.getSiblingDB("drill_target").records.find().sort({_id: 1}).toArray();
  print(restored.map(d => d._id + ":" + d.value).join("|"));
')"
[[ "$actual" == '1:first-fixture|2:second-fixture' ]]
printf 'MongoDB restore drill passed. Both fixture documents were recovered from the encrypted backup.\n'

mongosh "$fixture_uri" --norc --quiet --eval '
  const fixture = db.getSiblingDB("drill_source");
  fixture.records.createIndex({value: 1}, {name: "fixture_value"});
  if (!fixture.runCommand({collMod: "records", validator: {value: {$type: "string"}}}).ok) quit(1);
  fixture.createView("record_view", "records", []);
  fixture.createCollection("measurements", {timeseries: {timeField: "observedAt"}});
' >/dev/null
metadata_result="$("$dbraft" backup -source mongo -metadata mongodb)"
metadata_id="$(jq -er '.ID' <<<"$metadata_result")"
"$dbraft" restore-archive -id "$metadata_id" -identity "$fixture/identity" \
  -output "$fixture/recovered-metadata.zip" >/dev/null
python3 - "$fixture" <<'PY'
import json
from pathlib import Path
import sys
import zipfile

fixture = Path(sys.argv[1])
with zipfile.ZipFile(fixture / "recovered-metadata.zip") as bundle:
    assert set(bundle.namelist()) == {"provider-metadata.json", "database.archive.gz"}
    data = json.loads(bundle.read("provider-metadata.json"))
    assert data["provider"] == "mongodb"
    inventory = data["resources"]
    assert inventory["database"] == "drill_source"
    assert "fixture_value" in inventory["indexes"]["records"]
    assert json.loads(inventory["validators"]["records"]) == {"value": {"$type": "string"}}
    assert "record_view" in inventory["views"]
    assert "measurements" in inventory["time_series_collections"]
    assert "mongodb://" not in json.dumps(data)
PY
"$dbraft" restore-archive -id "$metadata_id" -identity "$fixture/identity" \
  -native mongo -output "$fixture/database.archive.gz" >/dev/null
mongorestore --uri "$fixture_uri" --gzip --archive="$fixture/database.archive.gz" \
  --nsInclude 'drill_source.records' --nsFrom 'drill_source.*' --nsTo 'drill_metadata_target.*' \
  --stopOnError >"$fixture/metadata-restore.log" 2>&1 \
  || { cat "$fixture/metadata-restore.log" >&2; exit 1; }
mongosh "$fixture_uri" --norc --quiet --eval '
  const restored = db.getSiblingDB("drill_metadata_target").records;
  if (restored.countDocuments() !== 2 || !restored.getIndexes().some(i => i.name === "fixture_value")) quit(1);
' >/dev/null
printf 'MongoDB metadata backup drill passed. Inventory and native archive restored.\n'
