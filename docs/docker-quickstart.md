# Local Docker Compose Quickstart

Try the DBRaft dashboard and encrypted backup/restore loop locally on loopback (`127.0.0.1:3000`) with a disposable PostgreSQL 17 database and zero cloud credentials.

## 1. Provision a dashboard password

Generate a random password of at least 32 ASCII characters (never commit `.env` to Git):

```sh
umask 077
printf 'DBRAFT_DASHBOARD_PASSWORD=%s\n' "$(openssl rand -hex 24)" > .env
```

The `dbraft-init` service automatically provisions a 32-byte `0600` managed encryption key (`/var/lib/dbraft/managed.key`) and a local `rclone` remote (`localdemo`) inside the persistent `dbraft-data` Docker volume on first start without overwriting existing keys.

## 2. Start the stack

```sh
docker compose config --quiet
docker compose up -d --build
```

Check the container health endpoint (returns `200 {"ok":true,"status":"ok",...}`):

```sh
curl -fsS http://127.0.0.1:3000/api/health
```

## 3. Run your first encrypted backup and restore

1. Open `http://127.0.0.1:3000` in your browser and sign in with username `admin` and the password from `.env`.
2. In **Connections**, connect **PostgreSQL** using the internal demo container URL:
   - Source (`demo_source`): `postgresql://dbraft_demo:demo_only_not_for_production_12345@demo-postgres:5432/demo_source?sslmode=disable`
   - Optional empty restore target (`demo_restore`): `postgresql://dbraft_demo:demo_only_not_for_production_12345@demo-postgres:5432/demo_restore?sslmode=disable`
3. Under **Manage → Backup storage**, click **Generate and download age identity** (save the private identity locally), choose **Existing storage** (`localdemo`), set folder `/var/lib/dbraft/backups`, and save.
4. Click **Run backup** in **Overview**, open **Recovery**, and click **Verify backup** to validate the HMAC-SHA256 manifest and ciphertext integrity.
5. In **Connections → Manage → Restore and verify archives**, upload your age identity and restore into `demo_restore`. Confirm all 3 synthetic rows match:

```sh
docker compose exec demo-postgres psql -U dbraft_demo -d demo_restore -c 'SELECT code, display_name FROM demo_customers ORDER BY code;'
```

## 4. Cleanup

Stop containers and remove the disposable volumes and `.env`:

```sh
docker compose down -v
rm -f .env
```
