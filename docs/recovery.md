# Recovery

Remote backups store an age-encrypted archive and a JSON sidecar. The worker streams the archive back, compares SHA-256 and size, and then writes the HMAC-signed manifest. The HMAC authenticates manifest fields. Keep a trusted copy separately to protect access to the metadata if the remote is unavailable. A failed verification or manifest upload can leave an orphan encrypted object.

Use the dashboard Recovery card to list backups, reverify encrypted bytes, and download the signed manifest. The verification API checks the manifest signature and binds the manifest path to the selected database's configured remote folder and backup ID. Use the matching manifest key and rclone configuration in your recovery environment:

```sh
backup-center verify -manifest backup.age.json
backup-center restore-archive -manifest backup.age.json -identity /secure/identity.txt -output recovered.dump
```

Use a private local directory for the decrypted dump. For PostgreSQL, inspect it with `pg_restore --list` and test the restore in an isolated disposable database with compatible tools. The restore command writes a new local file using the offline identity.

The verified retention dry run discovers archives and manifests in the selected database's folder. It rechecks each signed manifest and its remote bytes. It keeps every unverified archive, the configured minimum of verified backups, and every verified backup within the configured age limit. It uses the signed verification timestamp as the age reference. The result reports candidate IDs only. No remote deletion operation is exposed. An inventory error or an expired verification deadline makes the dry run unavailable.

Pipeline tests use real age and the rclone local backend. The PostgreSQL integration test is opt-in.


Run `bash tests/restore-drill.sh` from a checkout with PostgreSQL server and client tools, age, rclone, openssl, curl, jq, and Python 3 installed. The drill runs the compiled worker, a disposable TLS PostgreSQL fixture, and a local rclone remote. It verifies restart reconciliation, repeated deliveries, manifest retrieval, and restoration of known rows into a separate database. It also checks the alert feed after a failed backup. CI runs the drill with synthetic data.
