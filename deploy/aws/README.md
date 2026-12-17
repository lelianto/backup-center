# Deployment worker DBRaft di AWS

Contoh ini menjalankan satu worker DBRaft per database di EC2, menyimpan arsip terenkripsi ke bucket S3, dan memicu backup dengan EventBridge Scheduler. Worker memakai `dbraft serve`: backup dikirim ke `POST /backup` dengan bearer token, worker membuat dump, mengenkripsi dengan age, mengunggah dengan rclone, membaca ulang ciphertext, lalu menulis manifest bertanda tangan.

Kredensial database, age recipient, kunci manifest, token, dan konfigurasi rclone tetap berada di worker. Bucket S3 hanya menerima ciphertext dan manifest. Jangan buka port worker ke publik.

## Isi folder

- `Dockerfile`: image worker dengan `dbraft`, `age`, `rclone`, dan `postgresql-client` (Debian bookworm menyertakan versi 15; gunakan repo PGDG untuk PostgreSQL 16/17). Untuk MongoDB, SQLite, atau MySQL/MariaDB, pasang juga tool client yang sesuai di image atau host.
- `dbraft-worker.service`: unit systemd untuk worker di EC2 dengan state persisten di `/var/lib/dbraft`.
- `s3-backup-policy.json`: contoh IAM policy least privilege per prefix bucket. Ganti `REPLACE_BUCKET` dan `REPLACE_PREFIX`.
- `scheduler-forwarder/index.py`: fungsi Lambda yang meneruskan EventBridge Scheduler ke `POST /backup` dengan delivery ID stabil.

## 1. Siapkan EC2 dan worker

1. Buat instance EC2 kecil di subnet privat atau subnet dengan security group yang hanya mengizinkan akses masuk yang diperlukan. Pasang instance profile dengan policy S3 di atas (ganti placeholder sesuai bucket dan prefix, misalnya `dbraft/orders`).
2. Pasang tool: `dbraft` (build dari `./cmd/dbraft` atau salin dari image), `age`, `age-keygen`, `rclone`, dan `postgresql-client` versi minimal versi server database. Buat user sistem `dbraft`.
3. Buat `/etc/dbraft/worker.env` dengan pemilik `root:root` dan mode `0600` (dibaca systemd sebelum turun ke user `dbraft`). Isi minimal untuk PostgreSQL:

   ```sh
   DBRAFT_SOURCE=postgres
   DBRAFT_LISTEN_ADDR=127.0.0.1:8080
   DBRAFT_STATE_DIR=/var/lib/dbraft/state
   DBRAFT_WORKER_TOKEN=<token minimal 32 karakter>
   DBRAFT_MANAGEMENT_TOKEN=<token lain minimal 32 karakter>
   DBRAFT_REMOTE=s3:REPLACE_BUCKET/REPLACE_PREFIX
   DBRAFT_AGE_RECIPIENT=age1...
   DBRAFT_MANIFEST_KEY_FILE=/etc/dbraft/manifest.key
   PGHOST=<endpoint database>
   PGPORT=5432
   PGUSER=<role backup>
   PGDATABASE=<nama database>
   PGPASSFILE=/etc/dbraft/pgpass
   PGSSLROOTCERT=/etc/dbraft/ca.crt
   ```

   Buat `manifest.key` dengan `openssl rand -out /etc/dbraft/manifest.key 32`, pemilik `dbraft:dbraft`, dan mode `0600` (atau `0400`). Simpan salinan kunci manifest dan age identity di lokasi pemulihan terpisah. Buat `pgpass` (dan `rclone.conf` bila dipakai) dengan pemilik `dbraft:dbraft` mode `0600`, serta CA dengan mode `0644`.
4. Pastikan `rclone` dapat memakai bucket. Dengan instance profile, set konfigurasi rclone memakai kredensial instance:

   ```sh
   export RCLONE_CONFIG=/etc/dbraft/rclone.conf
   export RCLONE_CONFIG_S3_TYPE=s3
   export RCLONE_CONFIG_S3_PROVIDER=AWS
   export RCLONE_CONFIG_S3_REGION=ap-southeast-1
   export RCLONE_CONFIG_S3_ENV_AUTH=true
   rclone lsf s3:REPLACE_BUCKET/REPLACE_PREFIX/
   ```

   Untuk Docker, gunakan `-e DBRAFT_LISTEN_ADDR=0.0.0.0:8080`, mount direktori state (`/var/lib/dbraft`) secara read-write, mount file kredensial secara read-only (milik UID `10001` dengan mode `0600`/`0400`), dan publish port hanya ke jaringan privat. Image sudah memakai user non-root.
5. Pasang unit systemd:

   ```sh
   sudo install -m 0644 deploy/aws/dbraft-worker.service /etc/systemd/system/dbraft-worker.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now dbraft-worker
   ```

   Server HTTP worker memakai HTTP biasa. Letakkan TLS reverse proxy di depannya (termasuk bila dipanggil Lambda di dalam VPC, karena forwarder mensyaratkan `https://`). Pakai contoh proxy di `deploy/sendmq-trigger.caddy` yang hanya meneruskan `POST /backup`; jangan teruskan `GET /backup` atau `/manage/*`.

6. Uji dari host worker dengan data sintetis: jalankan `dbraft check-config -source postgres`, lalu `dbraft backup -source postgres`, `dbraft restore-archive -id ...`, dan `pg_restore` ke database kosong terpisah. Ikat hasilnya ke [docs/validation.md](../../docs/validation.md).

## 2. IAM dan S3

- Buat bucket dengan **Block Public Access** aktif, enkripsi default aktif, dan versioning sesuai kebijakan. Untuk Object Lock, buat bucket dengan Object Lock aktif sejak awal; validasi Object Lock dan pemisahan kredensial hapus ada di rencana pengembangan, belum ditegakkan worker.
- Policy `s3-backup-policy.json` membatasi daftar, baca, tulis, dan hapus ke satu prefix. Pisahkan izin hapus ke kredensial atau role lain jika retensi dijalankan terpisah. Untuk worker yang tidak menjalankan retensi, hapus statement `DeleteBackupObjects`.
- Kunci manifest dan age identity tidak boleh disimpan di bucket yang sama dengan arsip.

## 3. EventBridge Scheduler (opsional, pengganti SendMQ)

Gunakan Lambda `scheduler-forwarder/index.py` dengan runtime Python 3.12 di VPC yang sama dengan worker, atau arahkan ke endpoint HTTPS privat worker.

1. Buat fungsi Lambda dari `deploy/aws/scheduler-forwarder/index.py`. Atur environment:
   - `DBRAFT_WORKER_URL`: URL HTTPS yang berakhir `/backup`, misalnya `https://backup.example.com/backup`
   - `DBRAFT_WORKER_TOKEN`: harus sama dengan `DBRAFT_WORKER_TOKEN` worker
   Simpan token sebagai secret atau environment terenkripsi KMS; batasi izin baca ke fungsi ini saja.
2. Beri role Lambda izin jaringan yang diperlukan (ENI di VPC bila memanggil alamat privat), dan role EventBridge Scheduler izin `lambda:InvokeFunction` ke fungsi tersebut.
3. Buat schedule dengan AWS CLI. Ganti ARN, role, dan ekspresi cron:

   ```sh
   aws scheduler create-schedule \
     --name dbraft-orders-daily \
     --schedule-expression 'cron(0 2 * * ? *)' \
     --schedule-expression-timezone 'Asia/Jakarta' \
     --flexible-time-window Mode=OFF \
     --target '{"Arn":"arn:aws:lambda:ap-southeast-1:ACCOUNT:function:dbraft-scheduler-forwarder","RoleArn":"arn:aws:iam::ACCOUNT:role/dbraft-scheduler-role","Input":"{\"schedule_arn\":\"<aws.scheduler.schedule-arn>\",\"scheduled_time\":\"<aws.scheduler.scheduled-time>\"}"}'
   ```

   Lambda membentuk delivery ID dari ARN jadwal dan waktu pemicu terjadwal. Retry untuk kejadian yang sama memakai delivery ID yang sama. Perbarui input pada jadwal yang masih mengirim field `id` saat menerapkan Lambda ini. Worker menjawab `202` dan menjalankan backup di latar belakang. Jika worker sedang sibuk, worker menjawab `503`. Atur retry atau alarm di sisi EventBridge.

## 4. Alert dan freshness

- Kirim log worker ke CloudWatch Logs (driver `awslogs` untuk container, atau CloudWatch agent untuk systemd). Worker mencatat kegagalan dengan `event=backup_failed` dan ID eksekusi. Buat metric filter pada pola `"backup_failed"` dan alarm untuk nilai lebih dari nol.
- Jalankan probe freshness dari jaringan privat secara berkala:

  ```sh
  curl -fsS -H "Authorization: Bearer $DBRAFT_MANAGEMENT_TOKEN" \
    "http://WORKER:8080/manage/backup-freshness?maxAgeSeconds=93600"
  ```

  Respons non-`200` berarti `missing`, `stale`, atau error. Buat alarm untuk kegagalan probe. Jangan arahkan rute ini lewat proxy publik.
- Pantau juga usia backup sukses terakhir, durasi, kuota bucket, dan ruang disk state.

## 5. Batasan yang belum tercakup

- Object Lock: worker belum menetapkan retensi objek. Jangan mengaktifkan penghapusan otomatis pada bucket dengan Object Lock sebelum fitur validasi selesai.
- Image ini hanya memasang `postgresql-client` 15 dari Debian bookworm. Untuk PostgreSQL 16/17 gunakan repo PGDG, dan untuk MongoDB, SQLite, atau MySQL/MariaDB tambahkan tool client yang sesuai (`mongodb-database-tools`, `sqlite3`, `default-mysql-client` atau `mariadb-client`).
- Contoh ini belum mencakup ECS/Fargate dengan EFS, KMS untuk secret, atau Terraform/CloudFormation. Gunakan Secrets Manager atau SSM Parameter Store untuk menyimpan token dan kunci di produksi.
