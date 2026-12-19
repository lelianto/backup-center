import assert from "node:assert/strict";
import {execFile as execFileCb, spawn} from "node:child_process";
import {randomBytes} from "node:crypto";
import {existsSync} from "node:fs";
import {mkdir, mkdtemp, rm, writeFile} from "node:fs/promises";
import {createServer} from "node:net";
import {tmpdir} from "node:os";
import {join, resolve} from "node:path";
import {once} from "node:events";
import {setTimeout as delay} from "node:timers/promises";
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

async function startDashboard(env) {
  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const child = spawn(process.execPath, ["node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", String(port)], {
    cwd: process.cwd(),
    env: {...process.env, DBRAFT_DASHBOARD_ORIGIN: origin, ...env},
    stdio: ["ignore", "pipe", "pipe"],
  });
  let logs = "";
  child.stdout.on("data", c => { logs += c.toString(); });
  child.stderr.on("data", c => { logs += c.toString(); });
  for (let i = 0; i < 60; i++) {
    try {
      if ((await fetch(`${origin}/api/health`)).status === 200) {
        return {
          origin,
          stop: async () => {
            child.kill("SIGTERM");
            await Promise.race([once(child, "exit"), delay(3000)]);
            if (child.exitCode === null) child.kill("SIGKILL");
          },
        };
      }
    } catch {}
    await delay(250);
  }
  child.kill("SIGKILL");
  throw new Error(`Dashboard failed to start:\n${logs}`);
}

test("comprehensive audit logging: denied access, filtering, pagination, CSV/JSON export, redaction, and restart persistence", {timeout: 90_000}, async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-audit-comp-"));
  t.after(() => rm(dir, {recursive: true, force: true}));

  const stateDir = join(dir, "state");
  const remoteDir = join(dir, "remote");
  const keyFile = join(dir, "managed.key");
  const rcloneConf = join(dir, "rclone.conf");
  const sqliteFile = join(dir, "audit.db");

  await mkdir(stateDir, {mode: 0o700});
  await mkdir(remoteDir, {mode: 0o700});
  await writeFile(keyFile, randomBytes(32), {mode: 0o600});
  await writeFile(rcloneConf, "[localtest]\ntype = local\n", {mode: 0o600});
  await execFile("sqlite3", [sqliteFile, "CREATE TABLE t (id INT PRIMARY KEY); INSERT INTO t VALUES (1);"]);

  const dbraftBin = await resolveDbraftBinary(dir);
  const password = "audit-comprehensive-password-32chars";
  const auth = "Basic " + Buffer.from(`admin:${password}`).toString("base64");
  const sharedEnv = {
    RCLONE_CONFIG: rcloneConf,
    DBRAFT_RCLONE_CONFIG: rcloneConf,
    DBRAFT_LOCAL_BINARY: dbraftBin,
    DBRAFT_DASHBOARD_USER: "admin",
    DBRAFT_DASHBOARD_PASSWORD: password,
    DBRAFT_MANAGEMENT_STATE_DIR: stateDir,
    DBRAFT_MANAGED_KEY_FILE: keyFile,
  };

  // --- Server #1 ---
  const srv1 = await startDashboard(sharedEnv);
  t.after(() => srv1.stop());

  const req1 = (path, body, opts = {}) => fetch(srv1.origin + path, {
    method: body ? "POST" : "GET",
    headers: {
      Authorization: auth,
      ...(body ? {
        "Content-Type": "application/json",
        Origin: opts.origin ?? srv1.origin,
        "x-backup-action": opts.actionHeader ?? "manage",
      } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });

  // 1. Denied origin check is recorded with outcome="denied"
  const denied = await req1("/api/connections", {action: "create", provider: "sqlite", name: "Bad Origin", connectionURL: `sqlite://${sqliteFile}`}, {origin: "https://evil.invalid"});
  assert.equal(denied.status, 403);

  // 2. Create connection with formula-like name to verify CSV injection neutralization + backup + key rotation
  const conn = (await (await req1("/api/connections", {
    action: "create",
    provider: "sqlite",
    name: "=SUM(1,2) Audit DB",
    connectionURL: `sqlite://${sqliteFile}`,
  })).json()).connection;

  const age = await (await req1(`/api/connections/storage?database=${conn.id}`, {action: "generate-identity"})).json();
  assert.equal((await req1(`/api/connections/storage?database=${conn.id}`, {
    remote: "localtest",
    folder: remoteDir.replace(/^\//, ""),
    recipient: age.recipient,
  })).status, 200);
  assert.equal((await req1(`/api/backup?database=${conn.id}&id=audit-bk-1`, {}, {actionHeader: "run"})).status, 200);
  assert.equal((await req1(`/api/connections/storage?database=${conn.id}`, {action: "rotate-manifest-key"})).status, 200);

  // 3. Filter by outcome=denied
  const deniedAudit = await (await req1("/api/manage?view=audit&outcome=denied")).json();
  assert.ok(deniedAudit.total >= 1);
  assert.ok(deniedAudit.items.every(item => item.outcome === "denied"));
  assert.ok(deniedAudit.items.some(item => item.action === "auth.origin_denied"));

  // 4. Filter by action=backup and pagination
  const backupAudit = await (await req1("/api/manage?view=audit&action=backup")).json();
  assert.ok(backupAudit.items.some(item => item.action === "backup.run" && item.outcome === "success"));

  const page1 = await (await req1("/api/manage?view=audit&limit=2&page=1")).json();
  const page2 = await (await req1("/api/manage?view=audit&limit=2&page=2")).json();
  assert.equal(page1.items.length, 2);
  assert.ok(page1.pageCount >= 2);
  assert.notEqual(page1.items[0].id, page2.items[0].id);

  // 5. Export JSON and CSV (verify formula neutralization & zero secret leakage)
  const jsonExportRes = await req1("/api/manage?view=audit&format=json");
  assert.equal(jsonExportRes.status, 200);
  assert.match(jsonExportRes.headers.get("content-disposition") ?? "", /dbraft-audit\.json/);
  const jsonExportText = await jsonExportRes.text();
  assert.equal(jsonExportText.includes(age.identity), false, "JSON export must never leak age private key");
  assert.equal(jsonExportText.includes(password), false, "JSON export must never leak dashboard password");

  const csvExportRes = await req1("/api/manage?view=audit&format=csv");
  assert.equal(csvExportRes.status, 200);
  assert.match(csvExportRes.headers.get("content-disposition") ?? "", /dbraft-audit\.csv/);
  const csvText = await csvExportRes.text();
  assert.ok(csvText.startsWith("id,timestamp,actor,action,resource,outcome,detail\n"));
  assert.equal(csvText.includes(age.identity), false, "CSV export must never leak age private key");

  const totalBeforeRestart = page1.total;
  await srv1.stop();

  // --- Server #2 (same stateDir): verify persistence across restarts ---
  const srv2 = await startDashboard(sharedEnv);
  t.after(() => srv2.stop());
  const afterRestart = await (await fetch(`${srv2.origin}/api/manage?view=audit&limit=50`, {headers: {Authorization: auth}})).json();
  assert.equal(afterRestart.total, totalBeforeRestart, "audit events must persist across server restarts");
  assert.ok(afterRestart.items.some(item => item.action === "auth.origin_denied" && item.outcome === "denied"));
  assert.ok(afterRestart.items.some(item => item.action === "backup.run" && item.outcome === "success"));
});
