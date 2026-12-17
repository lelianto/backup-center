# PostgreSQL migration

Use `dbraft migrate` for a one-time logical copy into an existing, empty PostgreSQL database. The command exports and verifies the source archive, restores it to a private scratch database, applies the masking policy, and verifies a second archive. It restores that masked archive and checks table data and definitions in the target transaction before issuing `COMMIT`. PostgreSQL archives must come from a trusted source because restore can execute code with the restore account's privileges.

## Connections

Each connection uses one TCP server with verified TLS. Set `PGHOST`, `PGPORT`, `PGUSER`, `PGPASSFILE`, and `PGSSLROOTCERT` for the source and repeat those settings with the appropriate prefix for scratch and target.

| Role | Settings |
| --- | --- |
| Source | Standard `PG*` variables, including `PGDATABASE`. Use a role that can read all data and schema objects to be migrated. |
| Scratch | `DBRAFT_MIGRATE_SCRATCH_PG*`, including `DBRAFT_MIGRATE_SCRATCH_PGDATABASE` for a maintenance database. The role needs `CREATEDB`, access to its generated scratch database through the password file, and permission to restore any required extensions. |
| Target | `DBRAFT_MIGRATE_TARGET_PG*`. Pass the existing empty target name explicitly with `-target-db`. Use a name distinct from the source and scratch maintenance database names. |

Use compatible `pg_dump`, `pg_restore`, and `psql`. The pipeline requires PostgreSQL 12 or newer. Scratch uses the same major version as the source. The target uses the same or a newer major version. Keep the target isolated from application writers during migration.

Run scratch on trusted, isolated infrastructure. It temporarily holds unmasked data and can retain traces in PostgreSQL WAL, server logs, or infrastructure backups. DBRaft revokes public connection access before enabling connections to the scratch database and drops the database during cleanup. Keep `TMPDIR` on a private volume because the command stages logical archives there. A forced process or host stop can leave both scratch data and temporary files behind.

## Masking policy

Provide exact, case-sensitive `schema.table` and column names in a JSON file. Use `strictPII` and declare all sensitive columns that must have rules. DBRaft validates that list and the actual staging schema. Operators must identify sensitive values outside those columns, such as in comments, function bodies, or related tables.

```json
{
  "targetEnvironment": "staging",
  "strictPII": true,
  "requiredColumns": ["app.customers.email", "app.customers.notes"],
  "rules": [
    {"table":"app.customers","column":"email","strategy":"email"},
    {"table":"app.customers","column":"notes","strategy":"nullify"}
  ]
}
```

`email` creates an address under `masked.invalid`, and `hash` creates a pseudonym. Both use a fresh salt for each migration and are stable for repeated values within the same column and run. `redact` writes `[REDACTED]`, `constant` uses the rule's `constant` string, and `nullify` sets values to SQL NULL. String transformations require text or varchar. Generated columns, partition and inheritance families, and tables with user triggers, rewrite rules, or forced RLS are excluded from masking. Before writing any masked rows, DBRaft rejects columns that could cause a foreign key to cascade an update, set a referencing column to NULL, or set it to its default. This also covers changes that could affect a generated referenced column. Constraint violations abort the run. Foreign tables, foreign servers, materialized views, event triggers, and large objects are outside this pipeline.

```bash
dbraft migrate -target-db app_staging -mask-policy masking.json -timeout 2h
```

Success reports both archive digests, table and row totals, and `committed: true`. Reconciliation compares row counts and order-independent row checksums with the masked scratch database, along with column definitions, indexes, constraints, triggers, RLS policies, and view definitions and options. It rolls back on a mismatch. This pipeline excludes cluster roles and logical-replication subscriptions. Run application-level validation before directing traffic to the restored database.

## Checkpoint and resume

Give a new directory on a private, persistent local filesystem to the first invocation. Use the same source, scratch, and target connection settings and the same masking policy on resume.

```bash
dbraft migrate -target-db app_staging -mask-policy masking.json \
  -checkpoint-dir /secure/migrations/app-staging

dbraft migrate -target-db app_staging -mask-policy masking.json \
  -checkpoint-dir /secure/migrations/app-staging -resume
```

An interruption before the masked archive is ready restarts preparation, discarding the prior scratch database and taking a fresh source export. Once the checkpoint is ready, resume verifies the saved archive checksum and reuses that masked export. It does not reconnect to the source or rerun masking. A lock permits only one process to use a checkpoint directory at a time. The directory can contain sensitive dumps after an interruption, including an unmasked export if preparation was interrupted. Keep it private and use an encrypted volume where required.

DBRaft records a marker in the target's reserved `dbraft_migration` schema in the same transaction as the restore. If PostgreSQL committed before the checkpoint was saved, resume checks the marker and reports the existing commit without loading data again. Keep the marker while the checkpoint may be resumed. After success, DBRaft removes its staged archives and keeps the checkpoint record.

## Cutover and rollback

Cutover uses a dedicated libpq service file in the checkpoint directory. Keep the original connections and policy configured. Checkpoints created before the foreign-key masking and view checks require a fresh migration into a new empty target and checkpoint directory. Existing routing stays in place. This workflow is for consumers that are intended to use masked data after cutover.

Initialize the file and configure clients under the same operating-system account to read it. The file references the configured database users, CA files, and password files. Use absolute paths for the CA and password files. Avoid connection parameters that override the service settings.

```bash
dbraft migrate-route -target-db app_staging -mask-policy masking.json \
  -checkpoint-dir /secure/migrations/app-staging
export PGSERVICEFILE=/secure/migrations/app-staging/pg_service.conf
export PGSERVICE=dbraft
```

Stop writers and close existing connection pools on **both** databases before either switch. `-confirm-quiesced` records that operator confirmation. DBRaft checks that the checkpoint committed and reconciled, verifies the target marker, and compares current table data, table definitions, view definitions and options, and sequences on both databases to their migration baselines. It then replaces the service file atomically. Reconnect clients to load the selected endpoint.

```bash
dbraft migrate-cutover -target-db app_staging -mask-policy masking.json \
  -checkpoint-dir /secure/migrations/app-staging -confirm-quiesced

dbraft migrate-rollback -target-db app_staging -mask-policy masking.json \
  -checkpoint-dir /secure/migrations/app-staging -confirm-quiesced
```

Rollback changes the route while both databases still match their migration baselines. If either database has drifted, DBRaft keeps the current route. Changes made on the target after cutover require separate reconciliation before traffic can safely return to the source. The service file controls new libpq connections. Existing sessions, DNS, and connection strings outside the service file require separate coordination.
