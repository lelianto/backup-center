import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {connectionSummary, getManagedConnection, updateManagedConnection} from "../../../../lib/managed-connections";
import {checkOrigin, failure, json, readBody} from "../../../../lib/management-http";
import {checkStorage, createAgeIdentity, storageRemotes, storageSelection, validateRecipient} from "../../../../lib/managed-storage";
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
    const available = await storageRemotes(req.signal);
    if (typeof input.remote !== "string" || !available.includes(input.remote)) throw new RequestError(400, "Select an available storage remote.");
    if (connection.storage?.google) throw new RequestError(409, "This connection already uses Google Drive.");
    const storage = storageSelection(input, connection, input.remote);
    await validateRecipient(storage.recipient, req.signal);
    await checkStorage(storage.destination, req.signal);
    return json({connection: connectionSummary(updateManagedConnection(connection, {storage}))});
  } catch (error) {
    return failure(error, "Storage settings could not be saved");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
