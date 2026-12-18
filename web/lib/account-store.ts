import {readFileSync} from "node:fs";
import {Pool} from "pg";
import {dbraftEnv} from "./env";

export type GoogleAccountIdentity = {
  sub: string;
  email: string;
  name: string;
  picture: string;
};

export type WorkspaceAccount = {
  workspaceId: string;
  email: string;
  name: string;
  pictureUrl: string;
  createdAt: string;
  lastSeenAt: string;
  signInCount: number;
};

export type RemoteAuditEvent = {
  id: number;
  timestamp: string;
  actor: string;
  action: string;
  resource: string;
  detail: string;
};

type CachedAccount = {
  account: WorkspaceAccount;
  syncedAt: number;
};

type AccountStoreState = {
  pool?: Pool;
  poolUrl?: string;
  cache: Map<string, CachedAccount>;
  pendingAudits: Map<string, Set<Promise<void>>>;
};

const globals = globalThis as typeof globalThis & {dbraftAccountStore?: AccountStoreState};
const state: AccountStoreState = globals.dbraftAccountStore ??= {
  cache: new Map(),
  pendingAudits: new Map(),
};

const workspaceIDPattern = /^[a-f0-9]{64}$/;
const disallowedSSLModes = new Set(["disable", "allow", "prefer"]);
const maxCacheEntries = 2000;

function cacheTtlMs() {
  const raw = Number(dbraftEnv("ACCOUNTS_CACHE_TTL_MS") ?? "300000");
  return Number.isFinite(raw) && raw >= 0 ? raw : 300_000;
}

export function accountsDatabaseEnabled() {
  return Boolean(dbraftEnv("ACCOUNTS_DATABASE_URL")?.trim());
}

export function parseAccountsDatabaseConfig(rawUrl: string, caFile?: string) {
  let parsed: URL;
  try {
    parsed = new URL(rawUrl.trim());
  } catch {
    throw Error("DBRAFT_ACCOUNTS_DATABASE_URL must be a valid PostgreSQL URL.");
  }
  if (parsed.protocol !== "postgres:" && parsed.protocol !== "postgresql:") {
    throw Error("DBRAFT_ACCOUNTS_DATABASE_URL must use postgres:// or postgresql://.");
  }
  if (!parsed.hostname) {
    throw Error("DBRAFT_ACCOUNTS_DATABASE_URL must include a hostname.");
  }
  const sslMode = (parsed.searchParams.get("sslmode") ?? "").toLowerCase();
  if (sslMode && disallowedSSLModes.has(sslMode)) {
    throw Error("DBRAFT_ACCOUNTS_DATABASE_URL requires TLS (sslmode=require or verify-full).");
  }
  // Remove sslmode from the URL passed to pg so our explicit strict TLS config is never downgraded.
  parsed.searchParams.delete("sslmode");
  const caPath = caFile?.trim() || dbraftEnv("ACCOUNTS_CA_FILE")?.trim() || process.env.PGSSLROOTCERT?.trim();
  const ca = caPath ? readFileSync(caPath, "utf8") : undefined;
  return {
    connectionString: parsed.toString(),
    ssl: {rejectUnauthorized: true, ...(ca ? {ca} : {})},
  };
}

function getPool() {
  const rawUrl = dbraftEnv("ACCOUNTS_DATABASE_URL")?.trim();
  if (!rawUrl) return undefined;
  if (state.pool && state.poolUrl === rawUrl) return state.pool;
  if (state.pool) {
    void state.pool.end().catch(() => {});
    state.pool = undefined;
    state.poolUrl = undefined;
  }
  const config = parseAccountsDatabaseConfig(rawUrl);
  const pool = new Pool({
    connectionString: config.connectionString,
    ssl: config.ssl,
    max: 5,
    idleTimeoutMillis: 15_000,
    connectionTimeoutMillis: 8_000,
    query_timeout: 8_000,
    allowExitOnIdle: true,
  });
  pool.on("error", () => {
    // Pool errors are handled per-query; prevent unhandled EventEmitter crashes.
  });
  state.pool = pool;
  state.poolUrl = rawUrl;
  return pool;
}

function mapAccountRow(row: {
  workspace_id: string;
  email: string;
  name: string;
  picture_url: string;
  created_at: Date | string;
  last_seen_at: Date | string;
  sign_in_count: string | number;
}): WorkspaceAccount {
  return {
    workspaceId: row.workspace_id,
    email: row.email,
    name: row.name,
    pictureUrl: row.picture_url,
    createdAt: row.created_at instanceof Date ? row.created_at.toISOString() : String(row.created_at),
    lastSeenAt: row.last_seen_at instanceof Date ? row.last_seen_at.toISOString() : String(row.last_seen_at),
    signInCount: Number(row.sign_in_count) || 1,
  };
}

function cacheAccount(account: WorkspaceAccount) {
  if (state.cache.size >= maxCacheEntries && !state.cache.has(account.workspaceId)) {
    const oldest = state.cache.keys().next().value;
    if (oldest) state.cache.delete(oldest);
  }
  state.cache.set(account.workspaceId, {account, syncedAt: Date.now()});
}

export function getCachedWorkspaceAccount(workspaceId: string): WorkspaceAccount | undefined {
  return state.cache.get(workspaceId)?.account;
}

export async function syncWorkspaceAccount(workspaceId: string, identity: GoogleAccountIdentity): Promise<WorkspaceAccount | undefined> {
  if (!accountsDatabaseEnabled()) return undefined;
  if (!workspaceIDPattern.test(workspaceId)) throw Error("Invalid workspace ID");
  const email = identity.email.trim().slice(0, 320);
  const name = identity.name.trim().slice(0, 200);
  const pictureUrl = identity.picture.trim().slice(0, 512);
  if (!email) throw Error("Verified Google email is required");

  const ttl = cacheTtlMs();
  const cached = state.cache.get(workspaceId);
  if (cached && ttl > 0 && Date.now() - cached.syncedAt < ttl &&
      cached.account.email === email && cached.account.name === name && cached.account.pictureUrl === pictureUrl) {
    return cached.account;
  }

  const pool = getPool();
  if (!pool) return undefined;
  const result = await pool.query<{
    workspace_id: string;
    email: string;
    name: string;
    picture_url: string;
    created_at: Date | string;
    last_seen_at: Date | string;
    sign_in_count: string | number;
  }>(
    `INSERT INTO workspace_accounts (workspace_id, google_sub, email, name, picture_url)
     VALUES ($1, $2, $3, $4, $5)
     ON CONFLICT (workspace_id) DO UPDATE SET
       email = EXCLUDED.email,
       name = EXCLUDED.name,
       picture_url = EXCLUDED.picture_url,
       last_seen_at = now(),
       sign_in_count = CASE
         WHEN workspace_accounts.last_seen_at < now() - interval '30 minutes'
           THEN workspace_accounts.sign_in_count + 1
         ELSE workspace_accounts.sign_in_count
       END
     RETURNING workspace_id, email, name, picture_url, created_at, last_seen_at, sign_in_count`,
    [workspaceId, identity.sub, email, name, pictureUrl],
  );
  const row = result.rows[0];
  if (!row) throw Error("Workspace account upsert returned no row");
  const account = mapAccountRow(row);
  cacheAccount(account);
  return account;
}

export async function getWorkspaceAccount(workspaceId: string): Promise<WorkspaceAccount | undefined> {
  if (!accountsDatabaseEnabled() || !workspaceIDPattern.test(workspaceId)) return undefined;
  const cached = state.cache.get(workspaceId);
  if (cached && cacheTtlMs() > 0 && Date.now() - cached.syncedAt < cacheTtlMs()) {
    return cached.account;
  }
  const pool = getPool();
  if (!pool) return undefined;
  const result = await pool.query<{
    workspace_id: string;
    email: string;
    name: string;
    picture_url: string;
    created_at: Date | string;
    last_seen_at: Date | string;
    sign_in_count: string | number;
  }>(
    `SELECT workspace_id, email, name, picture_url, created_at, last_seen_at, sign_in_count
     FROM workspace_accounts
     WHERE workspace_id = $1`,
    [workspaceId],
  );
  const row = result.rows[0];
  if (!row) return undefined;
  const account = mapAccountRow(row);
  cacheAccount(account);
  return account;
}

export function queueRemoteAuditEvent(
  workspaceId: string,
  event: {actor: string; action: string; resource: string; detail: string},
) {
  if (!accountsDatabaseEnabled() || !workspaceIDPattern.test(workspaceId)) return;
  let pending = state.pendingAudits.get(workspaceId);
  if (!pending) {
    pending = new Set();
    state.pendingAudits.set(workspaceId, pending);
  }
  const task = (async () => {
    const pool = getPool();
    if (!pool) return;
    await pool.query(
      `INSERT INTO workspace_audit_events (workspace_id, actor, action, resource, detail)
       VALUES ($1, $2, $3, $4, $5)`,
      [workspaceId, event.actor, event.action, event.resource, event.detail],
    );
  })().catch(() => {
    // Remote audit failure must not break already-completed mutations.
  }).finally(() => {
    pending?.delete(task);
    if (pending && pending.size === 0) state.pendingAudits.delete(workspaceId);
  });
  pending.add(task);
}

export async function listRemoteAuditEvents(workspaceId: string, limit: number): Promise<RemoteAuditEvent[] | undefined> {
  if (!accountsDatabaseEnabled() || !workspaceIDPattern.test(workspaceId)) return undefined;
  const pending = state.pendingAudits.get(workspaceId);
  if (pending && pending.size > 0) {
    await Promise.allSettled([...pending]);
  }
  const pool = getPool();
  if (!pool) return undefined;
  const safeLimit = Math.max(1, Math.min(200, Math.trunc(limit) || 50));
  const result = await pool.query<{
    id: string | number;
    event_at: Date | string;
    actor: string;
    action: string;
    resource: string;
    detail: string;
  }>(
    `SELECT id, event_at, actor, action, resource, detail
     FROM workspace_audit_events
     WHERE workspace_id = $1
     ORDER BY id DESC
     LIMIT $2`,
    [workspaceId, safeLimit],
  );
  return result.rows.map((row: {
    id: string | number;
    event_at: Date | string;
    actor: string;
    action: string;
    resource: string;
    detail: string;
  }) => ({
    id: Number(row.id),
    timestamp: row.event_at instanceof Date ? row.event_at.toISOString() : String(row.event_at),
    actor: row.actor,
    action: row.action,
    resource: row.resource,
    detail: row.detail,
  }));
}
