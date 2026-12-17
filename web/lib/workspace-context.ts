import {AsyncLocalStorage} from "node:async_hooks";
import {createHash} from "node:crypto";
import {existsSync, mkdirSync, readdirSync} from "node:fs";
import {join} from "node:path";

const globals = globalThis as typeof globalThis & {dbraftWorkspaceContext?: AsyncLocalStorage<string>};
const context = globals.dbraftWorkspaceContext ??= new AsyncLocalStorage<string>();
const workspaceID = /^[a-f0-9]{64}$/;

export const googleWorkspaces = () => process.env.DBRAFT_GOOGLE_WORKSPACES === "1";
export const currentWorkspace = () => context.getStore();

function baseDirectory() {
  const state = process.env.DBRAFT_MANAGEMENT_STATE_DIR ?? process.env.BACKUP_MANAGEMENT_STATE_DIR;
  return state ? join(state, "workspaces") : undefined;
}

export function workspaceDirectory(id: string) {
  const base = baseDirectory();
  return base && workspaceID.test(id) ? join(base, id) : undefined;
}

export function provisionWorkspace(subject: string) {
  const id = createHash("sha256").update("dbraft:google:" + subject).digest("hex");
  const dir = workspaceDirectory(id);
  if (!dir) throw Error("Workspace storage unavailable");
  mkdirSync(dir, {recursive: true, mode: 0o700});
  return id;
}

export function withWorkspace<T>(id: string, action: () => T): T {
  if (!workspaceID.test(id)) throw Error("Invalid workspace");
  return context.run(id, action);
}

export async function forEachWorkspace(action: () => Promise<void>) {
  if (!googleWorkspaces()) return action();
  const directory = baseDirectory();
  if (!directory || !existsSync(directory)) return;
  const entries = readdirSync(directory, {withFileTypes: true});
  for (const entry of entries) {
    if (entry.isDirectory() && workspaceID.test(entry.name)) {
      await withWorkspace(entry.name, action).catch(() => {});
    }
  }
}
