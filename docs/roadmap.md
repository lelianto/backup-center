# Roadmap

See the [development plan](development-plan.md) for the phased direction, provider test matrix, and AWS path.

## Available

- Local logical exports of PostgreSQL, Supabase PostgreSQL, MongoDB, SQLite, MySQL, and MariaDB. SQLite and MySQL/MariaDB live validation is pending.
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

## Long-term product scope

DBRaft should be a self-hosted backup and disaster recovery platform for databases and application data. An operator should be able to recover on a replacement host or account using an encrypted backup, separately protected recovery keys, and native tools when the original database, worker, dashboard, or storage account is unavailable.

### Database coverage

| Order | Engines and providers | Recovery commitment |
| --- | --- | --- |
| 1 | PostgreSQL on self-hosted infrastructure, Neon, Supabase, RDS/Aurora, Cloud SQL, and Azure Database. MongoDB self-hosted and Atlas. | Certify logical backup and restore by provider and version. Publish permissions, object coverage, and verified recovery procedures. |
| 2 | MySQL and MariaDB on self-hosted infrastructure and selected managed services. SQLite on hosts and persistent volumes. | Verify MySQL and MariaDB independently, including data, schema, views, triggers, and explicitly supported routines and events. Verify SQLite backup consistency during concurrent writes. |
| 3 | SQL Server, Redis and Valkey, ClickHouse, and CockroachDB. | Build engine-specific adapters with published coverage for native artifacts, topology, versions, and managed-service restrictions. |
| 4 | Oracle Database, Cassandra and ScyllaDB, OpenSearch and Elasticsearch, DynamoDB, and other managed data services. | Qualify each adapter against the topology and restore destinations it declares. Use provider export or snapshot APIs where those provide the recoverable artifact. |

Publish a compatibility matrix by engine, version, topology, provider, backup mode, and restore target. Track logical export, native snapshot, incremental backup, and point-in-time recovery independently for each entry. Use a common catalog and job lifecycle with capability checks in the CLI and dashboard.

### Backup and recovery capabilities

| Stage | Scope | Completion gate |
| --- | --- | --- |
| Verified logical recovery | Full database and selective schema, table, or collection backups with dependency handling. Include supported objects such as indexes, sequences, views, triggers, and routines. | Restore to a separate empty target and validate data, declared objects, and representative application queries. Publish exclusions and permissions. |
| Large database recovery | Native physical backups, snapshots, and incremental chains where supported. Include bandwidth limits, resumable transfers where supported, and retention aware of backup dependencies. | Restore a representative large dataset after an interrupted transfer. Verify every dependency and measure recovery time. |
| Point-in-time recovery | PostgreSQL WAL, MySQL/MariaDB binlogs, and topology-appropriate MongoDB mechanisms or managed-service recovery APIs. Display the verified recovery window and latest usable point. | Restore to a chosen timestamp across multiple backup cycles. Detect missing logs and prevent retention from removing required dependencies. |
| Application recovery | Group database backups, file trees, persistent volumes, object storage, and explicitly selected non-secret configuration in a single recovery manifest. Start with PostgreSQL and Supabase Storage. | Restore an application into an isolated environment and verify that database records resolve to restored files. Record each component’s capture time and consistency guarantees. |
| Site recovery | Support encrypted copies across accounts or regions, immutable retention where available, and isolated or offline recovery copies. Carry a portable catalog and recovery instructions. | Recover from a secondary copy on a clean host with the original dashboard, worker, and primary storage unavailable. Test access with separately held recovery credentials and keys. |

### Platform capabilities

- Operate multiple workers through a durable job registry with restart reconciliation, cancellation, deduplication, and resource limits. Expose the same recovery points and job results in the CLI, API, and dashboard.
- Provide self-hosted scheduling, infrastructure deployment examples, and policy per database or application. Alert on missed backups, verification failures, and recovery windows that fall short of policy.
- Separate backup, restore, and retention permissions. Record audit events, support key rotation while retaining access to older archives, and guard destructive restores with explicit authorization.
- Encrypt remote backup data before upload, verify integrity at recovery, and preserve compatibility with previously published archive formats. Exercise failures involving missing keys, partial uploads, corrupted artifacts, and unavailable storage.
- Run scheduled restore drills against disposable targets. Report actual recovery point age and elapsed recovery time against the operator’s recovery point objective (RPO) and recovery time objective (RTO).

### Delivery sequence

Use the [development plan](development-plan.md) for the first production baseline. Follow it with portable logical recovery across the core engines, physical backup and PITR, application recovery, and site recovery. Add the broader engine families against the same recovery gates. Milestones depend on restore evidence and published compatibility rather than calendar dates. A successful upload records a backup job result. A successful drill records a separately verifiable recovery result.
