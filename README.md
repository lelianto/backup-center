<h1 align="center">
  <img src="./assets/brand/dbraft-readme.png" alt="DBRaft" width="412" height="128">
</h1>

<p align="center"><strong>Back up on your terms.</strong></p>

DBRaft is an open-source CLI for running database backups on your own infrastructure. Save a local export or send an encrypted backup to Google Drive and recover it by backup ID.

## Install and run a first export

From this repository, build with Go 1.23 or later on Linux or macOS. The import command below uses a synthetic file and works without a database server.

```sh
go build -o dbraft ./cmd/dbraft
mkdir -p backups
printf 'id,value\n1,example\n' > backups/example.csv
./dbraft import -input backups/example.csv -output backups/example.backup
```

The command prints the path, size, and SHA-256 of the new file as JSON. Pick a new output filename for each run. See the [installation guide](docs/installation.md) for database tools and release compatibility.

## Why DBRaft?

- **Own your backups.** Run the export on infrastructure you control and choose where to write the file.
- **Choose your storage.** Start with a local directory. Use the optional encrypted rclone workflow for Google Drive.
- **Run it anywhere.** Use the CLI on a compatible Linux or macOS machine with your database client tools. A scheduler and dashboard are optional.

## Supported databases

| Source | Local command | Restore tool |
| --- | --- | --- |
| [PostgreSQL](docs/postgresql.md) | `dbraft postgres -output backups/postgres.dump` | `pg_restore` for the custom-format logical archive |
| [Supabase PostgreSQL](docs/postgresql.md) | `dbraft supabase -output backups/supabase.dump` | `pg_restore` for the accessible PostgreSQL objects in the archive |
| [MongoDB](docs/mongodb.md) | `dbraft mongo -output backups/mongo.archive.gz` | `mongorestore --gzip` for the compressed archive |

Recover each archive with a compatible database engine. Moving data between MongoDB and PostgreSQL requires a separate migration. MySQL and other engines currently require their own backup and restore tooling.

## Configuration and usage

Choose the database settings and client tools for your source. Use the [configuration guide](docs/configuration.md) for TLS, credential files, and migration from older installations. Local commands write plaintext files, including compressed MongoDB archives. Use a private local directory.

See the [CLI reference](docs/cli-reference.md) for flags and JSON output fields.

## Back up to Google Drive

Set up rclone with a Google Drive OAuth client and use a dedicated folder for each database. On the backup host, set `DBRAFT_REMOTE`, `DBRAFT_AGE_RECIPIENT`, and `DBRAFT_MANIFEST_KEY_FILE`. Keep the manifest key at mode `0400` or `0600` and store a protected copy of the private age identity separately. [Google Drive setup](docs/remote.md)

```sh
export DBRAFT_REMOTE='gdrive:dbraft/postgres'
./dbraft check-config -source postgres
./dbraft backup -source postgres
```

Use `-source supabase` or `-source mongo` for the corresponding database and its own remote folder. `check-config` checks the local tools, key, age recipient, and rclone configuration. `backup` encrypts the export before upload, reads the ciphertext back to verify it, and uploads the signed manifest. Save the `ID` from the JSON output. `Path` and `Manifest` identify the `.age` archive and `.age.json` sidecar in Drive.

## Restore from Google Drive

On the recovery host, configure rclone with read access to the original Drive folder. Set `DBRAFT_REMOTE` to the same remote name and path used for the backup, and `DBRAFT_MANIFEST_KEY_FILE` to the matching HMAC key. Use the private age identity that corresponds to the original recipient.

```sh
umask 077
restore_dir="$(mktemp -d)"
./dbraft restore-archive -id 'REPLACE_WITH_BACKUP_ID' \
  -identity /secure/identity.txt -output "$restore_dir/recovered.dump"
```

For older backups, use the archive filename without `.age` as the ID. With a trusted local manifest from the dashboard or an independent copy, use `-manifest /path/to/manifest.json` in place of `-id`. The CLI authenticates the manifest and checks the archive integrity before writing the decrypted file. It refuses to overwrite an existing output.

For PostgreSQL or Supabase, configure `PGHOST`, `PGPORT`, `PGUSER`, and `PGDATABASE` for a fresh disposable PostgreSQL target. Then inspect and restore the archive.

```sh
pg_restore --list "$restore_dir/recovered.dump"
pg_restore --exit-on-error --no-owner --no-privileges --dbname="$PGDATABASE" "$restore_dir/recovered.dump"
```

For MongoDB, use `-output "$restore_dir/recovered.archive.gz"` when downloading. Point a private MongoDB Database Tools configuration file at a fresh disposable MongoDB target, then restore the archive.

```sh
mongorestore --config /secure/disposable-target.yml --gzip \
  --archive="$restore_dir/recovered.archive.gz" --stopOnError
```

Check representative rows or documents before relying on the backup. [Recovery guide](docs/recovery.md)

## Restore drill results

The live drills ran on December 16, 2026 with synthetic data and a real Google Drive remote. The Drive OAuth client used the `drive.file` scope.

| Drive restore target | Restore method | Verified result |
| --- | --- | --- |
| PostgreSQL 17 | `pg_restore` into a separate disposable database | All three rows matched |
| MongoDB 7 | `mongorestore` into a separate database in a temporary MongoDB instance | Both documents matched |
| Neon PostgreSQL 17 | `pg_restore` over verified TLS to the direct endpoint of a separate Neon project | All three rows matched |
| Supabase Free | SQL generated from the recovered PostgreSQL archive and applied through the Supabase SQL Editor | The table and primary key were created, and all three rows matched |

The Supabase drill covers recovery into a hosted PostgreSQL project through its SQL Editor. A direct `pg_restore` connection to Supabase and backup from a hosted Supabase source remain untested by this drill.

### Prepare a live Drive drill

Build `dbraft` and complete the [Google Drive setup](docs/remote.md). Install age, OpenSSL, jq, rclone, and the client tools for your source and target. Use a fresh Drive folder per run, a disposable source with only synthetic data, and a separate disposable target. Configure the source connection before running `check-config` and `backup`. Keep credential files and decrypted archives in private locations.

```sh
umask 077
drill_dir="$(mktemp -d)"
age-keygen -o "$drill_dir/identity"
export DBRAFT_AGE_RECIPIENT="$(age-keygen -y "$drill_dir/identity")"
export DBRAFT_MANIFEST_KEY_FILE="$drill_dir/manifest.key"
openssl rand -out "$DBRAFT_MANIFEST_KEY_FILE" 32
export DBRAFT_REMOTE="gdrive:dbraft-restore-drills/$(date -u +%Y%m%dT%H%M%SZ)-$(openssl rand -hex 6)"
```

After seeding the fixture below, use `source_engine=mongo` and `archive_name=recovered.archive.gz` for MongoDB. For the PostgreSQL, Neon, and Supabase drills, use `source_engine=postgres` and `archive_name=recovered.dump`.

```sh
./dbraft check-config -source "$source_engine" &&
  ./dbraft backup -source "$source_engine" > "$drill_dir/backup.json" &&
  backup_id="$(jq -er '.ID' "$drill_dir/backup.json")" &&
  ./dbraft restore-archive -id "$backup_id" \
    -identity "$drill_dir/identity" -output "$drill_dir/$archive_name"
```

Check that Drive contains the `$backup_id.age` ciphertext and its `$backup_id.age.json` signed manifest. After verification, move the two drill objects to Drive Trash and remove the temporary local files.

### MongoDB 7

Create two documents in `drill_source.records` with `mongosh` against the disposable source. Configure `DBRAFT_MONGO_CONFIG` as a private MongoDB Database Tools YAML file that selects the `drill_source` database.

```javascript
db.getSiblingDB("drill_source").records.insertMany([
  {_id: 1, value: "first-fixture"},
  {_id: 2, value: "second-fixture"}
])
```

Run the encrypted Drive round trip above. Point `/secure/mongo-drill-target.yml` at the disposable restore instance, then restore into a fresh `drill_target` database.

```sh
mongorestore --config /secure/mongo-drill-target.yml --gzip \
  --archive="$drill_dir/recovered.archive.gz" \
  --nsFrom 'drill_source.*' --nsTo 'drill_target.*' --stopOnError
```

In `mongosh` on the target, run `db.getSiblingDB("drill_target").records.find().sort({_id: 1}).toArray()` and compare both IDs and values with the source.

### PostgreSQL 17 and Neon PostgreSQL 17

On an isolated PostgreSQL source with [verified TLS](docs/postgresql.md), seed the fixture with `psql`. Use a fresh schema name for each run.

```sql
CREATE SCHEMA dbraft_drill;
CREATE TABLE dbraft_drill.records (
    id integer PRIMARY KEY,
    label text NOT NULL,
    active boolean NOT NULL
);
INSERT INTO dbraft_drill.records VALUES
    (1, 'first-fixture', true),
    (2, 'second-fixture', false),
    (3, 'third-fixture', true);
```

Run the encrypted Drive round trip. Switch the libpq connection variables to a fresh target database. For Neon, use the direct PostgreSQL endpoint of a separate test project, a private `PGPASSFILE`, a trusted `PGSSLROOTCERT`, and `PGSSLMODE=verify-full`.

```sh
pg_restore --list "$drill_dir/recovered.dump"
pg_restore --exit-on-error --no-owner --no-privileges --single-transaction \
  --dbname="$PGDATABASE" "$drill_dir/recovered.dump"
psql -XAt -v ON_ERROR_STOP=1 \
  -c 'SELECT id, label, active FROM dbraft_drill.records ORDER BY id'
```

The query should return `1|first-fixture|t`, `2|second-fixture|f`, and `3|third-fixture|t`, in that order.

### Supabase via SQL Editor

Use the same PostgreSQL fixture and encrypted Drive round trip. Restore the archive into a fresh local PostgreSQL database first. With libpq configured for that disposable local target, run the same `pg_restore` and `psql` checks above. Export the recovered fixture as SQL with INSERT statements.

```sh
pg_dump --no-owner --no-privileges --schema=dbraft_drill --inserts \
  --column-inserts --file="$drill_dir/supabase-fixture.sql" "$PGDATABASE"
```

In the SQL Editor of a separate Supabase test project, execute the generated fixture statements that create the schema and table, insert the three rows, and add the primary key. Wrap those statements in one transaction. The live drill enabled Row Level Security on the restored table. Run the same ordered `SELECT` in a separate query and compare all three rows with the source. Keep this SQL Editor procedure scoped to the synthetic fixture.

### Automated local drills

- Run `bash tests/restore-drill.sh` for the PostgreSQL encrypted backup and restore path with rclone's local backend. It verifies retrieval by ID, restored rows, worker restart reconciliation, delivery replay, and a failure alert. [PostgreSQL drill prerequisites](docs/recovery.md)
- Run `bash tests/mongo-restore-drill.sh` for the MongoDB round trip with rclone's local backend and a disposable loopback MongoDB instance. It compares both restored documents with the fixture. [MongoDB drill prerequisites](docs/mongodb.md)

## Roadmap

The CLI prioritizes local logical backups. Bring-your-own-storage guides future work. See the [roadmap](docs/roadmap.md) for what is available and what remains under consideration.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for local checks and [BRAND.md](BRAND.md) for the logo kit and naming conventions.

## Security

See [SECURITY.md](SECURITY.md) to report a vulnerability privately.

## License

DBRaft is available under the [MIT License](LICENSE).
