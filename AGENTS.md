# DBRaft
Self-hosted database backup CLI with local exports and optional encrypted remote backups. The initial development phase focused on local exports.
Never commit credentials, real dumps, OAuth tokens or encryption keys.
Use context cancellation, fail closed, avoid overwriting backups, and test failure paths.
Do not upload unencrypted database exports. Test restores before production use.
Run go test ./... and go vet ./... before merging.
