import {currentWorkspace, googleWorkspaces, workspaceDirectory} from "./workspace-context";

const hostOnly = new Set(["DATABASES_FILE", "STATE_DIR", "WORKER_TOKEN", "MANAGEMENT_TOKEN", "PUBLIC_URL",
  "RCLONE_CONFIG", "NEON_PROJECT_ID", "NEON_API_KEY", "SUPABASE_API_TOKEN", "ALERT_HOSTS",
  "MANAGED_TRIGGER_ORIGIN", "S3_ENDPOINT_HOSTS"]);

/** Prefer the new setting, including an explicitly empty value. */
export function dbraftEnv(setting: string, legacyKey = `BACKUP_${setting}`): string | undefined {
  if (googleWorkspaces()) {
    if (setting === "MANAGEMENT_STATE_DIR") {
      const id = currentWorkspace();
      return id ? workspaceDirectory(id) : undefined;
    }
    if (hostOnly.has(setting)) return undefined;
  }
  return process.env[`DBRAFT_${setting}`] ?? process.env[legacyKey];
}
