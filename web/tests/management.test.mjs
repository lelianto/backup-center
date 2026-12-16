import assert from "node:assert/strict";
import {test} from "node:test";
import {createHash} from "node:crypto";
import {spawn} from "node:child_process";
import {once} from "node:events";
import {createServer} from "node:http";
import {mkdtemp, rm, writeFile} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join, resolve} from "node:path";
import {setTimeout as delay} from "node:timers/promises";
import {pathToFileURL} from "node:url";

const password = "dashboard-synthetic-fixture".padEnd(32, "d");
const databaseNames = ["alpha", "beta"];
const token = (kind, database) => `${kind}-${database}`.padEnd(32, "x");
const target = database => `https://${database}.invalid/backup`;

async function listen(handler) {
  const server = createServer(handler);
  server.listen(0, "127.0.0.1");
  await once(server, "listening");
  return {server, origin: "http://127.0.0.1:" + server.address().port};
}

async function readJSON(req) {
  let body = "";
  for await (const chunk of req) body += chunk;
  return body ? JSON.parse(body) : null;
}

function send(res, status, value) {
  res.writeHead(status, {"Content-Type": "application/json"});
  res.end(JSON.stringify(value));
}

test("authenticated management API scopes policies, histories, recovery and schedules", async t => {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-api-"));
  t.after(() => rm(dir, {recursive: true, force: true}));
  const mockErrors = [];
  const workers = [];
  const mutations = [];
  const trialExecution = "smq-" + createHash("sha256").update("delivery-trial-alpha").digest("hex");
  let trialBackupStatus = "running";
  for (const db of databaseNames) {
    const worker = await listen((req, res) => {
      const {pathname, searchParams} = new URL(req.url, "http://test");
      const kind = pathname === "/backup" ? "delivery" : "management";
      if (req.headers.authorization !== "Bearer " + token(kind, db)) return send(res, 401, {});
      switch (pathname) {
        case "/backup": {
          const ID = req.headers["idempotency-key"];
          if (ID === trialExecution && db === "alpha") return send(res, 200, {ID, Status: trialBackupStatus});
          return send(res, 200, {ID, database: db});
        }
        case "/manage/history":
          return send(res, 200, [{ID: db, Status: "succeeded", Started: "2026-01-01T01:00:00Z", Finished: "2026-01-01T01:01:00Z"}]);
        case "/manage/alerts":
          return send(res, 200, {items: db === "alpha" ? [{id: "alpha-failure", kind: "failed"}] : []});
        case "/manage/storage":
          return send(res, 200, {total: db === "alpha" ? 100 : 200, used: 10, free: 90});
        case "/manage/retention":
          if (req.method !== "POST") return send(res, 405, {});
          return send(res, 200, {dryRun: true, candidates: [db], days: +searchParams.get("days"), minKeep: +searchParams.get("minKeep")});
        case "/manage/recovery":
          if (req.method === "GET") return send(res, 200, {items: [db]});
          if (req.method === "POST" && searchParams.get("id") === db) return send(res, 200, {verified: true, manifest: {Path: db}});
          return send(res, 422, {error: "invalid"});
        default:
          return send(res, 404, {});
      }
    });
    t.after(() => worker.server.close());
    workers.push(worker);
  }

  const schedules = databaseNames.map(id => ({
    id, target_url: target(id), expression: "cron(0 9 * * ? *)", timezone: "Asia/Jakarta",
    status: id === "alpha" ? "paused" : "active", sync_status: "synced",
  }));
  const sendmq = await listen(async (req, res) => {
    try {
      const {pathname} = new URL(req.url, "http://test");
      assert.match(req.headers.authorization, /^Bearer (key-alpha|key-beta)$/);
      if (req.method === "GET" && pathname === "/v1/schedules") {
        return send(res, 200, {schedules: schedules.map(schedule => ({...schedule, headers: {Authorization: "private"}}))});
      }
      if (pathname === "/v1/schedules/alpha/runs") {
        return send(res, 200, {runs: [
          {id: "trial-alpha", status: "succeeded", manual: true, delivery_id: "delivery-trial-alpha"},
          {id: "other-target", status: "succeeded", manual: true, test_target: true, delivery_id: "delivery-other"},
        ]});
      }
      const payload = await readJSON(req);
      mutations.push({method: req.method, pathname, payload, key: req.headers["idempotency-key"]});
      assert.equal(req.headers.authorization, "Bearer key-alpha");
      if (pathname === "/v1/schedules/alpha/run-once") {
        assert.equal(req.headers["idempotency-key"], "trial-request");
        assert.deepEqual(payload, {});
        return send(res, 202, {id: "trial-alpha", status: "pending", delivery_id: "delivery-trial-alpha"});
      }
      if (req.method === "POST") {
        assert.equal(pathname, "/v1/schedules");
        assert.equal(payload.status, "paused");
        assert.equal(payload.url, target("alpha"));
        assert.equal(payload.headers.Authorization, "Bearer " + token("delivery", "alpha"));
        return send(res, 201, {});
      }
      assert.equal(pathname, "/v1/schedules/alpha");
      if (payload?.status === "active") {
        if (payload.successful_run_id !== "trial-alpha") return send(res, 409, {});
        schedules[0].status = "active";
      }
      if (payload?.status === "paused") schedules[0].status = "paused";
      if (payload?.expression) schedules[0].expression = payload.expression;
      if (req.method === "DELETE") schedules[0].status = "canceled";
      return send(res, 200, {});
    } catch (error) {
      mockErrors.push(error);
      return send(res, 500, {});
    }
  });
  t.after(() => sendmq.server.close());

  const registry = join(dir, "databases.json");
  await writeFile(registry, JSON.stringify(databaseNames.map((id, index) => ({
    id, name: id, type: "postgres", workerOrigin: workers[index].origin, publicTarget: target(id),
    workerTokenEnv: "DELIVERY_" + id.toUpperCase(), managementTokenEnv: "MANAGEMENT_" + id.toUpperCase(),
    sendmqKeyEnv: "SENDMQ_" + id.toUpperCase(),
  }))));
  const socket = await listen();
  const port = new URL(socket.origin).port;
  await new Promise(done => socket.server.close(done));
  const origin = socket.origin;
  const env = {
    ...process.env, NEXT_TELEMETRY_DISABLED: "1", DBRAFT_DATABASES_FILE: registry,
    BACKUP_DATABASES_FILE: join(dir, "unused-legacy-registry.json"),
    DBRAFT_MANAGEMENT_STATE_DIR: join(dir, "state"), DASHBOARD_PASSWORD: password, DASHBOARD_ORIGIN: origin,
    TEST_SENDMQ_ORIGIN: sendmq.origin, SENDMQ_ALPHA: "key-alpha", SENDMQ_BETA: "key-beta",
  };
  delete env.DBRAFT_DASHBOARD_PASSWORD;
  delete env.DBRAFT_DASHBOARD_ORIGIN;
  for (const id of databaseNames) {
    env["DELIVERY_" + id.toUpperCase()] = token("delivery", id);
    env["MANAGEMENT_" + id.toUpperCase()] = token("management", id);
  }
  const preload = pathToFileURL(resolve("tests/mock-sendmq.mjs")).href;
  env.NODE_OPTIONS = [env.NODE_OPTIONS, "--import=" + preload].filter(Boolean).join(" ");
  const child = spawn(process.execPath, [resolve("node_modules/next/dist/bin/next"), "start", "--hostname", "127.0.0.1", "--port", port], {
    env, stdio: ["ignore", "pipe", "pipe"],
  });
  let output = "";
  for (const stream of [child.stdout, child.stderr]) stream.on("data", chunk => {output += chunk;});
  const childClosed = once(child, "close");
  t.after(async () => {child.kill(); await childClosed;});
  const auth = "Basic " + Buffer.from("admin:" + password).toString("base64");
  const call = (path, body, opts = {}) => {
    const headers = opts.noAuth ? {} : {Authorization: auth};
    if (body) Object.assign(headers, {
      "Content-Type": "application/json", Origin: opts.origin ?? origin, "x-backup-action": "manage",
    });
    return fetch(origin + path, {headers, ...(body && {method: "POST", body: JSON.stringify(body)})});
  };
  for (let i = 0; i < 80; i++) {
    try {
      if ((await call("/api/manage?view=inventory")).ok) break;
    } catch {}
    if (child.exitCode !== null || i === 79) assert.fail("Next server unavailable\n" + output);
    await delay(100);
  }

  async function expect(path, status, body, opts) {
    const response = await call(path, body, opts);
    const raw = await response.text();
    assert.equal(response.status, status, `${path}: ${raw}\n${output}`);
    return JSON.parse(raw);
  }

  const inventory = "/api/manage?view=inventory";
  for (const path of ["/", inventory, "/api/schedules", "/api/recovery", "/api/backup?id=trial"]) {
    const response = await call(path, undefined, {noAuth: true});
    assert.equal(response.status, 401);
    await response.arrayBuffer();
  }
  const dashboard = await call("/");
  assert.equal(dashboard.status, 200);
  assert.match(await dashboard.text(), /DBRaft Dashboard/);
  const icon = await call("/favicon.ico", undefined, {noAuth: true});
  assert.equal(icon.status, 200);
  assert.deepEqual(Buffer.from(await icon.arrayBuffer()).subarray(0, 4), Buffer.from([0, 0, 1, 0]));
  const listed = await expect(inventory, 200);
  assert.deepEqual(listed.connections.map(item => item.id), databaseNames);
  assert.deepEqual(Object.keys(listed.connections[0]).sort(), ["configuration", "id", "name", "type"]);
  await expect("/api/manage?view=history", 400);
  await expect("/api/manage?view=history&database=..%2Fbeta", 404);
  await expect("/api/manage?view=history&database=alpha&page=0", 400);
  for (const db of databaseNames) {
    const history = await expect("/api/manage?view=history&database=" + db, 200);
    assert.equal(history.items[0].ID, db);
    assert.equal(history.total, 1);
  }

  assert.deepEqual((await expect("/api/manage?view=alerts&database=alpha", 200)).items,
    [{id: "alpha-failure", kind: "failed"}]);
  assert.deepEqual((await expect("/api/manage?view=alerts&database=beta", 200)).items, []);
  assert.equal((await call("/api/manage?view=alerts&database=alpha", undefined, {noAuth: true})).status, 401);

  const alpha = "/api/manage?database=alpha";
  const policy = {action: "retention-policy", days: 90, minKeep: 3};
  await expect(alpha, 403, policy, {origin: "https://foreign.invalid"});
  await expect(alpha, 400, {...policy, minKeep: 1});
  await expect(alpha, 200, policy);
  assert.equal((await expect(alpha + "&view=policy", 200)).days, 90);
  assert.equal((await expect("/api/manage?database=beta&view=policy", 200)).days, 30);
  const dryRun = await expect(alpha, 200, {action: "retention-dry-run", days: 1});
  assert.deepEqual(dryRun, {dryRun: true, candidates: ["alpha"], days: 90, minKeep: 3});
  await expect(alpha, 400, {action: "retention-delete"});

  const recovery = "/api/recovery?database=alpha";
  assert.deepEqual((await expect(recovery, 200)).items, ["alpha"]);
  await expect(recovery, 403, {action: "verify", id: "alpha"}, {origin: "https://foreign.invalid"});
  await expect(recovery, 400, {action: "verify", id: "../beta"});
  await expect(recovery, 422, {action: "verify", id: "beta"});
  assert.equal((await expect(recovery, 200, {action: "verify", id: "alpha"})).manifest.Path, "alpha");

  const backup = "/api/backup?id=demo&database=beta";
  assert.equal((await expect(backup, 200)).database, "beta");
  const backupResponse = await fetch(origin + backup, {
    method: "POST", headers: {Authorization: auth, Origin: origin, "x-backup-action": "run"},
  });
  assert.equal(backupResponse.status, 200);
  assert.equal((await backupResponse.json()).database, "beta");

  const api = "/api/schedules?database=alpha";
  const publicSchedules = await expect(api, 200);
  assert.deepEqual(publicSchedules.items.map(item => item.id), ["alpha"]);
  assert.equal("headers" in publicSchedules.items[0], false);
  await expect(api, 403, {action: "delete", id: "alpha"}, {origin: "https://foreign.invalid"});
  await expect(api, 404, {action: "delete", id: "beta"});
  await expect(api, 400, {action: "resume", id: "alpha"});
  assert.equal(mutations.length, 0);
  await expect(api, 200, {action: "create", expression: "cron(0 9 * * ? *)", timezone: "Asia/Jakarta", url: target("beta")});
  await expect(api, 200, {action: "update", id: "alpha", expression: "rate(1 hour)", timezone: "UTC"});
  const run = (await expect(api, 200, {action: "run-once", id: "alpha", idempotencyKey: "trial-request"})).run;
  assert.equal(run.id, "trial-alpha");
  assert.equal(run.executionID, trialExecution);
  assert.deepEqual((await expect(api + "&runsFor=alpha", 200)).items.map(run => run.id), ["trial-alpha"]);
  await expect(api, 409, {action: "resume", id: "alpha", successfulRunId: "trial-beta"});
  await expect(api, 409, {action: "resume", id: "alpha", successfulRunId: "trial-alpha"});
  trialBackupStatus = "failed";
  await expect(api, 409, {action: "resume", id: "alpha", successfulRunId: "trial-alpha"});
  trialBackupStatus = "succeeded";
  await expect(api, 200, {action: "resume", id: "alpha", successfulRunId: "trial-alpha"});
  await expect(api, 200, {action: "pause", id: "alpha"});
  await expect(api, 200, {action: "delete", id: "alpha"});
  assert.equal(mutations.length, 6);
  assert.deepEqual(mockErrors, []);
});
