/** Prefer the new setting, including an explicitly empty value. */
export function dbraftEnv(setting: string, legacyKey = `BACKUP_${setting}`): string | undefined {
  return process.env[`DBRAFT_${setting}`] ?? process.env[legacyKey];
}
