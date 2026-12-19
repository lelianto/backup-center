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

test("real SQLite + real dbraft: key rotation, older-backup verification, blocked retirement, safe retirement, and redacted audit log", {timeout: 90_000}, async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-key-lifecycle-"));
  t.after(() => rm(dir, {recursive: true, force: true}));

  const stateDir = join(dir, "state");
  const remoteDir = join(dir, "remote");
  const keyFile = join(dir, "managed.key");
  const rcloneConf = join(dir, "rclone.conf");
  const sqliteFile = join(dir, "lifecycle.db");

  await mkdir(stateDir, {mode: 0o700});
  await mkdir(remoteDir, {mode: 0o700});
  await writeFile(keyFile, randomBytes(32), {mode: 0o600});
  await writeFile(rcloneConf, "[localtest]\ntype = local\n", {mode: 0o600});
  await execFile("sqlite3", [sqliteFile, "CREATE TABLE ledger (id INT PRIMARY KEY, note TEXT); INSERT INTO ledger VALUES (1, 'key-lifecycle');"]);

  const dbraftBin = await resolveDbraftBinary(dir);
  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const password = "key-lifecycle-test-password-32chars!";
  const auth = "Basic " + Buffer.from(`admin:${password}`).toString("base64");

  const child = spawn(process.execPath, ["node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", String(port)], {
    cwd: process.cwd(),
    env: {
      ...process.env,
      RCLONE_CONFIG: rcloneConf,
      DBRAFT_RCLONE_CONFIG: rcloneConf,
      DBRAFT_LOCAL_BINARY: dbraftBin,
      DBRAFT_DASHBOARD_USER: "admin",
      DBRAFT_DASHBOARD_PASSWORD: password,
      DBRAFT_DASHBOARD_ORIGIN: origin,
      DBRAFT_MANAGEMENT_STATE_DIR: stateDir,
      DBRAFT_MANAGED_KEY_FILE: keyFile,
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
      if ((await fetch(`${origin}/api/health`)).status === 200) { ready = true; break; }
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

  // 1. Enroll SQLite connection & configure encrypted storage
  const createRes = await request("/api/connections", {
    action: "create",
    provider: "sqlite",
    name: "Key Lifecycle DB",
    connectionURL: `sqlite://${sqliteFile}`,
  });
  assert.equal(createRes.status, 201, await createRes.clone().text());
  const conn = (await createRes.json()).connection;

  const storagePath = `/api/connections/storage?database=${conn.id}`;
  const ageRes = await request(storagePath, {action: "generate-identity"});
  assert.equal(ageRes.status, 200);
  const age = await ageRes.json();

  const folder = remoteDir.replace(/^\//, "");
  const cfgRes = await request(storagePath, {remote: "localtest", folder, recipient: age.recipient});
  assert.equal(cfgRes.status, 200, await cfgRes.clone().text());
  const configuredDest = (await cfgRes.json()).connection.storage.destination;

  // 2. Backup #1 signed with k1
  const bk1 = await request(`/api/backup?database=${conn.id}&id=bk-with-k1`, {}, "run");
  assert.equal(bk1.status, 200, await bk1.clone().text());

  // 3. Rotate manifest signing key to k2, then run Backup #2 signed with k2
  const rotRes = await request(storagePath, {action: "rotate-manifest-key"});
  assert.equal(rotRes.status, 200, await rotRes.clone().text());
  const rotData = await rotRes.json();
  assert.equal(rotData.connection.manifestKey.active, "k2");
  assert.equal(rotData.connection.manifestKey.keyCount, 2);

  const bk2 = await request(`/api/backup?database=${conn.id}&id=bk-with-k2`, {}, "run");
  assert.equal(bk2.status, 200, await bk2.clone().text());

  // 4. Inspect key lifecycle: k1 is retained & referenced by bk-with-k1 (canRetire=false); k2 is active (canRetire=false)
  const keysRes = await request(`${storagePath}&view=keys`);
  assert.equal(keysRes.status, 200, await keysRes.clone().text());
  const keysText = await keysRes.text();
  assert.equal(keysText.includes("AGE-SECRET-KEY-"), false, "must never expose age private key");
  const keysReport = JSON.parse(keysText);
  assert.equal(keysReport.active, "k2");

  const k1Entry = keysReport.keys.find(k => k.id === "k1");
  const k2Entry = keysReport.keys.find(k => k.id === "k2");
  assert.ok(k1Entry && k2Entry);
  assert.equal(k1Entry.state, "retained");
  assert.deepEqual(k1Entry.backups, ["bk-with-k1"]);
  assert.equal(k1Entry.canRetire, false);
  assert.equal(k2Entry.state, "active");
  assert.deepEqual(k2Entry.backups, ["bk-with-k2"]);
  assert.equal(k2Entry.canRetire, false);

  // 5. Explicit verification of older backup bk-with-k1 against retained key k1
  const verifyOld = await request(storagePath, {action: "verify-backup-key", backupId: "bk-with-k1"});
  assert.equal(verifyOld.status, 200, await verifyOld.clone().text());
  const verifiedOldData = await verifyOld.json();
  assert.equal(verifiedOldData.verified, true);
  assert.equal(verifiedOldData.keyId, "k1");

  // 6. Attempt to retire k1 while bk-with-k1 still exists -> BLOCKED (409)
  const blockedK1 = await request(storagePath, {action: "retire-manifest-key", keyId: "k1"});
  assert.equal(blockedK1.status, 409);

  // 7. Attempt to retire active key k2 -> BLOCKED (409)
  const blockedK2 = await request(storagePath, {action: "retire-manifest-key", keyId: "k2"});
  assert.equal(blockedK2.status, 409);

  // 8. Remove bk-with-k1 from remote storage via rclone so no retained backup needs k1 anymore
  await execFile("rclone", ["--config", rcloneConf, "deletefile", `${configuredDest}/bk-with-k1.age`]);
  await execFile("rclone", ["--config", rcloneConf, "deletefile", `${configuredDest}/bk-with-k1.age.json`]);

  const keysAfterRm = await (await request(`${storagePath}&view=keys`)).json();
  const k1After = keysAfterRm.keys.find(k => k.id === "k1");
  assert.deepEqual(k1After.backups, []);
  assert.equal(k1After.canRetire, true);

  // 9. Retire unused key k1 -> SUCCEEDS (200), keyring now contains only k2
  const retireRes = await request(storagePath, {action: "retire-manifest-key", keyId: "k1"});
  assert.equal(retireRes.status, 200, await retireRes.clone().text());
  const retiredData = await retireRes.json();
  assert.equal(retiredData.retired, "k1");
  assert.equal(retiredData.connection.manifestKey.active, "k2");
  assert.equal(retiredData.connection.manifestKey.keyCount, 1);

  // Backup #2 signed with k2 still verifies cleanly after retiring k1
  const verifyK2 = await request(storagePath, {action: "verify-backup-key", backupId: "bk-with-k2"});
  assert.equal(verifyK2.status, 200);
  assert.equal((await verifyK2.json()).keyId, "k2");

  // 10. Audit log contains all lifecycle events and zero secrets
  const auditRes = await request("/api/manage?view=audit&limit=50");
  assert.equal(auditRes.status, 200);
  const auditText = await auditRes.text();
  assert.equal(auditText.includes(age.identity), false, "audit must never contain age private key");
  const auditItems = JSON.parse(auditText).items;
  const actions = auditItems.map(item => item.action);
  assert.ok(actions.includes("storage.generate_identity"));
  assert.ok(actions.includes("storage.rotate_manifest_key"));
  assert.ok(actions.includes("storage.verify_backup_key"));
  assert.ok(actions.includes("storage.retire_manifest_key_blocked"));
  assert.ok(actions.includes("storage.retire_manifest_key"));
});
