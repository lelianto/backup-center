# Changelog

## v0.2.0

- Added `dbraft check-config` to validate local tools, encryption settings, and the configured rclone remote before running an encrypted backup.
- Encrypted backup and recovery now require the manifest HMAC key to be a regular file with group and other permission bits disabled.
- `dbraft backup` returns an ID for `dbraft restore-archive -id`, which retrieves and verifies the manifest from the configured remote. Added a full MongoDB restore drill with synthetic documents.
- Renamed the project to DBRaft and introduced the `dbraft` command with branded help and a version command.
- Added `DBRAFT_*` configuration names while retaining the legacy executable build target and environment variables.
- Applied the supplied visual identity to the README and dashboard and reorganized installation, CLI, configuration, and recovery guidance.
- Documented live Google Drive restore drills for PostgreSQL 17, MongoDB 7, Neon PostgreSQL 17, and the Supabase SQL Editor. All restored fixtures matched their sources.

## v0.1.0

[First open-source release](https://github.com/lelianto/dbraft/releases/tag/v0.1.0), published under the Backup Center name. Includes local logical exports, encrypted remote backups with signed manifests, archive recovery, and the optional worker and dashboard.
