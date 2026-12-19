# Hubungkan database dan Google Drive ke DBRaft

Dari dashboard yang masih kosong, klik **Start setup**. **Backup setup guide** di **Connections** memandu Anda untuk menguji dan menyimpan koneksi database, memilih tujuan backup, lalu menjalankan dan memverifikasi backup pertama. Panduan mengikuti koneksi yang dipilih. Untuk instalasi baru, siapkan dashboard dan pilih cara menghubungkan Drive di bagian [Setup satu kali untuk admin](#setup-satu-kali-untuk-admin).

## 1. Ambil URL koneksi database

Siapkan akun database khusus backup dengan izin baca pada data yang perlu dicadangkan. Koneksi berasal dari **server DBRaft**, jadi izinkan alamat keluar server atau jaringan privatnya di pengaturan database. Gunakan akses admin atau role penulis terpisah di database pemulihan ketika menjalankan restore. [Konfigurasi dan isolasi worker](isolation.md)

| Provider | Tempat mengambil URL dan pengaturan yang diperlukan |
| --- | --- |
| **Neon** | Buka proyek → **Connect**. Pilih branch, database, dan role backup. Matikan **Connection pooling** dan salin URL langsung. Gunakan host `*.neon.tech` tanpa `-pooler`. [Panduan Neon](https://neon.com/docs/connect/connect-from-any-app) |
| **Supabase** | Buka proyek → **Connect**. Pilih **Direct connection** jika server bisa menjangkau endpoint tersebut. Untuk server IPv4-only tanpa IPv4 add-on, pilih **Session pooler**. Keduanya memakai port `5432`. Salin hostname dan username sebagaimana ditampilkan, termasuk akhiran `.PROJECT_REF` pada username pooler. Gunakan password database. Jika diperlukan, unduh CA Supabase dari pengaturan SSL database. [Contoh end-to-end Supabase](supabase-example.md) · [Koneksi Supabase](https://supabase.com/docs/guides/database/connecting-to-postgres) · [CA dan TLS](https://supabase.com/docs/guides/platform/ssl-enforcement) |
| **PostgreSQL lain** | Minta host, port, nama database, username, password, dan CA tepercaya kepada admin database atau ambil dari console penyedia. Gunakan hostname yang tercantum pada sertifikat. [Panduan PostgreSQL DBRaft](postgresql.md) |
| **MongoDB / Atlas** | Di Atlas, buat **database user** dengan akses baca pada database sumber, lalu atur **Network Access** untuk server DBRaft. Buka **Connect → Drivers** dan salin URL. Isi nama database pada path, misalnya `/my_database` sebelum `?`. Untuk MongoDB self-hosted, gunakan endpoint TLS dan siapkan CA jika memakai sertifikat privat. [Panduan Atlas](https://www.mongodb.com/docs/atlas/driver-connection/) · [Panduan MongoDB DBRaft](mongodb.md) |

Contoh di bawah memakai hostname dan kredensial placeholder. Ganti dengan nilai Anda di kolom URL dashboard. Jika password memuat karakter URL seperti `@`, `:`, `/`, `#`, `%`, atau spasi, percent-encode bagian password saja. Contohnya `@` menjadi `%40`. Jangan kirim URL yang sudah berisi password lewat chat atau Git.

```text
postgresql://backup_reader:PASSWORD@db.example.com:5432/my_database
mongodb+srv://backup_reader:PASSWORD@cluster.example.com/my_database?authSource=admin
```

## 2. Tambah dan uji koneksi di dashboard

1. Masuk ke dashboard sebagai admin, lalu buka **Connections**.
2. Di **Supported databases**, klik **Connect** pada Neon, Supabase, PostgreSQL, atau MongoDB. Nama penyedia sudah terisi di formulir. Masukkan **Connection name**, lalu tempel URL ke **Database connection URL**.
3. Tempel sertifikat PEM di **CA certificate** bila database memakai CA privat atau CA penyedia yang belum dipercaya oleh server. Gunakan sertifikat CA, bukan private key.
4. Klik **Test connection**. Setelah muncul **Connection test passed**, klik **Save connection**. DBRaft menguji ulang koneksi sebelum menyimpan kredensial secara terenkripsi.
5. Klik **Open storage setup** di panduan. **Saved connections** menampilkan database sumber dan provider serta folder backup pada baris yang sama. Jika muncul **Destination needed**, klik **Manage** untuk memilih tujuan. Worker yang dikonfigurasi di server tetap bisa dibuka lewat **View backups**.

Tes koneksi memeriksa apakah server DBRaft bisa menjangkau dan masuk ke database. Backup pertama juga menguji izin baca untuk proses dump dan kemampuan menulis ke storage.

## 3. Hubungkan Google Drive

1. Pada **Backup storage**, isi **Backup folder**, misalnya `dbraft`. DBRaft membuat subfolder terpisah untuk koneksi ini.
2. Masukkan **Public age recipient** jika sudah punya. Jika belum, klik **Generate and download age identity**. Dashboard mengisi public recipient dan mengunduh file private identity. Simpan file itu di tempat yang terlindungi dan bisa diakses saat restore.
3. Pilih salah satu cara berikut.
   - **Connect Google Drive** jika admin telah mengaktifkan OAuth. Masuk dengan akun yang akan memiliki backup, tinjau izin, lalu setujui. Anda akan kembali ke dashboard dan melihat pesan **Google Drive connected**. Jika otorisasi perlu diperbarui, gunakan **Reconnect Google Drive** dengan akun yang sama.
   - **Existing storage** jika server sudah punya remote rclone Google Drive. Pilih nama remote, misalnya `gdrive`, lalu klik **Save storage**. Anda tidak perlu mengulang login Google di dashboard. [Setup remote rclone](remote.md)
4. Klik **Open in Google Drive** pada **Backup storage** atau **Recovery** untuk membuka folder dengan satu klik. Masuk ke Google dengan akun yang memiliki akses ke folder tersebut. Tombol menggunakan izin berbagi yang sudah berlaku di Drive.

## 4. Jalankan backup pertama dan periksa hasilnya

1. Setelah menyimpan tujuan backup, klik **Open Overview** di panduan, lalu klik **Run backup**. Biarkan **Execution ID** kosong agar DBRaft membuat ID. Kartu **Storage used** menampilkan tujuan storage dan ukuran arsip beserta manifest dari koneksi terpilih. Kuota disk atau akun ditampilkan terpisah bila tersedia.
2. Tunggu status **succeeded** di riwayat. Klik **Open Recovery**, pilih ID backup terbaru, lalu klik **Verify backup**. Hasil sukses menampilkan **Backup verified · Signed manifest ready** dan tautan **Open Schedules** untuk membuat jadwal rutin.
3. Klik **Open in Google Drive**. Untuk satu backup sukses, folder berisi `<backup-id>.age` yang terenkripsi dan `<backup-id>.age.json` yang berisi manifest bertanda tangan.
4. Sebelum memakai backup untuk produksi, uji pemulihan dari **Connections → Manage → Restore and verify archives**. Siapkan database target kosong yang terpisah, pilih recovery point, masukkan file age identity yang sesuai, pilih target, dan ketik nama database target. Klik **Restore to database**, lalu bandingkan baris atau dokumen uji di target dengan sumber. [Panduan recovery](recovery.md)

## Setup satu kali untuk admin

### Dashboard dan worker

Ikuti [perintah menjalankan dashboard di README](../README.md#run-the-dashboard-locally). Instal `dbraft`, `age`, `age-keygen`, `rclone`, dan tool database pada server yang sama dengan dashboard. PostgreSQL, Neon, dan Supabase memerlukan `psql`, `pg_dump`, serta `pg_restore`. MongoDB memerlukan `mongosh`, `mongodump`, serta `mongorestore`.

Untuk deployment, gunakan HTTPS dan isi `DBRAFT_DASHBOARD_ORIGIN` dengan origin yang benar-benar dibuka pengguna, tanpa path atau slash di akhir. Siapkan `DBRAFT_DASHBOARD_PASSWORD`, direktori state privat `DBRAFT_MANAGEMENT_STATE_DIR`, dan `DBRAFT_MANAGED_KEY_FILE` berisi 32 byte dengan izin `0600`. Simpan backup kunci ini secara terlindungi agar pengaturan terenkripsi dapat dipulihkan. [Referensi pengaturan server](dashboard.md#enable-managed-connections)

### Google Drive OAuth dari dashboard

1. Buat atau pilih proyek di Google Cloud Console. Di **APIs & Services → Library**, cari **Google Drive API**, lalu aktifkan.
2. Buka **Google Auth Platform**. Isi **Branding** dan pilih **Audience** sesuai pengguna aplikasi. Untuk aplikasi eksternal berstatus **Testing**, tambahkan akun Google yang akan menghubungkan Drive ke **Test users**. Di **Data Access**, tambahkan scope `https://www.googleapis.com/auth/drive.file` agar aplikasi mengakses file yang dibuat atau diberi akses oleh pengguna. [Konfigurasi OAuth Google](https://developers.google.com/workspace/drive/api/quickstart/js) · [Scope Drive](https://developers.google.com/workspace/drive/api/guides/api-specific-auth)
3. Buka **Clients → Create client**, pilih **Web application**, lalu isi **Authorized redirect URIs** sesuai origin server. Contohnya `https://backup.example.com/api/connections/google/callback` untuk produksi, atau `http://127.0.0.1:3000/api/connections/google/callback` untuk preview loopback. Jika preview berjalan di port lain, daftarkan port tersebut. Host, skema, port, dan path harus sama persis. [Kredensial Google](https://developers.google.com/workspace/guides/create-credentials) · [Aturan redirect URI](https://developers.google.com/identity/protocols/oauth2/web-server)
4. Simpan Client ID dan Client Secret di secret manager atau environment privat service sebagai `DBRAFT_GOOGLE_CLIENT_ID` dan `DBRAFT_GOOGLE_CLIENT_SECRET`. Isi `DBRAFT_DASHBOARD_ORIGIN` dengan bagian origin dari URI yang didaftarkan. Restart dashboard. Pada **Backup storage**, pastikan **Connect Google Drive** muncul.
5. Untuk backup rutin, sesuaikan status publikasi dan kebijakan OAuth dengan pengguna yang diizinkan. Google dapat mengakhiri refresh token setelah tujuh hari untuk aplikasi eksternal berstatus **Testing** yang memakai scope Drive. [Masa berlaku refresh token Google](https://developers.google.com/identity/protocols/oauth2#expiration)

Jika sudah punya remote Drive, lewati setup OAuth web. Pastikan konfigurasi rclone dapat dibaca oleh user service dashboard, lalu set `DBRAFT_RCLONE_CONFIG` ke file konfigurasi privat tersebut. Jika membuat remote baru, jalankan `rclone config`, buat remote bertipe `drive`, pilih scope `drive.file`, dan selesaikan login Google menggunakan OAuth client untuk rclone. Pastikan `rclone listremotes --long` menampilkan nama remote dengan tipe `drive`, lalu pilih remote itu di dashboard. [Panduan Google Drive rclone](https://rclone.org/drive/) · [Panduan storage DBRaft](remote.md)

## Jika ada kendala

| Gejala | Yang perlu diperiksa |
| --- | --- |
| **Test connection** gagal untuk Neon | Pakai URL langsung tanpa `-pooler`, periksa pilihan branch dan role, lalu pastikan host dapat dijangkau dari server DBRaft. |
| **Test connection** gagal untuk Supabase | Untuk server IPv4-only, coba **Session pooler** port `5432`. Periksa suffix username pooler, password database, dan CA. Port `6543` adalah transaction pooler. |
| **Test connection** gagal untuk MongoDB | Periksa IP access list Atlas, database user, nama database di path, dan rantai CA. |
| Tombol **Connect Google Drive** tidak muncul | Admin perlu menyetel kedua variabel Google OAuth dan origin dashboard yang valid. Jika sudah ada remote rclone, pilih **Existing storage**. |
| Google menampilkan `redirect_uri_mismatch` atau `access_denied` | Samakan origin dan callback dengan daftar redirect URI. Periksa apakah akun terdaftar sebagai pengguna uji atau termasuk organisasi yang diizinkan. |
| Drive menampilkan **Request access** | Buka tautan menggunakan akun Google yang menghubungkan storage atau akun yang memang diberi akses oleh pemilik folder. |
| Tes koneksi sukses tetapi backup gagal | Periksa izin dump pada schema dan tabel, kompatibilitas versi tool, hak tulis pada storage, dan riwayat eksekusi worker. |
