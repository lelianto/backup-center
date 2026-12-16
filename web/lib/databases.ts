import {readFileSync} from "node:fs";
import {join} from "node:path";

type Database = {
  id: string;
  name: string;
  type: string;
  workerOrigin: string;
  workerToken?: string;
  managementToken?: string;
  sendmqKey?: string;
  target?: string;
  stateDir?: string;
  legacy: boolean;
};

export class RequestError extends Error {
  constructor(readonly status: number, message: string) {
    super(message);
  }
}

function httpsURL(value: unknown, pathname?: string) {
  if (typeof value !== "string") throw Error("Worker URL required");
  const url = new URL(value);
  const loopback = ["127.0.0.1", "[::1]"].includes(url.hostname);
  const validProtocol = url.protocol === "https:" ||
    (pathname === "/" && loopback && url.protocol === "http:");
  if (!validProtocol || url.username || url.password || url.search || url.hash ||
      (pathname && url.pathname !== pathname)) throw Error("Invalid worker URL");
  return url;
}

function secret(name: unknown) {
  if (typeof name !== "string" || !/^[A-Z][A-Z0-9_]*$/.test(name)) {
    throw Error("Invalid environment variable name");
  }
  const value = process.env[name];
  if (!value) throw Error("Database secret missing");
  return value;
}

export function databases(): Database[] {
  const config = process.env.BACKUP_DATABASES_FILE;
  if (!config) {
    const target = process.env.BACKUP_PUBLIC_URL;
    return [{
      id: "default",
      name: process.env.BACKUP_PROJECT_NAME || "Configured worker",
      type: process.env.BACKUP_SOURCE || "unknown",
      workerOrigin: "http://127.0.0.1:8080",
      workerToken: process.env.BACKUP_WORKER_TOKEN,
      managementToken: process.env.BACKUP_MANAGEMENT_TOKEN,
      stateDir: process.env.BACKUP_STATE_DIR,
      sendmqKey: process.env.SENDMQ_API_KEY,
      target: target && httpsURL(target).href,
      legacy: true,
    }];
  }
  const entries = JSON.parse(readFileSync(config, "utf8"));
  if (!Array.isArray(entries) || entries.length === 0) throw Error("Empty database registry");
  const root = process.env.BACKUP_MANAGEMENT_STATE_DIR;
  if (!root) throw Error("Management state directory required");
  const ids = new Set<string>();
  const origins = new Set<string>();
  const targets = new Set<string>();
  const tokens = new Set<string>();
  return entries.map(entry => {
    const {id, name, type} = entry;
    if (typeof id !== "string" || !/^[a-z0-9][a-z0-9_-]{0,63}$/.test(id) ||
        typeof name !== "string" || !name.trim() || name.length > 100 ||
        !["postgres", "supabase", "mongo"].includes(type)) throw Error("Invalid database descriptor");
    const workerOrigin = httpsURL(entry.workerOrigin, "/").origin;
    const workerToken = secret(entry.workerTokenEnv);
    const managementToken = secret(entry.managementTokenEnv);
    const target = entry.publicTarget === undefined ? undefined : httpsURL(entry.publicTarget, "/backup").href;
    const sendmqKey = entry.sendmqKeyEnv === undefined ? undefined : secret(entry.sendmqKeyEnv);
    if (ids.has(id) || origins.has(workerOrigin) || (target && targets.has(target)) ||
        workerToken.length < 32 || managementToken.length < 32 || workerToken === managementToken ||
        tokens.has(workerToken) || tokens.has(managementToken) || Boolean(target) !== Boolean(sendmqKey)) {
      throw Error("Database configuration must be isolated");
    }
    ids.add(id);
    origins.add(workerOrigin);
    if (target) targets.add(target);
    tokens.add(workerToken);
    tokens.add(managementToken);
    return {id, name, type, workerOrigin, workerToken, managementToken, target, sendmqKey,
      stateDir: join(root, id), legacy: false};
  });
}

export function databaseFor(id: string | null): Database {
  const all = databases();
  if (id === null && all.length === 1) return all[0];
  if (id === null) throw new RequestError(400, "Select a database");
  const db = all.find(item => item.id === id);
  if (!db) throw new RequestError(404, "Unknown database");
  return db;
}

export type {Database};
