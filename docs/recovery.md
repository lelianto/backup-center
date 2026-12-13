# Recovery (experimental)
Remote backup writes encrypted .age data, verifies it by streaming it back and comparing SHA-256 and size, then uploads a JSON sidecar. The sidecar is plaintext metadata only (path, size, hash, verification time); it is not signed. Keep a trusted copy separately; a remote attacker could replace both files. A failed verification or manifest upload can leave an orphan encrypted object.
Download the sidecar with rclone, verify its provenance, then:
  backup-center verify -manifest backup.age.json
  backup-center restore-archive -manifest backup.age.json -identity /secure/identity.txt -output recovered.dump
Use a private local directory: recovered.dump is plaintext. Inspect with pg_restore --list and restore only to an isolated disposable database using compatible tools. No automatic database restore or production overwrite is implemented.
Retention Plan is a library-only dry-run candidate selector. Supply entries for one database from a trusted inventory; verification flags must reflect actual verification. It keeps all unverified entries, at least two verified backups and all backups within maxAge. No remote deletion is implemented. A future deletion feature must reverify and require restore-tested recovery points, explicit approval and concurrency protection.
Pipeline tests use real age and rclone local backend, not Google Drive. CI installs both tools. PostgreSQL integration test remains opt-in.
