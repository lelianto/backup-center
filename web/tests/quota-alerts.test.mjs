import assert from "node:assert/strict";
import {execFile as execFileCb, spawn} from "node:child_process";
import {randomBytes} from "node:crypto";
import {existsSync} from "node:fs";
import {mkdir, mkdtemp, rm, writeFile} from "node:fs/promises";
import {createServer as createHttpServer} from "node:http";
import {createServer} from "node:net";
import {tmpdir} from "node:os";
import {join, resolve} from "node:path";
import {once} from "node:events";
import {setTimeout as delay} from "node:timers/promises";
import {pathToFileURL} from "node:url";
import {promisify} from "node:util";
import test from "node:test";

const execFile = promisify(execFileCb);

async function freePort() {
  const listener = createServer();
  listener.listen(0, "127.0.0.1");
  await once(listener, "listening");
  const {port} = listener.address();
  await new Promise(r => listener.close(r));
  return port;
}

async function resolveDbraftBinary(dir) {
  for (const candidate of [process.env.DBRAFT_LOCAL_BINARY, resolve(process.cwd(), "../dbraft")].filter(Boolean)) {
    if (existsSync(candidate)) return candidate;
  }
  const built = join(dir, "dbraft");
  await execFile("go", ["build", "-o", built, "./cmd/dbraft"], {cwd: resolve(process.cwd(), "..")});
  return built;
}

async function readJSON(req) {
  let body = "";
  for await (const chunk of req) body += chunk;
  return body ? JSON.parse(body) : null;
}

test("storage quota alerts: thresholds, warning/critical/recovery transitions, deduplication, unavailable about, and fail-closed upload", {timeout: 90_000}, async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-quota-alerts-"));
  t.after(() => rm(dir, {recursive: true, force: true}));

  const stateDir = join(dir, "state");
  const remoteDir = join(dir, "remote");
  const binDir = join(dir, "bin");
  const keyFile = join(dir, "managed.key");
  const rcloneConf = join(dir, "rclone.conf");
  const quotaStateFile = join(dir, "quota-state.json");
  const sqliteFile = join(dir, "sample.db");

  await mkdir(stateDir, {mode: 0o700});
  await mkdir(remoteDir, {mode: 0o700});
  await mkdir(binDir, {mode: 0o700});
  await writeFile(keyFile, randomBytes(32), {mode: 0o600});
  await writeFile(rcloneConf, "[localtest]\ntype = local\n", {mode: 0o600});
  await writeFile(quotaStateFile, JSON.stringify({mode: "unavailable"}));
  await execFile("sqlite3", [sqliteFile, "CREATE TABLE t (id INT PRIMARY KEY, v TEXT); INSERT INTO t VALUES (1, 'ok');"]);

  const dbraftBin = await resolveDbraftBinary(dir);
  const realRclone = (await execFile("which", ["rclone"])).stdout.trim();

  // Wrapper around real rclone: intercepts `about` (and optional `rcat` quota-exceeded fault) while executing real rclone for all backup/verify/size operations.
  await writeFile(join(binDir, "rclone"), `#!${process.execPath}
const fs = require("node:fs");
const {spawnSync} = require("node:child_process");
const args = process.argv.slice(2);
const state = JSON.parse(fs.readFileSync(${JSON.stringify(quotaStateFile)}, "utf8"));
if (args[0] === "about") {
  if (state.mode === "unavailable") process.exit(1);
  process.stdout.write(JSON.stringify({total: state.total, used: state.used, free: state.total - state.used}) + "\\n");
  process.exit(0);
}
if ((args[0] === "copyto" || args[0] === "rcat") && state.failUpload) {
  process.stderr.write("storage quota exceeded\\n");
  process.exit(1);
}
const res = spawnSync(${JSON.stringify(realRclone)}, args, {stdio: "inherit"});
process.exit(res.status ?? 1);
`, {mode: 0o700});

  const receivedWebhooks = [];
  const webhookServer = createHttpServer(async (req, res) => {
    const body = await readJSON(req);
    receivedWebhooks.push({
      path: req.url,
      auth: req.headers.authorization,
      idempotencyKey: req.headers["idempotency-key"],
      body,
    });
    res.writeHead(200, {"content-type": "application/json"}).end(JSON.stringify({ok: true}));
  });
  webhookServer.listen(0, "127.0.0.1");
  await once(webhookServer, "listening");
  const webhookOrigin = `http://127.0.0.1:${webhookServer.address().port}`;
  t.after(() => new Promise(r => webhookServer.close(r)));

  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const password = "quota-alerts-test-password-32chars!!";
  const auth = "Basic " + Buffer.from(`admin:${password}`).toString("base64");
  const preload = pathToFileURL(resolve("tests/mock-sendmq.mjs")).href;

  const child = spawn(process.execPath, ["node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", String(port)], {
    cwd: process.cwd(),
    env: {
      ...process.env,
      NODE_OPTIONS: [process.env.NODE_OPTIONS, "--import=" + preload].filter(Boolean).join(" "),
      PATH: `${binDir}:${process.env.PATH}`,
      RCLONE_CONFIG: rcloneConf,
      DBRAFT_RCLONE_CONFIG: rcloneConf,
      DBRAFT_LOCAL_BINARY: dbraftBin,
      DBRAFT_DASHBOARD_USER: "admin",
      DBRAFT_DASHBOARD_PASSWORD: password,
      DBRAFT_DASHBOARD_ORIGIN: origin,
      DBRAFT_MANAGEMENT_STATE_DIR: stateDir,
      DBRAFT_MANAGED_KEY_FILE: keyFile,
      DBRAFT_ALERT_HOSTS: "notify.invalid",
      TEST_SENDMQ_ORIGIN: webhookOrigin,
    },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let logs = "";
  child.stdout.on("data", c => { logs += c.toString(); });
  child.stderr.on("data", c => { logs += c.toString(); });
  t.after(async () => {
    child.kill("SIGTERM");
    await Promise.race([once(child, "exit"), delay(3000)]);
    if (child.exitCode === null) child.kill("SIGKILL");
  });

  let ready = false;
  for (let i = 0; i < 60; i++) {
    try {
      const r = await fetch(`${origin}/api/health`);
      if (r.status === 200) { ready = true; break; }
    } catch {}
    await delay(250);
  }
  assert.ok(ready, `Dashboard failed to start:\n${logs}`);

  const request = (path, body, actionHeader = "manage") => fetch(origin + path, {
    method: body ? "POST" : "GET",
    headers: {
      Authorization: auth,
      ...(body ? {"Content-Type": "application/json", Origin: origin, "x-backup-action": actionHeader} : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });

  // 1. Enroll real SQLite connection and configure real encrypted storage
  const createRes = await request("/api/connections", {
    action: "create",
    provider: "sqlite",
    name: "Quota SQLite",
    connectionURL: `sqlite://${sqliteFile}`,
  });
  assert.equal(createRes.status, 201, await createRes.clone().text());
  const conn = (await createRes.json()).connection;

  const ageGen = await (await request(`/api/connections/storage?database=${conn.id}`, {action: "generate-identity"})).json();
  const folder = remoteDir.replace(/^\//, "");
  const storageRes = await request(`/api/connections/storage?database=${conn.id}`, {
    remote: "localtest",
    folder,
    recipient: ageGen.recipient,
  });
  assert.equal(storageRes.status, 200, await storageRes.clone().text());

  // 2. Validate invalid quota thresholds are rejected fail-closed
  const alertsPath = `/api/connections/notifications?database=${conn.id}`;
  const badThresholds = await request(alertsPath, {
    action: "save",
    webhook: "https://notify.invalid/dbraft",
    bearer: "quota-webhook-secret",
    quotaWarningPercent: 90,
    quotaCriticalPercent: 85,
  });
  assert.equal(badThresholds.status, 400);

  // 3. Save valid custom thresholds (70% warning, 90% critical)
  const saveRes = await request(alertsPath, {
    action: "save",
    webhook: "https://notify.invalid/dbraft",
    bearer: "quota-webhook-secret",
    quotaWarningPercent: 70,
    quotaCriticalPercent: 90,
  });
  assert.equal(saveRes.status, 200, await saveRes.clone().text());
  const savedSummary = await saveRes.json();
  assert.equal(savedSummary.quotaWarningPercent, 70);
  assert.equal(savedSummary.quotaCriticalPercent, 90);
  assert.equal(JSON.stringify(savedSummary).includes("quota-webhook-secret"), false);

  // 4. Unavailable `about` data (e.g. S3/R2): no false alert, health reports unavailable gracefully
  const evalUnavailable = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalUnavailable.quota.status, "unavailable");
  assert.equal(evalUnavailable.quota.notified, null);
  assert.equal(receivedWebhooks.length, 0);

  // 5. Normal usage (50%): ok, no alert
  await writeFile(quotaStateFile, JSON.stringify({mode: "ok", total: 1000, used: 500}));
  const evalOk = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalOk.quota.status, "ok");
  assert.equal(evalOk.quota.usedPercent, 50);
  assert.equal(receivedWebhooks.length, 0);

  // 6. Warning transition (75% >= 70%): fires 1 quota-warning webhook, deduplicates on repeat
  await writeFile(quotaStateFile, JSON.stringify({mode: "ok", total: 1000, used: 750}));
  const evalWarn1 = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalWarn1.quota.status, "warning");
  assert.equal(evalWarn1.quota.notified, "quota-warning");
  assert.equal(receivedWebhooks.length, 1);
  assert.equal(receivedWebhooks[0].body.kind, "quota-warning");
  assert.equal(receivedWebhooks[0].body.usedPercent, 75);
  assert.equal(receivedWebhooks[0].body.thresholdPercent, 70);
  assert.equal(receivedWebhooks[0].auth, "Bearer quota-webhook-secret");

  // Repeat at 75% -> deduplicated (still 1 webhook)
  const evalWarn2 = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalWarn2.quota.notified, null);
  assert.equal(receivedWebhooks.length, 1);

  // Health summary reflects custom 70% threshold
  const healthWarn = await (await request(`/api/manage?view=health&database=${conn.id}`)).json();
  assert.equal(healthWarn.connection.storage.status, "warning");
  assert.equal(healthWarn.connection.storage.usedPercent, 75);

  // 7. Critical transition (92% >= 90%): fires 1 quota-critical webhook, deduplicates on repeat
  await writeFile(quotaStateFile, JSON.stringify({mode: "ok", total: 1000, used: 920}));
  const evalCrit1 = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalCrit1.quota.status, "critical");
  assert.equal(evalCrit1.quota.notified, "quota-critical");
  assert.equal(receivedWebhooks.length, 2);
  assert.equal(receivedWebhooks[1].body.kind, "quota-critical");
  assert.equal(receivedWebhooks[1].body.usedPercent, 92);
  assert.equal(receivedWebhooks[1].body.thresholdPercent, 90);

  const evalCrit2 = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalCrit2.quota.notified, null);
  assert.equal(receivedWebhooks.length, 2);

  // 8. Quota-exceeded upload failure fails closed and never marks backup succeeded
  await writeFile(quotaStateFile, JSON.stringify({mode: "ok", total: 1000, used: 990, failUpload: true}));
  const failedBackup = await request(`/api/backup?database=${conn.id}&id=quota-fail-1`, {}, "run");
  assert.notEqual(failedBackup.status, 200, "quota-exceeded upload must fail closed");
  const histAfterFail = await (await request(`/api/manage?view=history&database=${conn.id}`)).json();
  const failedRec = histAfterFail.items.find(item => item.ID === "quota-fail-1");
  assert.ok(!failedRec || failedRec.Status !== "succeeded", "quota failure must never be recorded as succeeded");

  // 9. Cleanup after space is freed (40% < 70%): fires 1 quota-recovered webhook, and future spike alerts again
  await writeFile(quotaStateFile, JSON.stringify({mode: "ok", total: 1000, used: 400}));
  const evalRec = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalRec.quota.status, "ok");
  assert.equal(evalRec.quota.notified, "quota-recovered");
  const recoveryEvents = receivedWebhooks.filter(w => w.body.kind === "quota-recovered");
  assert.equal(recoveryEvents.length, 1);
  assert.equal(recoveryEvents[0].body.usedPercent, 40);

  // Subsequent spike back to 75% alerts again cleanly!
  await writeFile(quotaStateFile, JSON.stringify({mode: "ok", total: 1000, used: 750}));
  const evalWarnAgain = await (await request(alertsPath, {action: "evaluate"})).json();
  assert.equal(evalWarnAgain.quota.notified, "quota-warning");
  const warnEvents = receivedWebhooks.filter(w => w.body.kind === "quota-warning");
  assert.equal(warnEvents.length, 2);
});
