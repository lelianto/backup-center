# Encrypted Google Drive backups (experimental)
Install age, age-keygen, rclone and compatible PostgreSQL client tools.
Generate an age identity offline with age-keygen -o identity.txt. Keep the identity offline, outside Drive and Git; use only its public recipient on the worker.
Configure a Google Drive remote using rclone config; protect its OAuth configuration.
Set BACKUP_AGE_RECIPIENT to the public recipient and BACKUP_REMOTE to e.g. drive:backups.
Set PostgreSQL connection variables as in docs/postgresql.md.
Run backup-center remote-postgres -name unique-backup.age (or remote-supabase).
The remote command streams pg_dump into age, stores only encrypted output in a private temporary directory, then invokes rclone copyto --immutable. Use a unique name each run; immutable is not a distributed lock or object retention guarantee.
Local import/postgres/supabase commands remain plaintext and are not uploaded by this tool.
The SHA-256 is of ciphertext. Remote read-back and restore testing are still pending. To recover, download the ciphertext, decrypt with age -d -i identity.txt, then validate and restore in a disposable database.
Integration test: set BACKUP_CENTER_INTEGRATION=1 with disposable TLS PostgreSQL connection variables and run go test ./internal/postgres -run TestLivePostgres. This validates archive listing, not full restoration.
