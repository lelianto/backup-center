import assert from "node:assert/strict";
import {execFile as execFileCb, spawn} from "node:child_process";
import {createHash, randomBytes} from "node:crypto";
import {existsSync, readdirSync} from "node:fs";
import {chmod, mkdir, mkdtemp, rm, writeFile} from "node:fs/promises";
import {createServer} from "node:net";
import {tmpdir} from "node:os";
import {join, resolve} from "node:path";
import {once} from "node:events";
import {setTimeout as delay} from "node:timers/promises";
import test from "node:test";
import {promisify} from "node:util";
import {exportJWK, generateKeyPair, SignJWT} from "jose";

const execFile = promisify(execFileCb);

async function freePort() {
  const listener = createServer();
  listener.listen(0, "127.0.0.1");
  await once(listener, "listening");
  const {port} = listener.address();
  await new Promise(r => listener.close(r));
  return port;
}

function findPgBin() {
  if (!existsSync("/usr/lib/postgresql")) return undefined;
  const versions = readdirSync("/usr/lib/postgresql").sort((a, b) => Number(b) - Number(a));
  for (const v of versions) {
    const dir = `/usr/lib/postgresql/${v}/bin`;
    if (existsSync(join(dir, "initdb")) && existsSync(join(dir, "pg_ctl"))) return dir;
  }
  return undefined;
}

async function startRealAccountPostgres(t) {
  const pgBin = findPgBin();
  assert.ok(pgBin, "PostgreSQL initdb/pg_ctl must be installed for real account DB tests");
  const base = await mkdtemp(join(tmpdir(), "dbraft-accounts-pg-"));
  await chmod(base, 0o755);
  const pgData = join(base, "data");
  const certDir = join(base, "certs");
  await mkdir(certDir, {mode: 0o755});
  const port = await freePort();
  const isRoot = typeof process.getuid === "function" && process.getuid() === 0;

  const extFile = join(certDir, "ext.cnf");
  await writeFile(extFile, "subjectAltName=IP:127.0.0.1,DNS:localhost\n");
  await execFile("openssl", ["req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
    "-subj", "/CN=dbraft-accounts-test-ca", "-keyout", join(certDir, "ca.key"), "-out", join(certDir, "ca.crt")]);
  await execFile("openssl", ["req", "-newkey", "rsa:2048", "-nodes",
    "-subj", "/CN=127.0.0.1", "-keyout", join(certDir, "server.key"), "-out", join(certDir, "server.csr")]);
  await execFile("openssl", ["x509", "-req", "-in", join(certDir, "server.csr"),
    "-CA", join(certDir, "ca.crt"), "-CAkey", join(certDir, "ca.key"), "-CAcreateserial",
    "-out", join(certDir, "server.crt"), "-days", "1", "-extfile", extFile]);
  await chmod(join(certDir, "server.key"), 0o600);
  await chmod(join(certDir, "ca.crt"), 0o644);
  await mkdir(pgData, {mode: 0o700});
  if (isRoot) {
    await execFile("chown", ["-R", "postgres:postgres", pgData, certDir]);
    await execFile("chown", ["postgres:postgres", base]);
  }

  const pgExecOpts = isRoot
    ? {
        uid: Number((await execFile("id", ["-u", "postgres"])).stdout.trim()),
        gid: Number((await execFile("id", ["-g", "postgres"])).stdout.trim()),
      }
    : {};
  const runPg = (tool, args) => execFile(join(pgBin, tool), args, pgExecOpts);

  const ownerPassword = randomBytes(16).toString("hex");
  const appPassword = randomBytes(16).toString("hex");
  const pwFile = join(base, "pwfile");
  await writeFile(pwFile, ownerPassword + "\n", {mode: 0o644});
  await runPg("initdb", ["-D", pgData, "-U", "postgres", "--auth=scram-sha-256", `--pwfile=${pwFile}`]);
  await writeFile(join(pgData, "postgresql.auto.conf"), [
    "listen_addresses = '127.0.0.1'",
    `port = ${port}`,
    "ssl = on",
    `ssl_cert_file = '${join(certDir, "server.crt")}'`,
    `ssl_key_file = '${join(certDir, "server.key")}'`,
    `unix_socket_directories = '${base}'`,
  ].join("\n") + "\n");
  if (isRoot) await execFile("chown", ["postgres:postgres", join(pgData, "postgresql.auto.conf")]);
  await runPg("pg_ctl", ["-D", pgData, "-l", join(base, "pg.log"), "start"]);
  t.after(async () => {
    await runPg("pg_ctl", ["-D", pgData, "-m", "immediate", "stop"]).catch(() => {});
    await rm(base, {recursive: true, force: true});
  });

  const caFile = join(certDir, "ca.crt");
  const ownerEnv = {...process.env, PGPASSWORD: ownerPassword, PGSSLMODE: "verify-full", PGSSLROOTCERT: caFile};
  await execFile("psql", ["-h", "127.0.0.1", "-p", String(port), "-U", "postgres", "-d", "postgres",
    "-v", "ON_ERROR_STOP=1", "-c", "CREATE DATABASE dbraft_accounts;"], {env: ownerEnv});

  const migrationPath = resolve(process.cwd(), "db/migrations/001_workspace_accounts.sql");
  await execFile("psql", ["-h", "127.0.0.1", "-p", String(port), "-U", "postgres", "-d", "dbraft_accounts",
    "-v", "ON_ERROR_STOP=1", "-f", migrationPath], {env: ownerEnv});

  // Create least-privilege runtime role mirroring Neon production grants.
  await execFile("psql", ["-h", "127.0.0.1", "-p", String(port), "-U", "postgres", "-d", "dbraft_accounts",
    "-v", "ON_ERROR_STOP=1",
    "-c", `CREATE ROLE dbraft_app LOGIN PASSWORD '${appPassword}';`,
    "-c", "GRANT CONNECT ON DATABASE dbraft_accounts TO dbraft_app;",
    "-c", "GRANT USAGE ON SCHEMA public TO dbraft_app;",
    "-c", "GRANT SELECT, INSERT, UPDATE ON TABLE workspace_accounts TO dbraft_app;",
    "-c", "GRANT SELECT, INSERT ON TABLE workspace_audit_events TO dbraft_app;",
    "-c", "GRANT USAGE, SELECT ON SEQUENCE workspace_audit_events_id_seq TO dbraft_app;"], {env: ownerEnv});

  return {
    port,
    caFile,
    ownerEnv,
    appUrl: `postgresql://dbraft_app:${appPassword}@127.0.0.1:${port}/dbraft_accounts?sslmode=verify-full`,
    queryOwner: async sql => {
      const {stdout} = await execFile("psql", ["-h", "127.0.0.1", "-p", String(port), "-U", "postgres",
        "-d", "dbraft_accounts", "-t", "-A", "-v", "ON_ERROR_STOP=1", "-c", sql], {env: ownerEnv});
      return stdout.trim();
    },
  };
}

async function startWorkspaceDashboard(t, extraEnv = {}) {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-accounts-app-"));
  const state = join(dir, "state");
  const tools = join(dir, "bin");
  await mkdir(tools);
  await writeFile(join(dir, "key"), randomBytes(32), {mode: 0o600});
  await writeFile(join(tools, "psql"), "#!/bin/sh\nexit 0\n", {mode: 0o700});
  const key = await generateKeyPair("RS256");
  const jwk = {...await exportJWK(key.publicKey), kid: "accounts-test-key", alg: "RS256"};
  const preload = join(dir, "google-test-keys.mjs");
  await writeFile(preload, `const realFetch = globalThis.fetch;
globalThis.fetch = (url, options) => String(url) === "https://www.googleapis.com/oauth2/v3/certs"
  ? Promise.resolve(Response.json(${JSON.stringify({keys: [jwk]})})) : realFetch(url, options);`);

  const audience = "accounts-test-client";
  const issue = (sub, claims = {}) => new SignJWT({
    email: claims.email ?? `${sub}@example.test`,
    name: claims.name ?? sub,
    picture: claims.picture ?? "",
    email_verified: claims.verified ?? true,
  })
    .setProtectedHeader({alg: "RS256", kid: "accounts-test-key"})
    .setIssuer("https://accounts.google.com")
    .setAudience(audience)
    .setSubject(sub)
    .setIssuedAt()
    .setExpirationTime("10m")
    .sign(key.privateKey);

  const port = await freePort();
  const origin = `http://127.0.0.1:${port}`;
  const next = spawn(process.execPath, ["--import", preload, "node_modules/next/dist/bin/next", "start",
    "--hostname", "127.0.0.1", "--port", String(port)], {
    env: {
      ...process.env,
      PATH: tools + ":" + process.env.PATH,
      DBRAFT_GOOGLE_WORKSPACES: "1",
      DBRAFT_GOOGLE_LOGIN_CLIENT_ID: audience,
      DBRAFT_PUBLIC_LANDING: "1",
      DBRAFT_DASHBOARD_ORIGIN: origin,
      DBRAFT_MANAGEMENT_STATE_DIR: state,
      DBRAFT_MANAGED_KEY_FILE: join(dir, "key"),
      ...extraEnv,
    },
    stdio: "ignore",
  });
  const stopped = once(next, "exit");
  t.after(async () => {
    next.kill();
    await stopped;
    await rm(dir, {recursive: true, force: true});
  });

  for (let i = 0; i < 100; i++) {
    if (await fetch(origin).then(r => r.ok).catch(() => false)) break;
    if (i === 99 || next.exitCode !== null) throw Error("Accounts test dashboard did not start");
    await delay(100);
  }

  const request = (path, token, payload) => fetch(origin + path, {
    method: payload ? "POST" : "GET",
    headers: {
      ...token && {Authorization: "Bearer " + token},
      ...(payload ? {Origin: origin, "x-backup-action": "manage", "content-type": "application/json"} : {}),
    },
    body: payload ? JSON.stringify(payload) : undefined,
  });

  return {origin, issue, request};
}

test("Google workspaces persist accounts and isolated audit events in real TLS PostgreSQL", {timeout: 60_000}, async t => {
  if (!findPgBin()) {
    t.skip("Local PostgreSQL binaries not installed in this environment");
    return;
  }
  const pg = await startRealAccountPostgres(t);
  const app = await startWorkspaceDashboard(t, {
    DBRAFT_ACCOUNTS_DATABASE_URL: pg.appUrl,
    DBRAFT_ACCOUNTS_CA_FILE: pg.caFile,
  });

  const aliceToken = await app.issue("google-sub-alice", {email: "alice@example.com", name: "Alice Example"});
  const bobToken = await app.issue("google-sub-bob", {email: "bob@example.com", name: "Bob Example"});

  const invAlice = await app.request("/api/manage?view=inventory", aliceToken);
  assert.equal(invAlice.status, 200, await invAlice.clone().text());
  const invAliceJson = await invAlice.json();
  assert.equal(invAliceJson.account.email, "alice@example.com");
  assert.equal(invAliceJson.account.name, "Alice Example");
  assert.equal(invAliceJson.account.signInCount, 1);

  const invBob = await app.request("/api/manage?view=inventory", bobToken);
  assert.equal(invBob.status, 200, await invBob.clone().text());
  const invBobJson = await invBob.json();
  assert.equal(invBobJson.account.email, "bob@example.com");
  assert.equal(invBobJson.account.name, "Bob Example");
  assert.equal(invBobJson.account.signInCount, 1);

  const expectedAliceWs = createHash("sha256").update("dbraft:google:google-sub-alice").digest("hex");
  const expectedBobWs = createHash("sha256").update("dbraft:google:google-sub-bob").digest("hex");
  const rows = await pg.queryOwner("SELECT workspace_id || '|' || google_sub || '|' || email || '|' || name FROM workspace_accounts ORDER BY email;");
  assert.deepEqual(rows.split("\n"), [
    `${expectedAliceWs}|google-sub-alice|alice@example.com|Alice Example`,
    `${expectedBobWs}|google-sub-bob|bob@example.com|Bob Example`,
  ]);

  const created = await app.request("/api/connections", aliceToken, {
    action: "create",
    provider: "postgres",
    name: "Alice Primary",
    connectionURL: "postgresql://synthetic:supersecret@8.8.8.8/demo",
  });
  assert.equal(created.status, 201, await created.clone().text());
  const {connection} = await created.json();

  const auditAlice = await (await app.request("/api/manage?view=audit", aliceToken)).json();
  const auditBob = await (await app.request("/api/manage?view=audit", bobToken)).json();
  assert.equal(auditAlice.items.length, 1);
  assert.equal(auditAlice.items[0].actor, "alice@example.com");
  assert.equal(auditAlice.items[0].action, "connection.create");
  assert.equal(auditAlice.items[0].resource, connection.id);
  assert.equal(auditBob.items.length, 0);

  const dbAudit = await pg.queryOwner("SELECT workspace_id || '|' || actor || '|' || action || '|' || resource FROM workspace_audit_events;");
  assert.equal(dbAudit, `${expectedAliceWs}|alice@example.com|connection.create|${connection.id}`);
  assert.equal(dbAudit.includes("supersecret"), false);
});

test("accounts database fails closed on disabled TLS or unreachable database", {timeout: 45_000}, async t => {
  const appInsecure = await startWorkspaceDashboard(t, {
    DBRAFT_ACCOUNTS_DATABASE_URL: "postgresql://dbraft_app:secret@127.0.0.1:5432/neondb?sslmode=disable",
  });
  const tokenA = await appInsecure.issue("google-sub-fail-tls");
  const resInsecure = await appInsecure.request("/api/manage?view=inventory", tokenA);
  assert.equal(resInsecure.status, 503);

  const closedPort = await freePort();
  const appDown = await startWorkspaceDashboard(t, {
    DBRAFT_ACCOUNTS_DATABASE_URL: `postgresql://dbraft_app:secret@127.0.0.1:${closedPort}/neondb?sslmode=require`,
  });
  const tokenB = await appDown.issue("google-sub-fail-down");
  const resDown = await appDown.request("/api/manage?view=inventory", tokenB);
  assert.equal(resDown.status, 503);
});
