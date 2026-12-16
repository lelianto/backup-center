import {createHash} from "node:crypto";
import {join} from "node:path";
import {dbraftEnv} from "./env";
import {managedConnections, managedEnabled, type ManagedConnection} from "./managed-connections";
import {managedWorkerOrigin} from "./managed-worker";
import {RequestError} from "./request-error";
import {store} from "./store";

type Event = {kind: string; execution?: string; since?: string};

function allowedHosts() {
  return new Set((dbraftEnv("ALERT_HOSTS") || "").split(",").map(host => host.trim().toLowerCase()).filter(Boolean));
}

export function notificationSummary(connection: ManagedConnection) {
  return {enabled: allowedHosts().size > 0, configured: !!connection.alerts, host: connection.alerts && new URL(connection.alerts.webhook).hostname,
    maxAgeSeconds: connection.alerts?.maxAgeSeconds};
}

export function alertDestination(input: Record<string, unknown>): NonNullable<ManagedConnection["alerts"]> {
  const {webhook, bearer, maxAgeSeconds} = input;
  let url: URL;
  try {
    if (typeof webhook !== "string" || webhook.length > 2048) throw Error();
    url = new URL(webhook);
    if (url.protocol !== "https:" || url.port || !allowedHosts().has(url.hostname) || url.username || url.password || url.hash) throw Error();
  } catch {
    throw new RequestError(400, "Use an HTTPS webhook on a host approved for notifications.");
  }
  if (bearer !== undefined && bearer !== "" && (typeof bearer !== "string" || !/^[\x21-\x7e]{1,512}$/.test(bearer))) {
    throw new RequestError(400, "The optional webhook bearer token is invalid.");
  }
  if (maxAgeSeconds !== undefined && (typeof maxAgeSeconds !== "number" || !Number.isSafeInteger(maxAgeSeconds) ||
      maxAgeSeconds < 60 || maxAgeSeconds > 365 * 86400)) {
    throw new RequestError(400, "Set a backup age between 60 seconds and one year.");
  }
  return {webhook: url.href, bearer: typeof bearer === "string" && bearer ? bearer : undefined, maxAgeSeconds};
}

export async function sendNotification(connection: ManagedConnection, event: Event, key: string) {
  if (!connection.alerts) throw new RequestError(409, "Save a webhook before sending a notification.");
  const {webhook, bearer} = alertDestination(connection.alerts);
  const response = await fetch(webhook, {method: "POST", redirect: "error", signal: AbortSignal.timeout(8_000),
    headers: {"Content-Type": "application/json", "Idempotency-Key": key, ...(bearer ? {Authorization: "Bearer " + bearer} : {})},
    body: JSON.stringify({database: connection.id, name: connection.name, ...event})});
  await response.body?.cancel();
  if (!response.ok) throw new RequestError(502, "The webhook rejected the notification.");
}

const digest = (value: unknown) => createHash("sha256").update(JSON.stringify(value)).digest("hex");

function writeIncident(connection: ManagedConnection, key: string, op: "has" | "put" | "clear") {
  const root = dbraftEnv("MANAGEMENT_STATE_DIR");
  if (!root) throw Error("Missing dashboard state directory");
  const sqlite = store(join(root, connection.id));
  try {
    if (op === "has") return !!sqlite.prepare("SELECT 1 FROM settings WHERE key=?").get(key);
    if (op === "clear") sqlite.prepare("DELETE FROM settings WHERE key=?").run(key);
    else sqlite.prepare("INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)").run(key, new Date().toISOString());
  } finally {
    sqlite.close();
  }
}

async function report(connection: ManagedConnection, event: Event) {
  const key = "notification-" + digest([connection.alerts?.webhook, event]);
  if (writeIncident(connection, key, "has")) return;
  await sendNotification(connection, event, key);
  writeIncident(connection, key, "put");
}

async function monitor(connection: ManagedConnection) {
  const fetchWorker = async (path: string) => {
    const origin = await managedWorkerOrigin(connection);
    return fetch(origin + "/manage/" + path, {headers: {Authorization: "Bearer " + connection.managementToken},
      redirect: "error", cache: "no-store", signal: AbortSignal.timeout(12_000)});
  };
  const alertResponse = await fetchWorker("alerts").catch(() => undefined);
  const availability = {kind: "worker-unavailable"};
  if (!alertResponse?.ok) {
    await report(connection, availability);
    return;
  }
  writeIncident(connection, "notification-" + digest([connection.alerts?.webhook, availability]), "clear");
  const {items} = await alertResponse.json();
  for (const item of items as Array<{id: string; kind: string; since: string}>) {
    await report(connection, {kind: item.kind, execution: item.id, since: item.since});
  }
  const age = connection.alerts?.maxAgeSeconds;
  if (!age || !connection.sendmqKey) return;
  const response = await fetchWorker("backup-freshness?maxAgeSeconds=" + age);
  const result = await response.json();
  if (result.status === "missing" || result.status === "stale") {
    await report(connection, {kind: result.status, execution: result.id});
  } else if (response.ok && result.status === "fresh") {
    writeIncident(connection, "notification-" + digest([connection.alerts?.webhook, {kind: "missing"}]), "clear");
  }
}

export function startManagedNotifications() {
  if (!managedEnabled() || !allowedHosts().size) return;
  const state = globalThis as typeof globalThis & {dbraftNotificationMonitor?: NodeJS.Timeout};
  if (state.dbraftNotificationMonitor) return;
  let running = false;
  async function poll() {
    if (running) return;
    running = true;
    try {
      for (const connection of managedConnections()) {
        if (connection.alerts && connection.storage) await monitor(connection).catch(() => {});
      }
    } catch {
      // The next polling interval rechecks the server's connection registry.
    } finally {
      running = false;
    }
  }
  state.dbraftNotificationMonitor = setInterval(poll, 60_000).unref();
}
