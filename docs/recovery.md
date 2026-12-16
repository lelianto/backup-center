# Recovery

Remote backups store an age-encrypted archive and a JSON sidecar. The worker streams the archive back, compares SHA-256 and size, and then writes the HMAC-signed manifest. The HMAC authenticates manifest fields. Keep a trusted copy separately to protect access to the metadata if the remote is unavailable. A failed verification or manifest upload can leave an orphan encrypted object.

Use the manifest path printed by `backup-center backup` or download a verified manifest from the dashboard's Recovery card. To fetch it from Drive, copy the exact `Manifest` value returned by the CLI into the command below. Use the original rclone remote name and folder because the signed manifest contains the archive path. Set `BACKUP_MANIFEST_KEY_FILE` to the matching key in the recovery environment.

```sh
umask 077
restore_dir="$(mktemp -d)"
rclone copyto --immutable -- 'gdrive:backup-center/REPLACE_WITH_BACKUP.age.json' "$restore_dir/manifest.json"
./backup-center verify -manifest "$restore_dir/manifest.json"
./backup-center restore-archive -manifest "$restore_dir/manifest.json" \
  -identity /secure/identity.txt -output "$restore_dir/recovered.dump"
```

Keep the decrypted dump in a private local directory. For PostgreSQL or Supabase, use compatible tools and connect only to an isolated disposable database. Set `PGHOST`, `PGPORT`, `PGUSER`, and `PGDATABASE` for that target before restoring.

```sh
pg_restore --list "$restore_dir/recovered.dump"
pg_restore --exit-on-error --no-owner --no-privileges --dbname="$PGDATABASE" "$restore_dir/recovered.dump"
```

Check representative rows and application queries in the restored database. For MongoDB, follow the [MongoDB recovery notes](mongodb.md).

The verified retention dry run discovers archives and manifests in the selected database's folder. It rechecks each signed manifest and its remote bytes. It keeps every unverified archive, the configured minimum of verified backups, and every verified backup within the configured age limit. It uses the signed verification timestamp as the age reference. The result reports candidate IDs only. No remote deletion operation is exposed. An inventory error or an expired verification deadline makes the dry run unavailable.

Pipeline tests use real age and the rclone local backend. The PostgreSQL integration test is opt-in.


Run `bash tests/restore-drill.sh` from a checkout with PostgreSQL server and client tools, age, rclone, openssl, curl, jq, and Python 3 installed. The drill runs the compiled worker, a disposable TLS PostgreSQL fixture, and a local rclone remote. It verifies restart reconciliation, repeated deliveries, manifest retrieval, and restoration of known rows into a separate database. It also checks the alert feed after a failed backup. CI runs the drill with synthetic data.
