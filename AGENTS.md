# Backup Center
Self-hosted BYOS backup tool. Phase 1 is a local export engine, not production-ready.
Never commit credentials, real dumps, OAuth tokens or encryption keys.
Use context cancellation, fail closed, avoid overwriting backups, and test failure paths.
Future adapters: PostgreSQL/Supabase, MongoDB, encryption, Google Drive, SendMQ.
Do not upload unencrypted database exports. Test restores before production use.
Run go test ./... and go vet ./... before merging.
