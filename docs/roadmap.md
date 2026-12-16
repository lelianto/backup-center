# Roadmap

## Available

- Local logical exports of PostgreSQL, Supabase PostgreSQL, and MongoDB.
- Optional encrypted remote backup and archive recovery via rclone, with Google Drive tested using synthetic PostgreSQL data.
- Optional backup worker, SendMQ scheduling, recovery verification, and dry-run retention through the dashboard.

## Under consideration

- Simpler storage configuration and validation.
- Documented restore drills for more source and storage combinations.
- Broader destination support based on end-to-end recovery testing.

Retention currently reports candidates. Recovery writes an archive for the native database restore tools. See [recovery](recovery.md) for the current operational workflow.
