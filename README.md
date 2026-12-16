# DBRaft

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/brand/dbraft-logo-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/brand/dbraft-logo.svg">
  <img alt="DBRaft" src="assets/brand/dbraft-logo.svg" width="206" height="64">
</picture>

**Back up on your terms.**

DBRaft is an open-source CLI for running database backups on your own infrastructure. Run an export and save the backup to a local directory you choose.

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

| Source | Local command | Export format |
| --- | --- | --- |
| [PostgreSQL](docs/postgresql.md) | `dbraft postgres -output backups/postgres.dump` | Custom-format logical archive from `pg_dump` |
| [Supabase PostgreSQL](docs/postgresql.md) | `dbraft supabase -output backups/supabase.dump` | Custom-format logical archive of accessible PostgreSQL objects |
| [MongoDB](docs/mongodb.md) | `dbraft mongo -output backups/mongo.archive.gz` | Gzip-compressed archive from `mongodump` |

## Configuration and usage

Choose the database settings and client tools for your source. Use the [configuration guide](docs/configuration.md) for TLS, credential files, and migration from older installations. Local commands write plaintext files, including compressed MongoDB archives. Use a private local directory.

To send an encrypted backup to Google Drive, follow the [Drive setup](docs/remote.md) and run `dbraft backup -source postgres`. Other source values are `supabase` and `mongo`. DBRaft encrypts the dump with age before upload, reads back the ciphertext, and uploads a signed manifest. The [CLI reference](docs/cli-reference.md) covers the other commands and output.

## Backup and restore

For local exports, restore using the native tools for your database. For a remote export, `dbraft verify` authenticates the manifest and verifies the remote ciphertext, and `dbraft restore-archive` writes a new local dump for the native restore tools. Follow the [recovery guide](docs/recovery.md) and drill recovery into a disposable database.

On December 16, 2026, the project tested an encrypted PostgreSQL 17 backup through a live Google Drive account using OAuth Desktop with `drive.file` scope. Recovery verified the signed manifest and ciphertext and restored all three synthetic rows into a separate database. All rows matched the source. CI also runs a [PostgreSQL restore drill](tests/restore-drill.sh) with rclone's local backend.

## Roadmap

The CLI prioritizes local logical backups. Bring-your-own-storage guides future work. See the [roadmap](docs/roadmap.md) for what is available and what remains under consideration.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for local checks and [BRAND.md](BRAND.md) for the logo kit and naming conventions.

## Security

See [SECURITY.md](SECURITY.md) to report a vulnerability privately.

## License

DBRaft is available under the [MIT License](LICENSE).
