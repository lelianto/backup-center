# Bukti validasi DBRaft

Dokumen ini menyimpan bukti uji live per provider. Rilis tidak diterbitkan jika provider berstatus **Wajib rilis** di [rencana pengembangan](development-plan.md) belum punya bukti terbaru. Cara menjalankan uji ada di [uji live provider](live-testing.md).

## Uji live otomatis

Uji berikut berjalan di GitHub Actions Linux dengan fixture sintetis dan backend rclone lokal. Kolom durasi memakai resolusi satu detik dan mencatat backup CLI serta pengambilan arsip berdasarkan ID. Restore native ke target terpisah diverifikasi setelah pengambilan arsip.

| Tanggal | Commit/tag | Provider | Jalur | Hasil | Backup | Restore | Bukti |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 2026-12-16 | `5018d22` | SQLite | CLI | Lulus, integritas snapshot dan penulisan paralel terverifikasi | <1 dtk | <1 dtk | [Go CI](https://github.com/lelianto/dbraft/actions/runs/49810738825) |
| 2026-12-16 | `2f11040` | MySQL 8.4.13 | CLI dan worker via TLS | Lulus, hasil restore kedua arsip cocok dengan fixture sumber | 1 dtk | <1 dtk | [Job MySQL](https://github.com/lelianto/dbraft/actions/runs/49811462015/job/153469334651) |
| 2026-12-16 | `2f11040` | MariaDB 11.4.14 | CLI dan worker via TLS | Lulus, hasil restore kedua arsip cocok dengan fixture sumber | <1 dtk | <1 dtk | [Job MariaDB](https://github.com/lelianto/dbraft/actions/runs/49811462015/job/153469334452) |

## Bukti manual 16 Desember 2026

Data sintetis. Remote Google Drive memakai OAuth client dengan scope `drive.file`.

| Tanggal | Provider / jalur | Skenario | Hasil | Durasi | Catatan |
| --- | --- | --- | --- | --- | --- |
| 2026-12-16 | PostgreSQL 17 (lokal) | Backup CLI ke Drive, `pg_restore` ke database terpisah | Lulus, 3 baris cocok | - | Drill CLI |
| 2026-12-16 | MongoDB 7 (lokal) | Backup CLI ke Drive, `mongorestore` ke database terpisah | Lulus, 2 dokumen cocok | - | Drill CLI |
| 2026-12-16 | Neon PostgreSQL 17 | Backup CLI ke Drive, `pg_restore` lewat TLS ke project terpisah | Lulus, 3 baris cocok | - | Drill CLI |
| 2026-12-16 | Supabase Free | Backup CLI ke Drive, SQL dari arsip dijalankan lewat SQL Editor | Lulus, 3 baris cocok | - | Bukan `pg_restore` langsung; backup dari sumber Supabase hosted belum diuji |
| 2026-12-16 | Neon + dashboard + Google Drive | Onboarding dashboard, backup, verifikasi manifest, restore ke database kosong | Lulus, 2 baris cocok | Backup 41,2 dtk; restore 22,1 dtk | Uji staging |
| 2026-12-16 | MongoDB lokal + dashboard | Backup terenkripsi ke storage lokal, restore ke database terpisah | Lulus, 2 dokumen cocok | - | Uji staging |
| 2026-12-16 | SendMQ + worker + Drive | Trial dan satu jadwal otomatis lewat proxy HTTPS, restore ke Neon terpisah | Lulus, 2 baris cocok | Restore 10,9 dtk | Key Console belum punya scope jadwal; jadwal dashboard dengan SendMQ nyata belum diuji |

## Belum teruji

- Backup dari sumber Supabase hosted dan `pg_restore` langsung ke Supabase.
- Jadwal dashboard dengan SendMQ nyata ber-scope `schedules:read` dan `schedules:write`.
- Uji live AWS RDS/Aurora, MongoDB Atlas, dan Cloud SQL/Azure.
- Backup ke AWS S3 nyata dan validasi Object Lock.
- Backup ke R2, B2, MinIO, GCS, atau Azure Blob.
- Worker hasil deployment AWS dan EventBridge Scheduler.
