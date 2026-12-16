# Bukti validasi DBRaft

Dokumen ini menyimpan bukti uji live per provider. Rilis tidak diterbitkan jika provider berstatus **Wajib rilis** di [rencana pengembangan](development-plan.md) belum punya bukti terbaru. Cara menjalankan uji ada di [uji live provider](live-testing.md).

## Uji live otomatis

Belum ada hasil uji live otomatis. Lengkapi baris berikut setiap kali `tests/live/` atau workflow live dijalankan.

| Tanggal | Commit/tag | Provider | Jalur | Hasil | Backup | Restore | Bukti |
| --- | --- | --- | --- | --- | --- | --- | --- |
| - | - | - | - | - | - | - | - |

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
- Uji live SQLite, MySQL, dan MariaDB (skrip dan fixture sudah tersedia; hasil belum tercatat).
