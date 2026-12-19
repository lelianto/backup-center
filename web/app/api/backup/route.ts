import {workspaceRoute} from "../../../lib/google-workspace-auth";
import {NextRequest, NextResponse} from "next/server";
import {recordAudit} from "../../../lib/audit";
import {databaseFor, RequestError} from "../../../lib/databases";
import {checkOrigin, failure, workerExecution} from "../../../lib/management-http";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function proxy(req: NextRequest) {
  try {
    const id = req.nextUrl.searchParams.get("id") || "";
    if (!/^[A-Za-z0-9_-]{1,100}$/.test(id) || (req.method === "POST" && /^smq-[a-f0-9]{64}$/.test(id))) {
      throw new RequestError(400, "Invalid execution ID");
    }
    if (req.method === "POST") checkOrigin(req, "run");
    const timeout = req.nextUrl.searchParams.get("timeoutSeconds");
    if (timeout !== null && (req.method !== "POST" || !/^\d{1,4}$/.test(timeout) || Number(timeout) < 1 || Number(timeout) > 7200)) {
      throw new RequestError(400, "Backup timeout must be between 1 and 7200 seconds");
    }
    const db = databaseFor(req.nextUrl.searchParams.get("database"));
    const response = await workerExecution(db, req.method, id, timeout === null ? undefined : Number(timeout), req.signal);
    if (req.method === "POST") {
      recordAudit("backup.run", db.id, `id=${id} status=${response.status}`, response.ok ? "success" : "error");
    }
    return new NextResponse(await response.text(), {
      status: response.status,
      headers: {"Content-Type": "text/plain", "Cache-Control": "no-store"},
    });
  } catch (error) {
    return failure(error, "Worker unavailable or request timed out. Check the execution ID before retrying.", 502);
  }
}

export const GET = workspaceRoute(proxy);
export const POST = workspaceRoute(proxy);
