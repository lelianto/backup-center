# Roadmap

## Available

- Local logical exports of PostgreSQL, Supabase PostgreSQL, and MongoDB.
- Optional encrypted remote backup and archive recovery via rclone, with Google Drive tested using synthetic PostgreSQL data.
- Local validation of tools and settings for encrypted backups with `dbraft check-config`.
- Archive retrieval by backup ID, with disposable restore drills for PostgreSQL and MongoDB using the local rclone backend.
- Optional backup worker, SendMQ scheduling, recovery verification, and preview with confirmed retention deletion through the dashboard.

## Proposed priorities

1. Extend the restore drills to a dedicated cloud test destination. Record the last successful drill and the time it took to recover. See [NIST CSF 2.0 PR.DS-11](https://nvlpubs.nist.gov/nistpubs/CSWP/NIST.CSWP.29.pdf#page=25).
2. Add per-database dashboard roles and audit events for backup, recovery, and schedule changes. Apply least privilege at each API route and exclude secrets from audit records. See [NIST CSF 2.0 PR.AA-05](https://nvlpubs.nist.gov/nistpubs/CSWP/NIST.CSWP.29.pdf#page=25).
3. Add manifest key IDs and a verification keyring so operators can rotate the signing key while recovering older backups. Test rotation and recovery before introducing the new manifest format. See [OWASP Secrets Management](https://cheatsheetseries.owasp.org/cheatsheets/Secrets_Management_Cheat_Sheet.html#27-secret-lifecycle).
4. Validate object-lock support on a dedicated storage backend. Use separate credentials for writing, recovery, and retention changes before enabling automatic deletion.

Managed connections can restore through the dashboard to a separate empty database. The CLI can still recover a local archive for the native database restore tools. [Recovery](recovery.md)
