# Install DBRaft

Build from the repository root with Go 1.23 or later on Linux or macOS.

```sh
go build -o dbraft ./cmd/dbraft
./dbraft --version
```

Run `go install ./cmd/dbraft` from the same checkout to install to `GOBIN` or the Go workspace's bin directory.

- Install a compatible `pg_dump` and `pg_restore` for [PostgreSQL or Supabase](postgresql.md).
- Install MongoDB Database Tools for [MongoDB](mongodb.md).
- Install age, age-keygen, and rclone for [encrypted remote backups](remote.md). Use the native database tools for the final restore.

[Release v0.1.0](https://github.com/lelianto/dbraft/releases/tag/v0.1.0) was published under the original Backup Center name and contains an executable called `backup-center`. Its commands and `BACKUP_*` settings are covered by the compatibility notes in the [configuration guide](configuration.md). Build from the current source for the DBRaft executable and version command.
