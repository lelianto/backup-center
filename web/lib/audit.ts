import {DatabaseSync} from "node:sqlite";
import {mkdirSync} from "node:fs";
import {join} from "node:path";
import {dbraftEnv} from "./env";
import {googleWorkspaces} from "./workspace-context";

export type AuditEvent = {
  id: number;
  timestamp: string;
  actor: string;
  action: string;
  resource: string;
  detail: string;
};

const sensitivePattern = /(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?):\/\/\S+|AGE-SECRET-KEY-\S+|Bearer\s+\S+|(?:password|secret|token)=\S+/gi;

function sanitize(value: string, maxLength: number) {
  return value.replace(sensitivePattern, "[redacted]").replace(/[\p{Cc}]/gu, " ").trim().slice(0, maxLength);
}

function openAuditStore() {
  const dir = dbraftEnv("MANAGEMENT_STATE_DIR");
  if (!dir) return undefined;
  mkdirSync(dir, {recursive: true, mode: 0o700});
  const db = new DatabaseSync(join(dir, "audit.sqlite"));
  try {
    db.exec(`PRAGMA busy_timeout=5000;
      CREATE TABLE IF NOT EXISTS audit_events (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        timestamp TEXT NOT NULL,
        actor TEXT NOT NULL,
        action TEXT NOT NULL,
        resource TEXT NOT NULL,
        detail TEXT NOT NULL
      )`);
    return db;
  } catch (error) {
    db.close();
    throw error;
  }
}

export function recordAudit(action: string, resource: string, detail = "") {
  try {
    const db = openAuditStore();
    if (!db) return;
    try {
      const actor = googleWorkspaces() ? "workspace-user" : "admin";
      db.prepare("INSERT INTO audit_events(timestamp,actor,action,resource,detail) VALUES(?,?,?,?,?)")
        .run(new Date().toISOString(), actor, sanitize(action, 80), sanitize(resource, 120), sanitize(detail, 240));
    } finally {
      db.close();
    }
  } catch {
    // Audit logging must not leak errors or break completed mutations.
  }
}

export function listAuditEvents(limit = 50): AuditEvent[] {
  const safeLimit = Math.max(1, Math.min(200, Math.trunc(limit) || 50));
  const db = openAuditStore();
  if (!db) return [];
  try {
    return db.prepare("SELECT id,timestamp,actor,action,resource,detail FROM audit_events ORDER BY id DESC LIMIT ?")
      .all(safeLimit) as AuditEvent[];
  } finally {
    db.close();
  }
}
