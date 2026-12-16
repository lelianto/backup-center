# Contributing to Backup Center

Start with an issue for changes to supported databases, storage backends, or the backup format. In a pull request, describe the user-visible change and include the checks you ran. Use disposable databases and synthetic fixtures. Keep real dumps, credentials, OAuth tokens, and encryption keys out of Git and issue attachments.

## Local checks

```sh
go test ./...
go vet ./...
go build ./cmd/backup-center
```

Run `go test -race ./...` and `bash tests/restore-drill.sh` when changing export, upload, recovery, or worker behavior. The drill's prerequisites are listed in the [recovery guide](docs/recovery.md). Format new Go code with `gofmt`. Preserve cancellation, no-overwrite behavior, and compatibility with existing backups. Cover the failure path when changing backup or restore behavior.

For dashboard changes, use Node 22.13 or later.

```sh
cd web
npm ci
npm audit --audit-level=high
npm run build
npm run typecheck
npm test
```

## Maintainer release checklist

- Require the Go and dashboard status checks and pull request review on the default branch.
- Enable private vulnerability reporting, Dependabot alerts, and available secret protection in the repository settings.
- Review the license and scan the full Git history before changing repository visibility.
- Exercise the quickstart and a full restore with a disposable database and a test Drive account for the first release. Include supported sources and any deployment limitations in the release notes.
