# End-to-End Supabase Backup and Restore Example

This worked example walks from a disposable Supabase project to an encrypted, manifest-verified recovery point in your own Google Drive, and then restores the synthetic fixture into an isolated empty database with a row-count and content check.

> [!NOTE]
> All hostnames, project references, passwords, and folder names below are placeholders. Never commit real Supabase project refs, database URLs, passwords, OAuth tokens, or `age` private keys to Git.

## Coverage and Limitations (PostgreSQL-Only Logical Dump)

`dbraft supabase` runs `pg_dump --format=custom` over mandatory verified TLS (`sslmode=verify-full`). It backs up accessible logical PostgreSQL objects (such as tables and rows in `public`), **not** a complete Supabase platform snapshot:

- **Included**: schemas, tables, rows, indexes, and constraints readable by your scoped backup role.
- **Excluded**: Supabase global roles/passwords, Storage bucket object bytes, Edge Functions, Vault/project settings, and external secrets.
- **Never restore blindly into a live Supabase project**: always restore into a separate empty database or disposable project and compare counts before cutover.

## 1. Create a Synthetic Fixture Table

In a **disposable** Supabase project (SQL Editor or `psql` as the project owner):

```sql
CREATE TABLE IF NOT EXISTS public.dbraft_drill_items (
  id INTEGER PRIMARY KEY,
  sku TEXT NOT NULL,
  label TEXT NOT NULL
);

TRUNCATE TABLE public.dbraft_drill_items;

INSERT INTO public.dbraft_drill_items (id, sku, label) VALUES
  (1, 'DRILL-001', 'synthetic-alpha'),
  (2, 'DRILL-002', 'synthetic-beta'),
  (3, 'DRILL-003', 'synthetic-gamma');
```

## 2. Create a Scoped Read-Only Backup Role

Create a dedicated least-privilege role for backups instead of using the superuser/owner password:

```sql
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'dbraft_backup_reader') THEN
    CREATE ROLE dbraft_backup_reader LOGIN PASSWORD 'REPLACE_WITH_STRONG_PASSWORD';
  END IF;
END
$$;

GRANT CONNECT ON DATABASE postgres TO dbraft_backup_reader;
GRANT USAGE ON SCHEMA public TO dbraft_backup_reader;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO dbraft_backup_reader;
GRANT SELECT ON ALL SEQUENCES IN SCHEMA public TO dbraft_backup_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public
  GRANT SELECT ON TABLES TO dbraft_backup_reader;
```

## 3. Choose the Connection Mode

Open your Supabase project → **Connect**:

| Mode | Port | Hostname format | Username format | When to use |
| --- | --- | --- | --- | --- |
| **Session pooler** (recommended for IPv4 hosts) | `5432` | `aws-0-REGION.pooler.supabase.com` | `dbraft_backup_reader.YOUR_PROJECT_REF` | Default for IPv4-only Linux servers and containers without the Supabase IPv4 add-on |
| **Direct connection** | `5432` | `db.YOUR_PROJECT_REF.supabase.co` | `dbraft_backup_reader` | Hosts with IPv6 connectivity or the Supabase IPv4 add-on |

Do **not** use the Transaction pooler on port `6543` for `pg_dump` or `pg_restore`. Download the Supabase root CA certificate from **Project Settings → Database → SSL Configuration** so `sslmode=verify-full` verifies the server certificate.

## 4. Run an Encrypted Backup to Google Drive

### Option A: Using the DBRaft Dashboard (with Google Drive OAuth)

Follow the provider and OAuth setup in [Dashboard onboarding](dashboard-onboarding.md):

1. Open **Connections → Supported databases → Connect Supabase**.
2. Paste your Session pooler (or Direct) URL on port `5432` and paste the Supabase CA PEM certificate.
3. Click **Test connection**, then **Save connection**.
4. In **Backup storage**, click **Generate and download age identity** (store the private key safely offline), enter a folder name such as `dbraft-supabase-drill`, and click **Connect Google Drive** (or select your existing `gdrive` rclone remote).
5. Open **Overview → Run backup**. Wait for status **Succeeded**.
6. Open **Recovery**, select the backup ID, click **Verify backup**, and optionally click **Download Recovery Kit** to save an offline verification/restore bundle.

### Option B: Using the DBRaft CLI

Prepare private (`0600`) credential and key files in a secure local directory:

```sh
umask 077
mkdir -p ./drill-secrets

# 1. PostgreSQL password file (never pass PGPASSWORD in the environment)
cat > ./drill-secrets/pgpass <<'EOF'
aws-0-REGION.pooler.supabase.com:5432:postgres:dbraft_backup_reader.YOUR_PROJECT_REF:REPLACE_WITH_STRONG_PASSWORD
EOF
chmod 600 ./drill-secrets/pgpass

# 2. Age encryption keypair and HMAC manifest signing key
age-keygen -o ./drill-secrets/age-identity.txt
chmod 600 ./drill-secrets/age-identity.txt
AGE_RECIPIENT="$(awk '/^# public key: / {print $4}' ./drill-secrets/age-identity.txt)"
openssl rand -base64 32 > ./drill-secrets/manifest.key
chmod 600 ./drill-secrets/manifest.key

# 3. Configure an rclone Google Drive remote (`gdrive`) with scope `drive.file`
#    See docs/remote.md for full rclone Google Drive setup.

# 4. Run preflight checks and encrypted backup
export PGHOST="aws-0-REGION.pooler.supabase.com"
export PGPORT="5432"
export PGUSER="dbraft_backup_reader.YOUR_PROJECT_REF"
export PGDATABASE="postgres"
export PGPASSFILE="$PWD/drill-secrets/pgpass"
export PGSSLROOTCERT="$PWD/drill-secrets/prod-ca-2021.crt"

export DBRAFT_REMOTE="gdrive:dbraft-supabase-drill"
export DBRAFT_AGE_RECIPIENT="$AGE_RECIPIENT"
export DBRAFT_MANIFEST_KEY_FILE="$PWD/drill-secrets/manifest.key"

dbraft check-config -source supabase
MANIFEST_REMOTE="$(dbraft backup -source supabase \
  | python3 -c 'import json,sys; print(json.load(sys.stdin)["Manifest"])')"
rclone copyto "$MANIFEST_REMOTE" ./drill-secrets/manifest.age.json
```

## 5. Verify the Recovery Point

Confirm the remote object is encrypted (`age-encryption.org/v1`) and verify its signed manifest before trusting the backup:

```sh
dbraft verify -manifest ./drill-secrets/manifest.age.json
```

## 6. Isolated Restore and Row-Count Verification

Always restore into a **separate, empty** target database (never overwrite a live project):

```sh
# 1. Verify and decrypt the archive locally
dbraft restore-archive \
  -manifest ./drill-secrets/manifest.age.json \
  -identity ./drill-secrets/age-identity.txt \
  -output ./drill-secrets/restored.dump

# 2. Inspect archive table of contents
pg_restore --list ./drill-secrets/restored.dump

# 3. Restore into a separate empty PostgreSQL target database over verified TLS
PGHOST="TARGET_HOST" \
PGPORT="5432" \
PGUSER="TARGET_OWNER" \
PGDATABASE="restore_target" \
PGPASSFILE="$PWD/drill-secrets/target.pgpass" \
PGSSLMODE="verify-full" \
PGSSLROOTCERT="$PWD/drill-secrets/target-ca.crt" \
pg_restore \
  --single-transaction \
  --exit-on-error \
  --no-owner \
  --no-privileges \
  --table=dbraft_drill_items \
  --dbname="restore_target" \
  ./drill-secrets/restored.dump
```

> [!TIP]
> On Supabase Free tier when restoring into a second disposable project without direct `pg_restore` access, convert the verified dump to SQL (`pg_restore --no-owner --no-privileges --table=dbraft_drill_items ./drill-secrets/restored.dump > restored.sql`) and run it in the disposable target project's SQL Editor.

### Compare Source and Restored Target

Run the same verification query on both the source database and the isolated restore target:

```sql
SELECT
  count(*) AS row_count,
  md5(string_agg(id || ':' || sku || ':' || label, '|' ORDER BY id)) AS content_md5
FROM public.dbraft_drill_items;
```

Expected result on both source and restored target:

- `row_count`: `3`
- `content_md5`: identical MD5 digest matching the 3 synthetic rows (`DRILL-001`, `DRILL-002`, `DRILL-003`).

## Tested Restore Paths

- **Automated TLS PostgreSQL drill (`tests/supabase-example-smoke.sh`)**: executes the exact fixture SQL, scoped `dbraft_backup_reader` role SQL, `dbraft backup -source supabase`, `dbraft verify`, `dbraft restore-archive`, `pg_restore --single-transaction --exit-on-error`, and row-count/MD5 comparison against PostgreSQL 18 (`pg_dump`/`pg_restore` 18.x).
- **Live Supabase PostgreSQL 17 validation**: recorded in [validation.md](validation.md) and [validation-plan-1-2.md](validation-plan-1-2.md) via Supabase Session pooler (`port 5432`) and Google Drive / S3 encrypted storage.
