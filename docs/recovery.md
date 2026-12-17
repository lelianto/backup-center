# Recovery

Remote backups store an age-encrypted archive and a JSON sidecar. The worker streams the archive back, compares SHA-256 and size, and then writes the HMAC-signed manifest. The HMAC authenticates manifest fields. Keep a trusted copy separately to protect access to the metadata if the remote is unavailable. A failed verification or manifest upload can leave an orphan encrypted object.

Use the `ID` printed by `dbraft backup` or the backup ID from the dashboard. For an older backup, use the archive basename without `.age`. Set `DBRAFT_REMOTE` to the original rclone remote name and folder and `DBRAFT_MANIFEST_KEY_FILE` to the matching private key. The recovery host also needs the age identity paired with the backup recipient.

```sh
umask 077
restore_dir="$(mktemp -d)"
./dbraft restore-archive -id 'REPLACE_WITH_BACKUP_ID' \
  -identity /secure/identity.txt -output "$restore_dir/recovered.dump"
```

DBRaft authenticates the remote manifest and checks the downloaded ciphertext before publishing the decrypted file. IDs accept up to 100 letters, digits, underscores, or hyphens. To recover with a trusted manifest from the dashboard or an independent copy, pass `-manifest /path/to/manifest.json` in place of `-id`. For manifests signed with a key ID, configure the same [manifest keyring](key-rotation.md) on the recovery host; retired keys must stay available while older backups are inside the retention window.

## Direct PostgreSQL restore

Create an empty target database and give the restore account permission to create the restored objects. Configure `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSFILE`, and `PGSSLROOTCERT` for a single TCP server. Specify the target database explicitly. DBRaft verifies TLS and uses the same PostgreSQL session and transaction for the empty-target check and restore.

```sh
./dbraft restore -id 'REPLACE_WITH_BACKUP_ID' \
  -identity /secure/identity.txt -target-db restore_target
```

Use `-manifest /secure/manifest.json` in place of `-id` for a trusted local manifest. Only restore archives made by sources you trust, since PostgreSQL archives can run code with the restore account's privileges. Keep application writers disconnected from the target. An advisory lock serializes DBRaft restores to the same database. DBRaft rejects existing user schemas or objects, retains ownership with the restore account, and skips restoring source ACLs. A restore error before commit rolls back the transaction.

The command needs compatible `pg_restore` and `psql` tools and private temporary disk space for the decrypted archive. It accepts PostgreSQL custom dumps, including those wrapped with provider inventory. Use `restore-archive` for other engines or when the target must be prepared in advance, such as for a data-only restore.

## Manual restore

Keep the decrypted dump in a private local directory. For PostgreSQL or Supabase, use compatible tools and connect only to an isolated disposable database. Set `PGHOST`, `PGPORT`, `PGUSER`, and `PGDATABASE` for that target before restoring.

```sh
pg_restore --list "$restore_dir/recovered.dump"
pg_restore --exit-on-error --no-owner --no-privileges --dbname="$PGDATABASE" "$restore_dir/recovered.dump"
```

Check representative rows and application queries in the restored database. For MongoDB, follow the [MongoDB recovery notes](mongodb.md).

For SQLite, recover the archive to a new `.sqlite` file, check `PRAGMA integrity_check`, and restore with `sqlite3 target.sqlite ".restore recovered.sqlite"` into a new target file. Stop writers on the target and never overwrite a live database file. For MySQL or MariaDB, recover the archive to a new `.sql` file and load it with `mysql --defaults-file=/secure/target.cnf --database=target_db < recovered.sql` into an empty disposable database. [SQLite](sqlite.md) · [MySQL and MariaDB](mysql.md)

The retention preview discovers archives and manifests in the selected database's folder. It rechecks each signed manifest and its remote bytes. It keeps every unverified archive, the configured minimum of verified backups, and every verified backup within the configured age limit. It uses the signed verification timestamp as the age reference. The preview reports candidate IDs. An administrator can explicitly select and confirm deletion from the dashboard. The worker recalculates the saved policy, rejects a batch that includes any ineligible ID, and stops on the first remote failure. If removing an archive and its sidecar is interrupted, an unverified remainder may need operator reconciliation. [Dashboard](dashboard.md)

Pipeline tests use real age and the rclone local backend. The PostgreSQL integration test is opt-in.


Run `bash tests/restore-drill.sh` from a checkout with PostgreSQL server and client tools, age, rclone, openssl, curl, jq, and Python 3 installed. The drill runs the compiled worker, a disposable TLS PostgreSQL fixture, and a local rclone remote. It verifies restart reconciliation, repeated deliveries, archive retrieval by ID, and restoration of known rows into a separate database. It also checks the alert feed after a failed backup. CI runs the drill with synthetic data.
