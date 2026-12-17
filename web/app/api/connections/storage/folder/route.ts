import {workspaceRoute} from "../../../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {getManagedConnection} from "../../../../../lib/managed-connections";
import {failure, json} from "../../../../../lib/management-http";
import {driveFolderURL} from "../../../../../lib/managed-storage";
import {RequestError} from "../../../../../lib/request-error";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  try {
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    return json({url: await driveFolderURL(connection.storage, req.signal)});
  } catch (error) {
    if (error instanceof RequestError && error.status === 404) return json({url: null});
    return failure(error, "Google Drive folder unavailable");
  }
}

export const GET = workspaceRoute(getWorkspace);
