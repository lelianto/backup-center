# CLI reference

Run `dbraft --help` for the available commands or `dbraft --version` to identify the build. Releases show the stamped release version. Source builds show the version reported by Go when available, or `DBRaft devel` for an unversioned build.

| Command | Result |
| --- | --- |
| `dbraft import -input FILE -output FILE` | Copies an existing export to a new local file |
| `dbraft postgres -output FILE` | Exports a PostgreSQL database |
| `dbraft supabase -output FILE` | Exports a Supabase PostgreSQL database |
| `dbraft mongo -output FILE` | Exports a gzip-compressed MongoDB archive |
| `dbraft sqlite -output FILE` | Exports a consistent SQLite database snapshot |
| `dbraft mysql -output FILE` | Exports a MySQL or MariaDB SQL dump |
| `dbraft mariadb -output FILE` | Exports a MariaDB SQL dump |
| `dbraft backup -source SOURCE [-timeout DURATION]` | Exports, encrypts, uploads, and verifies a database backup with an automatically generated name |
| `dbraft check-config -source SOURCE [-timeout DURATION]` | Checks local tools and settings for encrypted backups |
| `dbraft remote-postgres -name NAME.age` | Creates a remote PostgreSQL backup with an explicit name |
| `dbraft remote-supabase -name NAME.age` | Creates a remote Supabase backup with an explicit name |
| `dbraft remote-mongo -name NAME.age` | Creates a remote MongoDB backup with an explicit name |
| `dbraft remote-sqlite -name NAME.age` | Creates a remote SQLite backup with an explicit name |
| `dbraft remote-mysql -name NAME.age` | Creates a remote MySQL backup with an explicit name |
| `dbraft remote-mariadb -name NAME.age` | Creates a remote MariaDB backup with an explicit name |
| `dbraft verify -manifest FILE` | Checks the manifest signature and remote ciphertext |
| `dbraft restore-archive -manifest FILE -identity FILE -output FILE` | Recovers the logical dump to a new local file |
| `dbraft restore-archive -id ID -identity FILE -output FILE` | Fetches and authenticates the manifest from `DBRAFT_REMOTE` and recovers the dump to a new local file |
| `dbraft serve` | Starts the configured backup worker |

`backup -source` accepts `postgres`, `supabase`, `mongo`, `sqlite`, `mysql`, or `mariadb`. The default timeout is 30 minutes. Durations use Go syntax, such as `2h`. See [configuration](configuration.md) for the prerequisites.

`check-config` accepts the same source names and defaults to a 10-second deadline. It checks for the dump tool (`pg_dump`, `mongodump`, `sqlite3`, or `mysqldump`/`mariadb-dump`), age, and rclone on `PATH`, reads the manifest key, tests the age recipient with empty input, and checks that rclone lists the configured remote. Database connectivity, remote access and write permissions, and archive recovery require a backup and restore drill.

Commands that write or recover an archive return JSON on stdout. `Path`, `Bytes`, and `SHA256` describe the output. The automatic-name `backup` command also returns `Manifest` and `ID`. Pass that `ID` back to `restore-archive` or use an existing archive's basename without `.age`. Remote backup digests describe ciphertext. `verify` exits successfully without writing a result on stdout. Errors and interactive progress go to stderr. DBRaft uses plain text without color codes.
