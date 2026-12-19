import {databaseFor, RequestError} from "./databases";
import type {ManagedConnection} from "./managed-connections";
import {workerManagement} from "./management-http";

export type KeyLifecycleEntry = {
  id: string;
  state: "active" | "retained";
  backups: string[];
  canRetire: boolean;
};

export type BackupKeyReference = {
  id: string;
  keyId: string | null;
  verified: boolean;
};

export type KeyLifecycleReport = {
  active: string;
  keys: KeyLifecycleEntry[];
  backups: BackupKeyReference[];
  inspected: boolean;
  unverifiedBackups: string[];
};

const backupIdPattern = /^[A-Za-z0-9_-]{1,100}$/;

export async function inspectKeyLifecycle(connection: ManagedConnection): Promise<KeyLifecycleReport> {
  const active = connection.manifestKeyring?.active ?? "k1";
  const keyIds = connection.manifestKeyring ? Object.keys(connection.manifestKeyring.keys) : ["k1"];
  const byKey = new Map<string, string[]>(keyIds.map(id => [id, []]));

  if (!connection.storage) {
    return {
      active,
      keys: keyIds.map(id => ({
        id,
        state: id === active ? "active" : "retained",
        backups: [],
        canRetire: id !== active,
      })),
      backups: [],
      inspected: true,
      unverifiedBackups: [],
    };
  }

  const db = databaseFor(connection.id);
  const listRes = await workerManagement(db, "recovery");
  if (!listRes.ok) {
    throw new RequestError(503, "Remote backup inventory could not be inspected. Key retirement is blocked until storage is reachable.");
  }
  const listData = await listRes.json();
  const items = Array.isArray(listData?.items) ? (listData.items as unknown[]).filter((x): x is string => typeof x === "string" && backupIdPattern.test(x)) : [];

  const backups: BackupKeyReference[] = [];
  const unverifiedBackups: string[] = [];

  for (const backupId of items) {
    const verifyRes = await workerManagement(db, "recovery?id=" + encodeURIComponent(backupId), "POST");
    if (!verifyRes.ok) {
      backups.push({id: backupId, keyId: null, verified: false});
      unverifiedBackups.push(backupId);
      continue;
    }
    const payload = await verifyRes.json();
    const manifestKeyId = typeof payload?.manifest?.KeyID === "string" && payload.manifest.KeyID
      ? payload.manifest.KeyID
      : "k1";
    backups.push({id: backupId, keyId: manifestKeyId, verified: true});
    const list = byKey.get(manifestKeyId);
    if (list) list.push(backupId);
    else byKey.set(manifestKeyId, [backupId]);
  }

  const keys: KeyLifecycleEntry[] = keyIds.map(id => {
    const refs = byKey.get(id) ?? [];
    return {
      id,
      state: id === active ? "active" : "retained",
      backups: refs,
      // Fail closed: never allow retiring a key if it is active, referenced by any backup,
      // or if any retained backup failed inspection.
      canRetire: id !== active && refs.length === 0 && unverifiedBackups.length === 0,
    };
  });

  return {
    active,
    keys,
    backups,
    inspected: true,
    unverifiedBackups,
  };
}

export async function verifyBackupKey(connection: ManagedConnection, backupId: string) {
  if (!connection.storage) {
    throw new RequestError(409, "Configure backup storage before verifying backups.");
  }
  if (typeof backupId !== "string" || !backupIdPattern.test(backupId)) {
    throw new RequestError(400, "Invalid backup ID.");
  }
  const db = databaseFor(connection.id);
  const res = await workerManagement(db, "recovery?id=" + encodeURIComponent(backupId), "POST");
  if (res.status === 422) {
    throw new RequestError(422, `Backup ${backupId} failed verification against the retained keyring.`);
  }
  if (!res.ok) {
    throw new RequestError(503, "Backup verification is temporarily unavailable.");
  }
  const payload = await res.json();
  const keyId = typeof payload?.manifest?.KeyID === "string" && payload.manifest.KeyID ? payload.manifest.KeyID : "k1";
  return {
    verified: true,
    backupId,
    keyId,
    verifiedAt: typeof payload?.manifest?.VerifiedAt === "string" ? payload.manifest.VerifiedAt : null,
  };
}
