import assert from "node:assert/strict";
import {spawn} from "node:child_process";
import {randomBytes} from "node:crypto";
import {mkdir, mkdtemp, rm, writeFile} from "node:fs/promises";
import {createServer as createHttpServer} from "node:http";
import {createServer} from "node:net";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {once} from "node:events";
import {setTimeout as delay} from "node:timers/promises";
import test from "node:test";

async function freePort() {
  const listener = createServer();
  listener.listen(0, "127.0.0.1");
  await once(listener, "listening");
  const {port} = listener.address();
  await new Promise(r => listener.close(r));
  return port;
}

async function startWorker(t, mgmtToken, stateRef) {
  const server = createHttpServer((req, res) => {
    if (req.headers.authorization !== `Bearer ${mgmtToken}`) {
      res.writeHead(401).end();
      return;
    }
    const url = new URL(req.url ?? "/", "http://127.0.0.1");
    const state = stateRef.current;
    if (req.method === "GET" && url.pathname === "/manage/history") {
      if (state.historyStatus && state.historyStatus !== 200) {
        res.writeHead(state.historyStatus).end();
        return;
      }
      res.writeHead(200, {"content-type": "application/json"}).end(JSON.stringify(state.history));
      return;
    }
    if (req.method === "GET" && url.pathname === "/manage/alerts") {
      if (state.alertsStatus && state.alertsStatus !== 200) {
        res.writeHead(state.alertsStatus).end();
        return;
      }
      res.writeHead(200, {"content-type": "application/json"}).end(JSON.stringify({items: state.alerts}));
      return;
    }
    if (req.method === "GET" && url.pathname === "/manage/storage") {
      if (state.storageStatus && state.storageStatus !== 200) {
        res.writeHead(state.storageStatus).end();
        return;
      }
      res.writeHead(200, {"content-type": "application/json"}).end(JSON.stringify(state.storage));
      return;
    }
    if (req.method === "POST" && url.pathname === "/manage/recovery") {
      const id = url.searchParams.get("id");
      res.writeHead(200, {"content-type": "application/json"}).end(JSON.stringify({verified: true, manifest: {Version: 1, Path: `s3:${id}.age`}}));
      return;
    }
    res.writeHead(404).end();
  });
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  const {port} = server.address();
  t.after(() => new Promise(r => server.close(r)));
  return `http://127.0.0.1:${port}`;
}

async function startDashboard(t, env) {
  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const child = spawn(process.execPath, ["node_modules/next/dist/bin/next", "start", "-H", "127.0.0.1", "-p", String(port)], {
    cwd: process.cwd(),
    env: {...process.env, DBRAFT_DASHBOARD_ORIGIN: origin, ...env},
    stdio: ["ignore", "pipe", "pipe"],
  });
  let logs = "";
  child.stdout.on("data", chunk => { logs += chunk.toString(); });
  child.stderr.on("data", chunk => { logs += chunk.toString(); });
  t.after(async () => {
    child.kill("SIGTERM");
    await Promise.race([once(child, "exit"), delay(3000)]);
    if (child.exitCode === null) child.kill("SIGKILL");
  });

  for (let i = 0; i < 60; i++) {
    try {
      const res = await fetch(`${origin}/api/health`);
      if (res.status === 200 || res.status === 503) return {origin, getLogs: () => logs};
    } catch {
      // Starting up
    }
    await delay(250);
  }
  throw new Error(`Dashboard did not start on ${origin}:\n${logs}`);
}

test("GET /api/manage?view=health reports setup, healthy, degraded, failed, and unavailable states accurately", {timeout: 45_000}, async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-health-api-"));
  t.after(() => rm(dir, {recursive: true, force: true}));
  const stateDir = join(dir, "state");
  const keyFile = join(dir, "managed.key");
  await mkdir(stateDir, {mode: 0o700});
  await writeFile(keyFile, randomBytes(32), {mode: 0o600});

  const now = Date.now();
  const recentStart = new Date(now - 20 * 60 * 1000).toISOString();
  const recentFinish = new Date(now - 19 * 60 * 1000).toISOString();
  const staleStart = new Date(now - 72 * 3600 * 1000).toISOString();
  const staleFinish = new Date(now - 72 * 3600 * 1000 + 60_000).toISOString();

  const token = name => `${name}-secret-token-`.padEnd(36, "z");

  const primaryState = {
    current: {
      history: [{ID: "bk-fresh-1", Status: "succeeded", Started: recentStart, Finished: recentFinish}],
      alerts: [],
      storage: {destination: "s3:prod/primary", backend: "s3", backupBytes: 10_000_000, total: 100_000_000, used: 25_000_000, free: 75_000_000},
    },
  };
  const emptyState = {
    current: {
      history: [],
      alerts: [],
      storage: {destination: "s3:prod/empty", backend: "s3", backupBytes: 0, total: null, used: null, free: null},
    },
  };

  const primaryOrigin = await startWorker(t, token("mgmt-primary"), primaryState);
  const emptyOrigin = await startWorker(t, token("mgmt-empty"), emptyState);
  const closedPort = await freePort();

  const registryFile = join(dir, "databases.json");
  await writeFile(registryFile, JSON.stringify([
    {id: "primary", name: "Primary DB", type: "postgres", workerOrigin: primaryOrigin, workerTokenEnv: "W_PRIMARY", managementTokenEnv: "M_PRIMARY"},
    {id: "fresh-empty", name: "New DB", type: "postgres", workerOrigin: emptyOrigin, workerTokenEnv: "W_EMPTY", managementTokenEnv: "M_EMPTY"},
    {id: "offline", name: "Offline Worker", type: "postgres", workerOrigin: `http://127.0.0.1:${closedPort}`, workerTokenEnv: "W_OFFLINE", managementTokenEnv: "M_OFFLINE"},
  ]));

  const password = "health-test-password-synthetic-32chars!";
  const auth = "Basic " + Buffer.from(`admin:${password}`).toString("base64");
  const {origin} = await startDashboard(t, {
    DBRAFT_DASHBOARD_USER: "admin",
    DBRAFT_DASHBOARD_PASSWORD: password,
    DBRAFT_DATABASES_FILE: registryFile,
    DBRAFT_MANAGEMENT_STATE_DIR: stateDir,
    DBRAFT_MANAGED_KEY_FILE: keyFile,
    W_PRIMARY: token("work-primary"),
    M_PRIMARY: token("mgmt-primary"),
    W_EMPTY: token("work-empty"),
    M_EMPTY: token("mgmt-empty"),
    W_OFFLINE: token("work-offline"),
    M_OFFLINE: token("mgmt-offline"),
  });

  // 1. Unauthenticated must fail closed with 401
  const unauth = await fetch(`${origin}/api/manage?view=health`);
  assert.equal(unauth.status, 401);

  // 2. Unknown database returns 404
  const unknown = await fetch(`${origin}/api/manage?view=health&database=does-not-exist`, {headers: {Authorization: auth}});
  assert.equal(unknown.status, 404);

  // 3. Multi-connection workspace summary handles unreachable worker gracefully without blocking other connections
  const initialRes = await fetch(`${origin}/api/manage?view=health`, {headers: {Authorization: auth}});
  assert.equal(initialRes.status, 200);
  const initialText = await initialRes.text();
  assert.equal(initialText.includes(token("mgmt-primary")), false, "must never leak worker tokens");
  assert.equal(initialText.includes(password), false, "must never leak dashboard password");
  const initial = JSON.parse(initialText);

  assert.equal(initial.overallStatus, "failed");
  assert.equal(initial.connections.length, 3);

  const primary0 = initial.connections.find(c => c.id === "primary");
  assert.equal(primary0.status, "degraded", "unverified recovery should be degraded");
  assert.ok(primary0.reasons.some(r => r.code === "recovery-unverified" && r.remediationHref === "#recovery"));
  assert.equal(primary0.storage.status, "ok");
  assert.equal(primary0.storage.usedPercent, 25);

  const empty0 = initial.connections.find(c => c.id === "fresh-empty");
  assert.equal(empty0.status, "setup");
  assert.equal(empty0.storage.status, "unavailable", "null provider quota handled gracefully");
  assert.ok(empty0.reasons.some(r => r.code === "no-backups-yet"));

  const offline0 = initial.connections.find(c => c.id === "offline");
  assert.equal(offline0.status, "failed");
  assert.equal(offline0.workerAvailable, false);
  assert.ok(offline0.reasons.some(r => r.code === "worker-unavailable" && r.remediationHref === "#connections"));

  // 4. Verify a backup via POST /api/recovery -> primary transitions to healthy!
  const verifyRes = await fetch(`${origin}/api/recovery?database=primary`, {
    method: "POST",
    headers: {Authorization: auth, Origin: origin, "x-backup-action": "manage", "content-type": "application/json"},
    body: JSON.stringify({action: "verify", id: "bk-fresh-1"}),
  });
  assert.equal(verifyRes.status, 200);

  const healthyRes = await fetch(`${origin}/api/manage?view=health&database=primary`, {headers: {Authorization: auth}});
  assert.equal(healthyRes.status, 200);
  const healthyData = await healthyRes.json();
  assert.equal(healthyData.overallStatus, "healthy");
  assert.equal(healthyData.connection.status, "healthy");
  assert.equal(healthyData.connection.reasons.length, 0);
  assert.equal(healthyData.connection.lastVerifiedRecovery.action, "recovery.verify");
  assert.equal(healthyData.connection.lastVerifiedRecovery.id, "bk-fresh-1");

  // 5. Degraded: stale backup (>48h)
  primaryState.current = {
    history: [{ID: "bk-stale-1", Status: "succeeded", Started: staleStart, Finished: staleFinish}],
    alerts: [],
    storage: {destination: "s3:prod/primary", backend: "s3", backupBytes: 10_000_000, total: 100_000_000, used: 20_000_000, free: 80_000_000},
  };
  // Note: sqlite execution cache keeps bk-fresh-1; test stale on fresh-empty after verifying it!
  emptyState.current = {
    history: [{ID: "bk-stale-only", Status: "succeeded", Started: staleStart, Finished: staleFinish}],
    alerts: [{id: "bk-stalled-1", kind: "stalled", since: recentStart}],
    storage: {destination: "s3:prod/empty", backend: "s3", backupBytes: 85_000_000, total: 100_000_000, used: 85_000_000, free: 15_000_000},
  };
  const degradedRes = await fetch(`${origin}/api/manage?view=health&database=fresh-empty`, {headers: {Authorization: auth}});
  assert.equal(degradedRes.status, 200);
  const degraded = (await degradedRes.json()).connection;
  assert.equal(degraded.status, "degraded");
  assert.equal(degraded.storage.status, "warning");
  assert.equal(degraded.storage.usedPercent, 85);
  assert.equal(degraded.openAlerts, 1);
  const degradedCodes = degraded.reasons.map(r => r.code);
  assert.ok(degradedCodes.includes("backup-stale"));
  assert.ok(degradedCodes.includes("alerts-stalled"));
  assert.ok(degradedCodes.includes("storage-high"));
  assert.ok(degradedCodes.includes("recovery-unverified"));

  // 6. Failed: critical storage (>=95%), failed alert, and latest backup failed
  primaryState.current = {
    history: [
      {ID: "bk-fresh-1", Status: "succeeded", Started: recentStart, Finished: recentFinish},
      {ID: "bk-fail-2", Status: "failed", Started: new Date(now - 60_000).toISOString(), Finished: new Date(now - 30_000).toISOString()},
    ],
    alerts: [{id: "bk-fail-2", kind: "failed", since: new Date(now - 60_000).toISOString()}],
    storage: {destination: "s3:prod/primary", backend: "s3", backupBytes: 96_000_000, total: 100_000_000, used: 96_000_000, free: 4_000_000},
  };
  const failedRes = await fetch(`${origin}/api/manage?view=health&database=primary`, {headers: {Authorization: auth}});
  assert.equal(failedRes.status, 200);
  const failed = (await failedRes.json()).connection;
  assert.equal(failed.status, "failed");
  assert.equal(failed.storage.status, "critical");
  assert.equal(failed.storage.usedPercent, 96);
  const failedCodes = failed.reasons.map(r => r.code);
  assert.ok(failedCodes.includes("storage-critical"));
  assert.ok(failedCodes.includes("alerts-failed"));
  assert.ok(failedCodes.includes("latest-backup-failed"));
});

test("GET /api/manage?view=health handles empty initial setup and fails closed in Google Workspaces mode", {timeout: 45_000}, async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-health-iso-"));
  t.after(() => rm(dir, {recursive: true, force: true}));
  const stateDir = join(dir, "state");
  const keyFile = join(dir, "managed.key");
  await mkdir(stateDir, {mode: 0o700});
  await writeFile(keyFile, randomBytes(32), {mode: 0o600});

  const password = "empty-setup-password-synthetic-32c!";
  const auth = "Basic " + Buffer.from(`admin:${password}`).toString("base64");
  const emptyApp = await startDashboard(t, {
    DBRAFT_DASHBOARD_USER: "admin",
    DBRAFT_DASHBOARD_PASSWORD: password,
    DBRAFT_MANAGEMENT_STATE_DIR: stateDir,
    DBRAFT_MANAGED_KEY_FILE: keyFile,
  });

  // Empty workspace initial setup returns setup status cleanly
  const emptyRes = await fetch(`${emptyApp.origin}/api/manage?view=health`, {headers: {Authorization: auth}});
  assert.equal(emptyRes.status, 200);
  const emptyData = await emptyRes.json();
  assert.equal(emptyData.overallStatus, "setup");
  assert.deepEqual(emptyData.connections, []);
  assert.deepEqual(emptyData.counts, {healthy: 0, degraded: 0, failed: 0, setup: 0});

  // Google Workspaces mode fails closed with 401 without a verified Google JWT
  const wsDir = await mkdtemp(join(tmpdir(), "dbraft-health-ws-"));
  t.after(() => rm(wsDir, {recursive: true, force: true}));
  const wsApp = await startDashboard(t, {
    DBRAFT_GOOGLE_WORKSPACES: "1",
    DBRAFT_GOOGLE_LOGIN_CLIENT_ID: "synthetic-client.apps.googleusercontent.com",
    DBRAFT_WORKSPACES_DIR: wsDir,
  });

  const unauthWs = await fetch(`${wsApp.origin}/api/manage?view=health`);
  assert.equal(unauthWs.status, 401);
  const spoofedWs = await fetch(`${wsApp.origin}/api/manage?view=health`, {
    headers: {Authorization: "Bearer invalid.jwt.token"},
  });
  assert.equal(spoofedWs.status, 401);
});
