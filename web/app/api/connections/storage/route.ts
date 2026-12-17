import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {connectionSummary, getManagedConnection, rotateManifestKeyring, updateManagedConnection} from "../../../../lib/managed-connections";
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
      const response = json(await createAgeIdentity(req.signal));
      response.headers.set("Referrer-Policy", "no-referrer");
      return response;
    }
    if (input.action === "rotate-manifest-key") {
      const saved = await changeManagedWorker(connection, () =>
        updateManagedConnection(connection, {manifestKeyring: rotateManifestKeyring(connection)}));
      recordAudit("storage.rotate_manifest_key", connection.id, `active=${saved.manifestKeyring?.active ?? "k1"}`);
      return json({connection: connectionSummary(saved)});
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
