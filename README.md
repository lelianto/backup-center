# Backup Center

Backup Center sends encrypted database backups from your machine to your Google Drive. It is a self-hosted command-line tool for PostgreSQL, Supabase PostgreSQL, and MongoDB. You run the exporter and authorize the Drive connection with your own Google account.

## First backup

Build from this repository with Go 1.23 or newer. Install age, rclone, and the database client tools for your source.

```sh
go build -o backup-center ./cmd/backup-center
```

Follow the [Google Drive quickstart](docs/remote.md) to authorize Drive, create your encryption keys, and configure your database. Then run:

```sh
./backup-center backup -source postgres
```

Use `-source supabase` for Supabase PostgreSQL or `-source mongo` for MongoDB. Each run generates a unique name and returns JSON with the archive path, signed manifest path, ciphertext size, and SHA-256. The CLI streams the dump into age, uploads the encrypted archive, and reads it back to verify its size and hash before publishing the signed manifest.

## Recovery and operation

- [Restore and verify a backup](docs/recovery.md)
- [Configure PostgreSQL or Supabase](docs/postgresql.md)
- [Configure MongoDB](docs/mongodb.md)
- [Schedule backups with the worker](docs/worker.md)
- [Run the optional dashboard](docs/dashboard.md)
- [Isolate multiple databases](docs/isolation.md)

Start with a disposable database. Run a restore drill through your Google Drive account before relying on backups in production. Keep an independent copy of your keys and manifests. These are logical exports. Their recovery scope depends on the database engine and the permissions of the backup account.

## Google Drive restore test

On December 16, 2026, we ran an end-to-end test with PostgreSQL 17 and a live Google Drive account authorized through OAuth Desktop with the `drive.file` scope. Backup Center encrypted a synthetic database dump with age and uploaded the archive and its signed manifest. Recovery downloaded both files from Drive, validated the manifest signature and ciphertext SHA-256, and restored into a separate PostgreSQL database. All three fixture rows matched the source exactly.

CI runs a separate [automated restore drill](tests/restore-drill.sh) with a disposable PostgreSQL server and rclone's local backend.

## Contributing

See the [contribution guide](CONTRIBUTING.md), [security policy](SECURITY.md), and [MIT license](LICENSE).
