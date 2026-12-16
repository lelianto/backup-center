# Database isolation

Run one worker per database. Give each worker its own OS identity or container, database credentials, persistent `DBRAFT_STATE_DIR`, remote folder and credentials, age recipient, manifest HMAC key, delivery bearer token, and management bearer token. Use distinct storage credentials where the backend permits folder restriction. Keep the age identity offline. Never reuse a database ID for another database, because the dashboard keeps history and retention policy under that ID.

The worker defaults to `127.0.0.1:8080`. On a shared host, set a different loopback port with `DBRAFT_LISTEN_ADDR` for each worker. Route each SendMQ-facing HTTPS endpoint to its worker's `POST /backup` only. The dashboard needs private access to `GET/POST /backup` and `/manage/*`. Keep the private routes off the public proxy. For remote workers, use a distinct private HTTPS origin and network access controls for each worker. The worker binary serves HTTP behind the private TLS proxy.

Use the [Caddy trigger example](../deploy/sendmq-trigger.caddy) for a dedicated public hostname. Set `DBRAFT_PUBLIC_HOST` to that hostname and `DBRAFT_WORKER_UPSTREAM` to the loopback or private worker address. The public proxy routes only `POST /backup` with a delivery ID. The worker validates the bearer token. Limit request rates at the public edge and keep authorization headers out of logs. `bash tests/trigger-proxy.sh` verifies the example with a disposable Docker container and synthetic credentials.

Set `DBRAFT_DATABASES_FILE` on the dashboard to the path of a server-managed JSON registry and `DBRAFT_MANAGEMENT_STATE_DIR` to a private persistent directory writable by the dashboard. The registry references environment variable names. Provide the corresponding token values through the deployment's secret manager. For example:

```json
[
  {
    "id": "orders",
    "name": "Orders",
    "type": "postgres",
    "workerOrigin": "http://127.0.0.1:8080",
    "workerTokenEnv": "ORDERS_DELIVERY_TOKEN",
    "managementTokenEnv": "ORDERS_MANAGEMENT_TOKEN",
    "publicTarget": "https://orders-backup.example.com/backup",
    "sendmqKeyEnv": "ORDERS_SENDMQ_KEY"
  },
  {
    "id": "catalog",
    "name": "Catalog",
    "type": "mongo",
    "workerOrigin": "http://127.0.0.1:8081",
    "workerTokenEnv": "CATALOG_DELIVERY_TOKEN",
    "managementTokenEnv": "CATALOG_MANAGEMENT_TOKEN"
  }
]
```

For each worker, set its `DBRAFT_WORKER_TOKEN` and `DBRAFT_MANAGEMENT_TOKEN` to the matching dashboard variables. Omit both `publicTarget` and `sendmqKeyEnv` for databases without scheduling. Use a dedicated SendMQ workspace/key for each scheduled database with `schedules:read` and `schedules:write`. Each configured origin, public target and worker bearer token must be unique. The dashboard exposes only database IDs, display names and source types in inventory. Backup requests, history, schedules, quota, policy and recovery use the selected database. One dashboard admin can access every enrolled database.

An owner or admin can set the required `permissions` through the SendMQ create-key API. The Console's standard **Generate Key** action creates a jobs key. Verify that the schedule-list API accepts the configured key before setting up the first schedule. [SendMQ key permissions](https://sendmq.com/docs#api-keys)

Enroll or remove databases through deployment configuration. Dashboard SQLite files store each database's own policy and execution history under `DBRAFT_MANAGEMENT_STATE_DIR/<id>/management.sqlite`. The central dashboard needs network access to the workers and its own state directory. Storage and manifest credentials stay on the workers.

For a single existing installation, leave `DBRAFT_DATABASES_FILE` unset. The dashboard uses the existing loopback worker and SQLite state directory. Configure the same new `DBRAFT_MANAGEMENT_TOKEN` on the worker and dashboard to enable verified retention and recovery. If migrating to the registry, copy the existing dashboard SQLite file to the corresponding database's new state directory with the dashboard stopped.
