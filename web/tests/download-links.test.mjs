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

test("direct backup download links: encrypted manifest & .age archive, expiry, single-use limit, cross-DB IDOR, and redacted audit", {timeout: 90_000}, async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-dl-links-"));
  t.after(() => rm(dir, {recursive: true, force: true}));

  const stateDir = join(dir, "state");
  const remoteDir = join(dir, "remote");
  const keyFile = join(dir, "managed.key");
  const rcloneConf = join(dir, "rclone.conf");
  const dbAFile = join(dir, "db-a.db");
  const dbBFile = join(dir, "db-b.db");

  await mkdir(stateDir, {mode: 0o700});
  await mkdir(remoteDir, {mode: 0o700});
  await writeFile(keyFile, randomBytes(32), {mode: 0o600});
  await writeFile(rcloneConf, "[localtest]\ntype = local\n", {mode: 0o600});
  await execFile("sqlite3", [dbAFile, "CREATE TABLE notes (id INT PRIMARY KEY, body TEXT); INSERT INTO notes VALUES (1, 'secret-sqlite-row');"]);
  await execFile("sqlite3", [dbBFile, "CREATE TABLE other (id INT PRIMARY KEY); INSERT INTO other VALUES (1);"]);

  const dbraftBin = await resolveDbraftBinary(dir);
  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const password = "download-links-test-password-32chars";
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

  // 1. Create two SQLite connections (A and B) and back up A with real encryption
  const connA = (await (await request("/api/connections", {action: "create", provider: "sqlite", name: "Link DB A", connectionURL: `sqlite://${dbAFile}`})).json()).connection;
  const connB = (await (await request("/api/connections", {action: "create", provider: "sqlite", name: "Link DB B", connectionURL: `sqlite://${dbBFile}`})).json()).connection;

  const age = await (await request(`/api/connections/storage?database=${connA.id}`, {action: "generate-identity"})).json();
  const folder = remoteDir.replace(/^\//, "");
  assert.equal((await request(`/api/connections/storage?database=${connA.id}`, {remote: "localtest", folder, recipient: age.recipient})).status, 200);
  assert.equal((await request(`/api/backup?database=${connA.id}&id=dl-bk-01`, {}, "run")).status, 200);

  // 2. Reject plaintext / invalid artifact and path traversal backup IDs
  const badArtifact = await request(`/api/recovery/links?database=${connA.id}`, {id: "dl-bk-01", artifact: "plaintext"});
  assert.equal(badArtifact.status, 400);
  const badId = await request(`/api/recovery/links?database=${connA.id}`, {id: "../etc/passwd", artifact: "manifest"});
  assert.equal(badId.status, 400);
  const missingBk = await request(`/api/recovery/links?database=${connA.id}`, {id: "does-not-exist", artifact: "manifest"});
  assert.equal(missingBk.status, 422);

  // 3. Issue and download encrypted manifest link (single use)
  const manifestLinkRes = await request(`/api/recovery/links?database=${connA.id}`, {id: "dl-bk-01", artifact: "manifest", ttlSeconds: 300, maxDownloads: 1});
  assert.equal(manifestLinkRes.status, 200, await manifestLinkRes.clone().text());
  const manifestLink = await manifestLinkRes.json();
  assert.equal(manifestLink.encrypted, true);
  const manifestToken = new URL(manifestLink.url, origin).searchParams.get("token");

  // Unauthenticated download must fail closed with 401
  const unauthDl = await fetch(origin + manifestLink.url);
  assert.equal(unauthDl.status, 401);

  // Cross-database IDOR using A's token against B must fail closed with 404
  const crossDb = await request(`/api/recovery/download?database=${connB.id}&token=${encodeURIComponent(manifestToken)}`);
  assert.equal(crossDb.status, 404);

  // Valid first download succeeds
  const dl1 = await request(manifestLink.url);
  assert.equal(dl1.status, 200);
  assert.equal(dl1.headers.get("x-dbraft-artifact"), "encrypted-manifest");
  const manifestJson = await dl1.json();
  assert.match(manifestJson.Path, /dl-bk-01\.age$/);

  // Repeated download beyond maxDownloads=1 is rejected with 410 Gone
  const dl2 = await request(manifestLink.url);
  assert.equal(dl2.status, 410);

  // 4. Issue and download encrypted .age archive link -> verify ciphertext (NOT plaintext SQLite!)
  const archiveLinkRes = await request(`/api/recovery/links?database=${connA.id}`, {id: "dl-bk-01", artifact: "encrypted-archive", ttlSeconds: 300, maxDownloads: 1});
  assert.equal(archiveLinkRes.status, 200, await archiveLinkRes.clone().text());
  const archiveLink = await archiveLinkRes.json();
  const archiveDl = await request(archiveLink.url);
  assert.equal(archiveDl.status, 200);
  assert.equal(archiveDl.headers.get("x-dbraft-artifact"), "encrypted-archive");
  const archiveBytes = Buffer.from(await archiveDl.arrayBuffer());
  assert.ok(archiveBytes.subarray(0, 21).toString("utf8").startsWith("age-encryption.org/v1"), "direct archive link must return encrypted age ciphertext");
  assert.equal(archiveBytes.includes(Buffer.from("secret-sqlite-row")), false, "direct archive link must never contain plaintext data");

  // 5. Expired link (ttlSeconds=1) fails closed with 410 Gone
  const shortLink = await (await request(`/api/recovery/links?database=${connA.id}`, {id: "dl-bk-01", artifact: "manifest", ttlSeconds: 1, maxDownloads: 1})).json();
  await delay(1200);
  const expiredDl = await request(shortLink.url);
  assert.equal(expiredDl.status, 410);

  // 6. Audit log records link creation, downloads, and denials without leaking raw tokens
  const auditText = await (await request("/api/manage?view=audit&limit=50")).text();
  assert.equal(auditText.includes(manifestToken), false, "audit log must never leak raw download tokens");
  const actions = JSON.parse(auditText).items.map(item => item.action);
  assert.ok(actions.includes("recovery.link.create"));
  assert.ok(actions.includes("recovery.link.download"));
  assert.ok(actions.includes("recovery.link.denied"));
});
