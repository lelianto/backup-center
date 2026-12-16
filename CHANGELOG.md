# Changelog

## v0.3.0

- Added dashboard onboarding and a connection catalog for Neon, Supabase, PostgreSQL, and MongoDB, with each saved connection mapped to its backup provider and folder.
- Added managed backup destinations for Google Drive, S3-compatible storage, and existing rclone remotes. The dashboard can open a Drive folder and shows archive usage separately from provider quota.
- Added configuration checks, local exports, encrypted backup runs with per-run timeout, signed-manifest verification, and restore into a separate empty managed database.
- Added explicit retention deletion after a preview and HTTPS webhook delivery for failures and late backups.
- Added a managed SendMQ delivery route and dashboard controls for paused schedules and trial runs. Live scheduling requires a SendMQ key with schedule permissions.
- Added a shared responsive dashboard layout, a pure-black dark theme, and lightweight Light and Dark empty-state illustrations.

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
