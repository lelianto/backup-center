import {workspaceRoute} from "../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {databaseFor, RequestError} from "../../../lib/databases";
import {checkOrigin, failure, json, readBody, workerManagement} from "../../../lib/management-http";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  try {
    const db = databaseFor(req.nextUrl.searchParams.get("database"));
    const response = await workerManagement(db, "recovery");
    if (!response.ok) throw Error("Recovery inventory unavailable");
    const {items} = await response.json();
    if (!(Array.isArray(items) && items.every(id => typeof id === "string"))) throw Error("Invalid recovery inventory");
    return json({items});
  } catch (error) {
    return failure(error, "Recovery inventory unavailable");
  }
}

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const db = databaseFor(req.nextUrl.searchParams.get("database"));
    const {id, action} = await readBody(req);
    if (action !== "verify" || typeof id !== "string" || !/^[A-Za-z0-9_-]{1,100}$/.test(id)) {
      throw new RequestError(400, "Invalid recovery request");
    }
    const response = await workerManagement(db, "recovery?id=" + encodeURIComponent(id), "POST");
    if (response.status === 422) throw new RequestError(422, "Backup could not be verified");
    if (!response.ok) throw Error("Verification unavailable");
    return json(await response.json());
  } catch (error) {
    return failure(error, "Recovery verification unavailable");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
