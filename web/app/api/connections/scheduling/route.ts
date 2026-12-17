import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {connectionSummary, getManagedConnection, managedTrigger, updateManagedConnection} from "../../../../lib/managed-connections";
import {checkOrigin, failure, json, readBody} from "../../../../lib/management-http";
import {sendmq} from "../../../../lib/schedules";
import {RequestError} from "../../../../lib/request-error";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  try {
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    return json({target: managedTrigger(connection.id), connection: connectionSummary(connection)});
  } catch (error) {
    return failure(error, "Scheduling settings unavailable");
  }
}

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    const target = managedTrigger(connection.id);
    if (!target) throw new RequestError(503, "The server has no managed HTTPS trigger origin.");
    const {sendmqKey} = await readBody(req);
    if (typeof sendmqKey !== "string" || !/^[A-Za-z0-9_-]{8,256}$/.test(sendmqKey)) {
      throw new RequestError(400, "Enter a SendMQ API key with schedule permissions.");
    }
    const response = await sendmq({id: connection.id, name: connection.name, type: connection.provider,
      workerOrigin: "", target, sendmqKey, legacy: false}, "");
    await response.body?.cancel();
    return json({connection: connectionSummary(updateManagedConnection(connection, {sendmqKey}))});
  } catch (error) {
    return failure(error, "Scheduling settings could not be saved");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
