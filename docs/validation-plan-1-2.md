# Plan 1 and Plan 2 validation

Run these commands from a Linux or Ubuntu WSL checkout. The drills create and clean up temporary data, start isolated loopback database instances, and use an rclone local remote. Run the database drills as a non-root user with permission to initialize the local instances.

```sh
go test ./...
go vet ./...
go test -race -count=1 ./...
bash tests/restore-drill.sh
bash tests/mongo-restore-drill.sh
```

Use Go 1.23 or later, PostgreSQL server and client tools, `age`, `rclone`, `jq`, and `curl`. The MongoDB drill also requires `mongod`, `mongosh`, `mongodump`, and `mongorestore`. The [CI workflow](../.github/workflows/ci.yml) defines the PostgreSQL drill job.

The 2026-12-17 Ubuntu WSL run passed all five commands above with Go 1.26.8, PostgreSQL 18.7, rclone 1.60.1-DEV, and MongoDB 8.0.40. The PostgreSQL drill reported that cutover and rollback switched libpq connections and refused unreconciled or changed data. The MongoDB drill recovered both fixture documents and verified the metadata inventory.

| Area | Reproducible checks |
| --- | --- |
| PostgreSQL selective backup | The [PostgreSQL drill](../tests/restore-drill.sh) checks selective schema and table exports, identifier case, dependency inclusion, and rejection when required objects are missing. |
| Backup and restore | The PostgreSQL drill checks archive and manifest verification, direct restore, rejection of a populated target, and recovery of fixture rows from cron and interval backups. |
| Hosted metadata | The PostgreSQL drill uses [mock HTTP responses](../internal/cli/provider_metadata_test.go) to check Supabase and Neon inventory packaging and archive recovery. |
| MongoDB | The [MongoDB drill](../tests/mongo-restore-drill.sh) verifies that fixture documents and inventory can be recovered from an encrypted backup. |
| PostgreSQL migration | The PostgreSQL drill checks masked rows and reconciliation, interruption and resume, archive tampering, and recovery after a committed restore. |
| P1 regression | The PostgreSQL drill checks that masking refuses an FK update cascade that could fire a subscriber trigger and that the migration target remains empty. |
| P2 regression | The PostgreSQL drill changes a view after cutover, checks that rollback refuses the drift and keeps the route on target, then restores the definition and checks that rollback switches the route back to source. |

Coverage uses synthetic fixtures. Hosted API behavior was exercised with mocks. This validation covers a local rclone backend and libpq service-file routing. Live provider access, cloud storage behavior, and application-specific traffic draining require their own tests.

## Dashboard integration check

A Chrome session against the Ubuntu WSL dashboard used three saved synthetic PostgreSQL connections and a local rclone remote. The session verified that a connection without backup storage shows the setup empty state, submitted a selective backup, and observed its verified backup ID and stage states. The backup restored two fixture rows into a separate empty database.

The Migration page submitted the masking policy, showed all six stages complete, and displayed the committed reconciliation result. The API rejected a cutover request without confirmation. Chrome then confirmed cutover and rollback and observed their respective target and source route states. A PostgreSQL query checked that the two target emails were masked. The dashboard's authenticated API suite also exercises the saved-connection backup path and its stage response.

## Live Neon PostgreSQL

On 2026-12-17, DBRaft ran against a dedicated Neon PostgreSQL 17 test project from Ubuntu WSL. Four fresh Neon databases provided the synthetic source, restore target, migration target, and scratch maintenance connection. DBRaft saved all four through Connections, authenticated over verified TLS, and used an encrypted local rclone remote.

- Selective backup of the fixture schema passed signed manifest verification. Restore recovered two rows and their view. Retrying the restore into the populated target was rejected.
- Migration exported and masked the fixture, then stopped at the target emptiness check. Catalog inspection showed that the new Neon database contained only the provider's default table and sequence privileges in the public schema. After the target check accepted those protected Neon defaults, the same checkpoint resumed and committed a reconciled migration. PostgreSQL queries confirmed two masked target rows and the original synthetic source values.
- Cutover required an explicit confirmation. New libpq sessions connected to the migration target after cutover and to the source after rollback.
- The local PostgreSQL drill checks that a user-defined default grant still blocks restore.

This run covered Neon's PostgreSQL endpoints. Neon management API metadata coverage still uses mocks, as does Supabase API metadata coverage.

## Live Supabase PostgreSQL

On 2026-12-17, DBRaft used the Session pooler on port 5432 for a dedicated Supabase PostgreSQL 17 project. Four saved connections used the project's official CA certificate and verified TLS. The source, restore destination, and migration target used separate fixture databases. The scratch connection used the project's maintenance database to create a temporary scratch database.

The selective encrypted backup passed signed manifest verification over a local rclone remote. Restore recovered two synthetic rows and their view. A repeated restore into the populated destination was rejected.

Migration initially stopped after masking because Supavisor held an idle backend on DBRaft's temporary scratch database. A subsequent source export stalled while its server session was idle in a transaction. Once the stalled client was stopped and the checkpoint resumed, the cleanup path removed the job-owned scratch database and the migration committed after reconciliation. Direct PostgreSQL had no IPv6 route from this WSL host, so the verification used the Session pooler throughout.

New libpq sessions connected to the Supabase migration target after cutover and to the source after rollback. The target contained two masked rows, and both original fixture values remained on the source.
