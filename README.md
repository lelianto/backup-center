<h1 align="center">
  <img src="./assets/brand/dbraft-readme.png" alt="DBRaft" width="412" height="128">
</h1>

<p align="center"><strong>Back up on your terms.</strong></p>

DBRaft is an open-source database backup CLI and dashboard for your own infrastructure. Connect a database, download a local export, or send an encrypted backup to remote storage and recover it by backup ID.

[Discussions](https://github.com/lelianto/dbraft/discussions) · [Contribute](CONTRIBUTING.md) · [Roadmap](docs/roadmap.md)

## Install and run a first export

Install with `go install github.com/lelianto/dbraft/cmd/dbraft@latest`, or use the [copy-and-paste installation guide](docs/installation.md) to download and verify the prebuilt CLI for Linux or macOS. The quickstart below builds from the checkout and imports a synthetic file without a database server.

```sh
go build -o dbraft ./cmd/dbraft
mkdir -p backups
printf 'id,value\n1,example\n' > backups/example.csv
./dbraft import -input backups/example.csv -output backups/example.backup
```

The command prints the path, size, and SHA-256 of the new file as JSON. Pick a new output filename for each run. See the [installation guide](docs/installation.md) for database tools and release compatibility.

## Why DBRaft?

- **Own your backups.** Run the export on infrastructure you control and choose where to write the file.
- **Choose your storage.** Download a local export or send age-encrypted backups to Google Drive, S3-compatible storage, or a configured rclone remote.
- **Run it anywhere.** Use the CLI on a compatible Linux or macOS machine with your database client tools. The dashboard can manage connections, scheduled backups, and recovery.

## Supported databases

| Source | Local command | Restore tool |
| --- | --- | --- |
| [PostgreSQL](docs/postgresql.md) | `dbraft postgres -output backups/postgres.dump` | `pg_restore` for the custom-format logical archive |
| [Neon PostgreSQL](docs/postgresql.md) | `dbraft postgres -output backups/neon.dump` | `pg_restore` over a direct PostgreSQL connection |
| [Supabase PostgreSQL](docs/postgresql.md) | `dbraft supabase -output backups/supabase.dump` | `pg_restore` for the accessible PostgreSQL objects in the archive |
| [MongoDB](docs/mongodb.md) | `dbraft mongo -output backups/mongo.archive.gz` | `mongorestore --gzip` for the compressed archive |
| [SQLite](docs/sqlite.md) | `dbraft sqlite -output backups/sqlite.db` | `sqlite3` restore into a new database file |
| [MySQL and MariaDB](docs/mysql.md) | `dbraft mysql -output backups/mysql.sql` | `mysql` or `mariadb` client for the SQL dump |

Recover each archive with a compatible database engine. Moving data between database engines requires a separate migration. Other engines currently require their own backup and restore tooling. [Live restore results for SQLite, MySQL, and MariaDB](docs/validation.md#uji-live-otomatis)

## Plan 1 and Plan 2 validation

| Plan | Workflows exercised with synthetic data |
| --- | --- |
| Plan 1 — Backup and recovery | PostgreSQL selective export with dependency checks, encrypted backup to a local rclone remote, restore into an empty PostgreSQL database, and cron and interval backups restored from that remote. The drills also cover Supabase and Neon metadata via mock HTTP APIs and MongoDB metadata plus native restore using a local MongoDB instance. |
| Plan 2 — PostgreSQL migration | Export and verification, masking in scratch databases, transactional restore and reconciliation, resume after interruption, and libpq service-file cutover and rollback. Regression cases cover cascade and trigger side effects during masking and changed view definitions before rollback. |

Live Neon and Supabase PostgreSQL were also tested with synthetic data for selective backup, restore, checkpoint resume, and libpq cutover and rollback. See the [validation report](docs/validation-plan-1-2.md) for commands, versions, assertions, and coverage limits. See the [PostgreSQL migration guide](docs/postgresql-migration.md) for target and cutover requirements.


## Run the dashboard locally

Install Node 22.13 or later and the backup tools for the databases you want to connect. From the repository root, build the worker and create private dashboard state. Use the same managed key on later runs to read saved connections.

```sh
go build -o dbraft ./cmd/dbraft
export DBRAFT_LOCAL_BINARY="$(pwd)/dbraft"
export DBRAFT_MANAGEMENT_STATE_DIR="${XDG_STATE_HOME:-$HOME/.local/state}/dbraft"
export DBRAFT_MANAGED_KEY_FILE="$DBRAFT_MANAGEMENT_STATE_DIR/managed.key"
export DBRAFT_DASHBOARD_ORIGIN='http://127.0.0.1:3000'
umask 077
mkdir -p "$DBRAFT_MANAGEMENT_STATE_DIR"
test -s "$DBRAFT_MANAGED_KEY_FILE" || (set -C; openssl rand -out "$DBRAFT_MANAGED_KEY_FILE" 32)
test -s "$DBRAFT_MANAGEMENT_STATE_DIR/dashboard-password" || (set -C; openssl rand -hex 32 > "$DBRAFT_MANAGEMENT_STATE_DIR/dashboard-password")
export DBRAFT_DASHBOARD_PASSWORD="$(cat "$DBRAFT_MANAGEMENT_STATE_DIR/dashboard-password")"
cd web
npm ci
npm run build
npm run start -- --hostname 127.0.0.1 --port 3000
```

Open [the local Connections page](http://127.0.0.1:3000/#connections) and sign in as `admin` with the password in the private state directory. Use HTTPS and restrict access in deployments. [Step-by-step database and Google Drive onboarding (Bahasa Indonesia)](docs/dashboard-onboarding.md) · [Server settings](docs/dashboard.md)

Use **Color theme** in the top bar to select **System**, **Light**, or **Dark**. Dark mode uses a pure black background and sidebar, charcoal panels, and mint actions. The dashboard saves the choice in your browser.

From an empty dashboard, choose **Start setup**. The **Backup setup guide** in **Connections** walks through a database connection, a backup destination, and the first encrypted backup and verification. After verification, open **Schedules** to set up recurring runs.

| Dashboard area | Available operations |
| --- | --- |
| **Connections** | Browse supported Neon, Supabase, PostgreSQL, and MongoDB providers. The saved connections table maps each source to its backup provider and folder. Open **Manage** to rotate credentials, set up storage, or add a separate destination for the same source. |
| **Backup storage** | Connect Google Drive through OAuth, configure S3-compatible storage, or select an existing rclone remote. Enter an age recipient or generate an age identity and download it for safekeeping. |
| **Overview and Schedules** | See the selected connection's destination and the combined size of its encrypted archives and manifests. Provider or disk quota appears separately when available. Run a backup with an optional execution ID and timeout. Connect a scoped SendMQ key, create a paused schedule, run a trial, activate after the worker succeeds, pause, or cancel. |
| **Backup tools and Recovery** | Check the configuration, download a database dump, copy an existing dump entirely in the browser, verify a recovery point or local manifest, download a decrypted dump, or restore into a separate empty managed database. |
| **Backup** | Choose a provider and use its saved source and destination for an encrypted backup. Choose full or selective PostgreSQL scope and follow progress through export, upload, and verification. |
| **Migration** | Choose a source provider and use three saved PostgreSQL connections for source, empty target, and isolated scratch. Upload a masking policy, monitor reconciliation, resume a checkpoint, and confirm libpq cutover or rollback. |
| **Retention and alerts** | Set a retention policy, preview eligible backups, and explicitly confirm deletion. Configure and test an HTTPS webhook for failures, stalled workers, and overdue scheduled backups. |

In Backup, hosted connections and MongoDB offer provider metadata when configured. In Schedules, choose a managed connection to configure the local worker with cron or an interval and inspect recent backup runs. [Metadata and worker schedule setup](docs/dashboard.md#backup-metadata-and-worker-schedules)

Managed connection credentials are encrypted at rest. Each managed connection uses a loopback-only worker and a dedicated storage prefix. Keep the dashboard and worker management routes private. Use the delivery-only proxy for SendMQ and keep its delivery credential separate from management access. Never commit a database URL containing a password, a dump, OAuth tokens, or an encryption key. [Worker isolation](docs/isolation.md) · [Managed SendMQ proxy](deploy/managed-trigger.caddy)

For restore from shared Google Drive storage, select the source connection first. Each managed connection has its own archive folder. Then choose a separate, empty target using the same database engine and confirm the target database name. PostgreSQL, Neon, and Supabase targets must be compatible with the archived PostgreSQL objects. Keep protected copies of the dashboard state directory, its managed key, and your age identity so you can recover the connection settings and decrypt the backups. [Recovery guide](docs/recovery.md)

### Dashboard preview

These previews show the connection catalog and a verified recovery point using synthetic backup data.

![DBRaft supported providers and saved connections with backup destinations](assets/dashboard/connections.png)

![DBRaft verified recovery point and signed manifest download](assets/dashboard/recovery.png)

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

Use `-source supabase`, `-source mongo`, `-source sqlite`, `-source mysql`, or `-source mariadb` for the corresponding database and its own remote folder. `check-config` checks the local tools, key, age recipient, and rclone configuration. `backup` encrypts the export before upload, reads the ciphertext back to verify it, and uploads the signed manifest. Save the `ID` from the JSON output. `Path` and `Manifest` identify the `.age` archive and `.age.json` sidecar in Drive.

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

Check representative rows or documents before relying on the backup. For SQLite restore into a new file and MySQL/MariaDB restore with the `mysql` client, see [SQLite](docs/sqlite.md) and [MySQL and MariaDB](docs/mysql.md). [Recovery guide](docs/recovery.md)

## Validation results

Dashboard staging and integration tests ran on December 16, 2026 with synthetic data. The dated evidence log is in [docs/validation.md](docs/validation.md). Live provider test scripts and CI setup are in [docs/live-testing.md](docs/live-testing.md).

The Google Drive check listed the staged backup directly through rclone's `drive` backend. The folder contained the `.age` ciphertext and its `.age.json` signed manifest. The size recorded in the manifest matched the ciphertext in Drive, and the dashboard verified the same backup. For managed Google Drive connections, **Open in Google Drive** opens the backup folder from **Backup storage** or **Recovery**.

| Workflow | Verified result |
| --- | --- |
| Managed dashboard → Neon → Google Drive → Neon restore | The dashboard connected with verified TLS, ran the encrypted backup, and verified the manifest. Backup and verification took 41.2 seconds. Restore into a separate empty database took 22.1 seconds, and both rows matched. |
| Managed dashboard → MongoDB over TLS → encrypted local storage → MongoDB restore | Both synthetic documents matched after restore into a separate empty database. |
| SendMQ Console → public HTTPS trigger → worker → Google Drive | A trial and one automatic backup succeeded. The automatic archive restored into a separate Neon database in 10.9 seconds. No additional backup ran during the observed interval after pause. The temporary schedule was canceled, the API key revoked, and the tunnel closed. |
| Automated dashboard API and Chromium suites | Covered provider onboarding, credential rotation, storage, Google OAuth and S3 fixtures, SendMQ trial gating, webhook test delivery, export, restore, and authorization checks. |

The live dashboard-to-SendMQ schedule path still needs an API key with `schedules:read` and `schedules:write`. The Console key used in the staging check lacked schedule scopes. Dashboard onboarding for Supabase, a new Google OAuth grant, S3, and webhook delivery were covered with fixtures. Production rollout requires a pilot backup and restore on the intended infrastructure. [Staging evidence and rollout criteria](docs/production-scheduled-backup-plan.md)

### CLI restore drill results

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

- Run `bash tests/restore-drill.sh` for PostgreSQL TLS, encrypted backup and restore, archive tamper rejection, worker supervision and restart, delivery replay, freshness, and backup failure alerts. [PostgreSQL drill prerequisites](docs/recovery.md)
- Run `bash tests/mongo-restore-drill.sh` for the MongoDB round trip with rclone's local backend and a disposable loopback MongoDB instance. It compares both restored documents with the fixture. [MongoDB drill prerequisites](docs/mongodb.md)
- Run `bash tests/live/sqlite.sh` for the SQLite live test with concurrent writes, and `bash tests/live/mysql.sh` for MySQL or MariaDB against an empty disposable target. [Live testing](docs/live-testing.md)
- Run `bash tests/trigger-proxy.sh` for the Caddy delivery route and public/private route isolation. [Worker CI](.github/workflows/ci.yml)
- Run `go test ./...`, `go vet ./...`, and `go test -race ./...`. From `web`, run `npm run build`, `npm run typecheck`, and `npm test`. Run `npx playwright install --only-shell chromium` followed by `DBRAFT_BROWSER_TEST=1 npm test` for the browser tests. [Dashboard CI](.github/workflows/web.yml)

## Roadmap

See the [roadmap](docs/roadmap.md) for available features and the [development plan](docs/development-plan.md) for phased direction, provider test requirements, and AWS support.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for local checks and [BRAND.md](BRAND.md) for the logo kit and naming conventions.

## Security

See [SECURITY.md](SECURITY.md) to report a vulnerability privately.

## License

DBRaft is available under the [MIT License](LICENSE).
