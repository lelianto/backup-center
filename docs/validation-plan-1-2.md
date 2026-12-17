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
