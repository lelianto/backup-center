import {accessSync, constants, mkdirSync, statSync} from "node:fs";
import {NextResponse} from "next/server";
import {dbraftEnv} from "../../../lib/env";
import {managedEnabled} from "../../../lib/managed-connections";
import {isShuttingDown} from "../../../lib/managed-worker";
import {googleWorkspaces} from "../../../lib/workspace-context";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

function checkHealth() {
  if (isShuttingDown()) {
    return {ok: false, status: "shutting_down", detail: "Dashboard is shutting down."};
  }
  const workspaces = googleWorkspaces();
  if (workspaces) {
    if (!process.env.DBRAFT_GOOGLE_LOGIN_CLIENT_ID?.trim()) {
      return {ok: false, status: "misconfigured", detail: "Google workspace authentication is not configured."};
    }
  } else {
    const password = dbraftEnv("DASHBOARD_PASSWORD", "DASHBOARD_PASSWORD");
    if (!password || password.length < 32) {
      return {ok: false, status: "misconfigured", detail: "Dashboard password is not configured."};
    }
  }

  const stateDir = workspaces
    ? (process.env.DBRAFT_MANAGEMENT_STATE_DIR ?? process.env.BACKUP_MANAGEMENT_STATE_DIR)
    : dbraftEnv("MANAGEMENT_STATE_DIR", "MANAGEMENT_STATE_DIR");
  const keyFile = dbraftEnv("MANAGED_KEY_FILE");
  if (workspaces || stateDir || keyFile) {
    if (!stateDir || !keyFile) {
      return {ok: false, status: "misconfigured", detail: "Both state directory and managed key file are required."};
    }
    try {
      mkdirSync(stateDir, {recursive: true, mode: 0o700});
      accessSync(stateDir, constants.W_OK | constants.R_OK);
      const keyStat = statSync(keyFile);
      if (!keyStat.isFile() || keyStat.size < 32) {
        return {ok: false, status: "misconfigured", detail: "Managed key file must contain at least 32 bytes."};
      }
      accessSync(keyFile, constants.R_OK);
    } catch {
      return {ok: false, status: "misconfigured", detail: "Managed state directory or key file is unavailable."};
    }
  }

  return {
    ok: true,
    status: "ok",
    mode: workspaces ? "google-workspaces" : "self-hosted",
    managedEnabled: managedEnabled(),
  };
}

export function GET() {
  const result = checkHealth();
  return NextResponse.json(result, {
    status: result.ok ? 200 : 503,
    headers: {"Cache-Control": "no-store"},
  });
}

export function HEAD() {
  const result = checkHealth();
  return new NextResponse(null, {
    status: result.ok ? 200 : 503,
    headers: {"Cache-Control": "no-store"},
  });
}
