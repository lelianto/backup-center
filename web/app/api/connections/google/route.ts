import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {getManagedConnection, sealGoogleState} from "../../../../lib/managed-connections";
import {checkOrigin, failure, json, readBody} from "../../../../lib/management-http";
import {storageSelection, validateRecipient} from "../../../../lib/managed-storage";
import {googleAuthorization, googleCallback, googleCookie, googleRemote, googleStateLifetime} from "../../../../lib/google-drive";
import {RequestError} from "../../../../lib/request-error";

export const runtime = "nodejs";

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    if (connection.storage && !connection.storage.google) throw new RequestError(409, "This connection already has a backup destination.");
    const storage = storageSelection(await readBody(req), connection, googleRemote);
    await validateRecipient(storage.recipient, req.signal);
    const grant = googleAuthorization(connection.id, connection.revision, storage);
    const response = json({url: grant.url});
    response.cookies.set(googleCookie, sealGoogleState(grant.state), {httpOnly: true, secure: grant.secure,
      sameSite: "lax", maxAge: googleStateLifetime, path: googleCallback});
    return response;
  } catch (error) {
    return failure(error, "Google Drive connection could not be started");
  }
}

export const POST = workspaceRoute(postWorkspace);
