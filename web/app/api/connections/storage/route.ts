import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {connectionSummary, getManagedConnection, retireManifestKey, rotateManifestKeyring, updateManagedConnection} from "../../../../lib/managed-connections";
import {inspectKeyLifecycle, verifyBackupKey} from "../../../../lib/key-lifecycle";
import {checkOrigin, failure, json, readBody} from "../../../../lib/management-http";
import {checkStorage, createAgeIdentity, storageRemotes, storageSelection, validateRecipient} from "../../../../lib/managed-storage";
import {changeManagedWorker} from "../../../../lib/managed-worker";
import {recordAudit} from "../../../../lib/audit";
import {RequestError} from "../../../../lib/request-error";
import {googleClient} from "../../../../lib/google-drive";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  try {
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    if (req.nextUrl.searchParams.get("view") === "keys") {
      return json(await inspectKeyLifecycle(connection));
    }
    return json({remotes: await storageRemotes(req.signal), googleEnabled: !!googleClient(), connection: connectionSummary(connection)});
  } catch (error) {
    return failure(error, "Storage settings unavailable");
  }
}

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    const input = await readBody(req);
    if (input.action === "generate-identity") {
      const identity = await createAgeIdentity(req.signal);
      recordAudit("storage.generate_identity", connection.id, `recipient=${identity.recipient}`);
      const response = json(identity);
      response.headers.set("Referrer-Policy", "no-referrer");
      return response;
    }
    if (input.action === "rotate-manifest-key") {
      const saved = await changeManagedWorker(connection, () =>
        updateManagedConnection(connection, {manifestKeyring: rotateManifestKeyring(connection)}));
      recordAudit("storage.rotate_manifest_key", connection.id, `active=${saved.manifestKeyring?.active ?? "k1"}`);
      return json({connection: connectionSummary(saved)});
    }
    if (input.action === "retire-manifest-key") {
      const keyId = typeof input.keyId === "string" ? input.keyId : "";
      if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(keyId)) {
        throw new RequestError(400, "Invalid manifest key ID.");
      }
      const lifecycle = await inspectKeyLifecycle(connection);
      const entry = lifecycle.keys.find(item => item.id === keyId);
      if (!entry) {
        throw new RequestError(404, `Manifest key ${keyId} was not found in this keyring.`);
      }
      if (entry.state === "active") {
        recordAudit("storage.retire_manifest_key_blocked", connection.id, `key=${keyId} reason=active`);
        throw new RequestError(409, "Cannot retire the active manifest signing key. Rotate to a new key first.");
      }
      if (entry.backups.length > 0 || lifecycle.unverifiedBackups.length > 0) {
        recordAudit("storage.retire_manifest_key_blocked", connection.id, `key=${keyId} backups=${entry.backups.length}`);
        throw new RequestError(
          409,
          entry.backups.length > 0
            ? `Cannot retire key ${keyId}: still required by ${entry.backups.length} retained backup${entry.backups.length === 1 ? "" : "s"}.`
            : `Cannot retire key ${keyId}: ${lifecycle.unverifiedBackups.length} backup manifest(s) could not be inspected.`,
        );
      }
      const saved = await changeManagedWorker(connection, () =>
        updateManagedConnection(connection, {manifestKeyring: retireManifestKey(connection, keyId)}));
      recordAudit("storage.retire_manifest_key", connection.id, `retired=${keyId} active=${saved.manifestKeyring?.active ?? "k1"}`);
      return json({connection: connectionSummary(saved), retired: keyId});
    }
    if (input.action === "verify-backup-key") {
      const backupId = typeof input.backupId === "string" ? input.backupId : "";
      const result = await verifyBackupKey(connection, backupId);
      recordAudit("storage.verify_backup_key", connection.id, `id=${backupId} key=${result.keyId}`);
      return json(result);
    }
    if (input.action === "rotate-recipient") {
      if (!connection.storage) throw new RequestError(409, "Set up a backup destination before rotating the age recipient.");
      const recipient = input.recipient;
      if (typeof recipient !== "string" || !/^age1[023456789acdefghjklmnpqrstuvwxyz]{58}$/.test(recipient)) {
        throw new RequestError(400, "Enter a public age recipient.");
      }
      await validateRecipient(recipient, req.signal);
      const saved = await changeManagedWorker(connection, () =>
        updateManagedConnection(connection, {storage: {...connection.storage!, recipient}}));
      recordAudit("storage.rotate_recipient", connection.id, "Rotated age recipient");
      return json({connection: connectionSummary(saved)});
    }
    if (input.action === "detach") {
      if (!connection.storage) throw new RequestError(409, "This connection has no backup destination to disconnect.");
      if (input.confirmation !== connection.name) throw new RequestError(400, "Type the connection name to disconnect storage.");
      const saved = await changeManagedWorker(connection, () =>
        updateManagedConnection(connection, {storage: undefined, nativeSchedule: undefined}));
      recordAudit("storage.detach", connection.id, `Disconnected storage for ${connection.name}`);
      return json({connection: connectionSummary(saved)});
    }
    const available = await storageRemotes(req.signal);
    if (typeof input.remote !== "string" || !available.includes(input.remote)) throw new RequestError(400, "Select an available storage remote.");
    if (connection.storage?.google) throw new RequestError(409, "This connection already uses Google Drive.");
    const storage = storageSelection(input, connection, input.remote);
    await validateRecipient(storage.recipient, req.signal);
    await checkStorage(storage.destination, req.signal);
    const saved = await changeManagedWorker(connection, () => updateManagedConnection(connection, {storage}));
    recordAudit("storage.configure", connection.id, storage.destination);
    return json({connection: connectionSummary(saved)});
  } catch (error) {
    return failure(error, "Storage settings could not be saved");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
