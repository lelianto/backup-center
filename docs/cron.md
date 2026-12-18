# Scheduled Backups with Linux Cron

Use `deploy/cron/dbraft-backup.sh` to run encrypted DBRaft CLI backups from a private Linux `crontab` without running a persistent worker daemon.

## 1. Install the wrapper and private config

Copy the wrapper script to an absolute path and create a `0600` configuration file outside Git:

```sh
sudo install -m 755 deploy/cron/dbraft-backup.sh /usr/local/bin/dbraft-backup.sh
sudo install -d -m 700 /etc/dbraft /var/lib/dbraft /var/log/dbraft
```

Create `/etc/dbraft/postgres-backup.env` with mode `0600` (the wrapper fails closed if group/world permissions are set):

```sh
# /etc/dbraft/postgres-backup.env (chmod 600)
DBRAFT_BIN=/usr/local/bin/dbraft
DBRAFT_SOURCE=postgres
PGHOST=db.example.internal
PGPORT=5432
PGUSER=backup_reader
PGDATABASE=app_production
PGSSLMODE=verify-full
PGSSLROOTCERT=/etc/dbraft/db-ca.pem
PGPASSFILE=/etc/dbraft/pgpass
DBRAFT_AGE_RECIPIENT=age1...
DBRAFT_REMOTE=s3backup:prod-backups/app
DBRAFT_RCLONE_CONFIG=/etc/dbraft/rclone.conf
DBRAFT_MANIFEST_KEY_FILE=/etc/dbraft/manifest.key
DBRAFT_CRON_LOCK_FILE=/var/lock/dbraft-postgres.lock
DBRAFT_CRON_LOG_FILE=/var/log/dbraft/postgres.log
DBRAFT_CRON_STATUS_FILE=/var/lib/dbraft/postgres-last-success.txt
DBRAFT_CRON_VERIFY=1
```

Restrict permissions on every secret file:

```sh
sudo chmod 600 /etc/dbraft/postgres-backup.env /etc/dbraft/pgpass /etc/dbraft/rclone.conf /etc/dbraft/manifest.key
```

## 2. Add the crontab entry

Run daily at `02:15` with an explicit `PATH` and absolute paths:

```cron
SHELL=/bin/bash
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

15 2 * * * /usr/local/bin/dbraft-backup.sh /etc/dbraft/postgres-backup.env >> /var/log/dbraft/cron-stderr.log 2>&1
```

## 3. Overlap protection and status monitoring

- **Overlap protection**: The wrapper acquires an exclusive non-blocking `flock` lock (`DBRAFT_CRON_LOCK_FILE`). If a previous run is still uploading, the new invocation logs `SKIP` and exits with code `75` without starting a concurrent backup.
- **Checking the last successful backup**: Read `DBRAFT_CRON_STATUS_FILE`, which is atomically replaced only after both encrypted upload and manifest verification (`dbraft verify`) succeed:

```sh
cat /var/lib/dbraft/postgres-last-success.txt
# timestamp_utc=2026-12-18T02:15:12Z
# source=postgres
# backup_id=backup-20261218T021501Z-...
# bytes=1048576
# duration_seconds=11
# verified=1
```

Monitor `timestamp_utc` (or the mtime of `DBRAFT_CRON_STATUS_FILE`) from your host monitoring system to alert on missed or failing runs.

## 4. Manual test and verification

Validate syntax and run the automated end-to-end test (disposable database, local rclone remote, permission failure check, and `flock` overlap check):

```sh
bash -n deploy/cron/dbraft-backup.sh
bash tests/cron-wrapper.sh
```

To test your own configuration manually before enabling cron:

```sh
sudo /usr/local/bin/dbraft-backup.sh /etc/dbraft/postgres-backup.env
cat /var/lib/dbraft/postgres-last-success.txt
tail -n 20 /var/log/dbraft/postgres.log
```
