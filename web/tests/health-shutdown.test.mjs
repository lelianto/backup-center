import assert from "node:assert/strict";
import {spawn} from "node:child_process";
import {randomBytes} from "node:crypto";
import {mkdir, mkdtemp, rm, writeFile} from "node:fs/promises";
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
  await new Promise(resolve => listener.close(resolve));
  return port;
}

async function startServer(t, env) {
  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const child = spawn(process.execPath, ["node_modules/next/dist/bin/next", "start", "--hostname", "127.0.0.1", "--port", String(port)], {
    env: {...process.env, DBRAFT_DASHBOARD_ORIGIN: origin, ...env},
    stdio: "ignore",
  });
  const exited = once(child, "exit");
  t.after(async () => {
    if (child.exitCode === null) {
      child.kill("SIGKILL");
      await exited;
    }
  });
  for (let i = 0; i < 100; i++) {
    const reachable = await fetch(origin + "/api/health").then(() => true).catch(() => false);
    if (reachable) break;
    if (i === 99 || child.exitCode !== null) throw Error("Next server did not start for health test");
    await delay(100);
  }
  return {origin, child, exited};
}

test("/api/health reports ok without auth, rejects misconfiguration fail-closed, and handles SIGTERM gracefully", {timeout: 45_000}, async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-health-test-"));
  const state = join(dir, "state");
  const keyFile = join(dir, "managed.key");
  await mkdir(state, {mode: 0o700});
  await writeFile(keyFile, randomBytes(32), {mode: 0o600});
  t.after(() => rm(dir, {recursive: true, force: true}));

  const password = "health-test-password-at-least-32-characters!!";
  const healthy = await startServer(t, {
    DBRAFT_DASHBOARD_PASSWORD: password,
    DBRAFT_MANAGEMENT_STATE_DIR: state,
    DBRAFT_MANAGED_KEY_FILE: keyFile,
  });

  const res = await fetch(healthy.origin + "/api/health");
  assert.equal(res.status, 200);
  assert.match(res.headers.get("cache-control") ?? "", /no-store/);
  const body = await res.json();
  assert.deepEqual(body, {ok: true, status: "ok", mode: "self-hosted", managedEnabled: true});
  assert.equal(JSON.stringify(body).includes(password), false);
  assert.equal(JSON.stringify(body).includes(keyFile), false);

  const headRes = await fetch(healthy.origin + "/api/health", {method: "HEAD"});
  assert.equal(headRes.status, 200);

  // Graceful SIGTERM exit on POSIX systems (Windows kill() is forceful).
  if (process.platform !== "win32") {
    healthy.child.kill("SIGTERM");
    const [code] = await healthy.exited;
    assert.equal(code, 0, "expected graceful exit code 0 on SIGTERM");
  }

  // Invalid/short dashboard password must fail closed with 503.
  const badPassword = await startServer(t, {
    DBRAFT_DASHBOARD_PASSWORD: "too-short",
    DBRAFT_MANAGEMENT_STATE_DIR: state,
    DBRAFT_MANAGED_KEY_FILE: keyFile,
  });
  const badPwRes = await fetch(badPassword.origin + "/api/health");
  assert.equal(badPwRes.status, 503);
  const badPwJson = await badPwRes.json();
  assert.equal(badPwJson.ok, false);
  assert.equal(badPwJson.status, "misconfigured");

  // Missing managed key file must fail closed with 503.
  const missingKey = await startServer(t, {
    DBRAFT_DASHBOARD_PASSWORD: password,
    DBRAFT_MANAGEMENT_STATE_DIR: state,
    DBRAFT_MANAGED_KEY_FILE: join(dir, "does-not-exist.key"),
  });
  const missingKeyRes = await fetch(missingKey.origin + "/api/health");
  assert.equal(missingKeyRes.status, 503);
  const missingKeyJson = await missingKeyRes.json();
  assert.equal(missingKeyJson.ok, false);
  assert.equal(missingKeyJson.status, "misconfigured");

  // Google Workspaces mode resolves base state directory outside a workspace context.
  const googleWs = await startServer(t, {
    DBRAFT_GOOGLE_WORKSPACES: "1",
    DBRAFT_GOOGLE_LOGIN_CLIENT_ID: "synthetic-client.apps.googleusercontent.com",
    DBRAFT_MANAGEMENT_STATE_DIR: state,
    DBRAFT_MANAGED_KEY_FILE: keyFile,
  });
  const googleWsRes = await fetch(googleWs.origin + "/api/health");
  assert.equal(googleWsRes.status, 200);
  const googleWsBody = await googleWsRes.json();
  assert.deepEqual(googleWsBody, {ok: true, status: "ok", mode: "google-workspaces", managedEnabled: true});
});
