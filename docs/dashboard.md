# Dashboard

Use Node 22.13 or later. From `web`, run `npm ci` and `npm run dev`. Set `DBRAFT_DASHBOARD_PASSWORD` to a random ASCII secret of at least 32 characters and `DBRAFT_DASHBOARD_ORIGIN` to the exact HTTPS origin in deployment. Use HTTPS and restrict access to the dashboard. Sign in with the username `admin`.

Use the database picker to select the worker. The dashboard shows its execution history and storage quota, manages its SendMQ schedules and retention policy, and verifies backup recovery points. Select a schedule to edit, pause, run a trial, resume after confirming the trial backup succeeded, or delete it. Refresh schedules to update synchronization and trial status.

After recovery verification, download the signed manifest for the offline CLI. See the [management API](management.md) and [database isolation configuration](isolation.md).
