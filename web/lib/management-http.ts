import {dbraftEnv} from "./env";
import {NextRequest, NextResponse} from "next/server";
import {Database, RequestError} from "./databases";

export function json(value: unknown, status = 200) {
  return NextResponse.json(value, {status, headers: {"Cache-Control": "no-store"}});
}

export function failure(error: unknown, message: string, status = 503) {
  return error instanceof RequestError ? json({error: error.message}, error.status) : json({error: message}, status);
}

export function checkOrigin(req: NextRequest, action: "manage" | "run") {
  const origin = dbraftEnv("DASHBOARD_ORIGIN", "DASHBOARD_ORIGIN");
  if (!origin || req.headers.get("origin") !== origin || req.headers.get("x-backup-action") !== action) {
    throw new RequestError(403, "Invalid origin");
  }
}

export async function readBody(req: NextRequest): Promise<Record<string, unknown>> {
  const body = await req.json().catch(() => null);
  if (!body || typeof body !== "object" || Array.isArray(body)) throw new RequestError(400, "Invalid request body");
  return body;
}

export async function workerManagement(db: Database, path: string, method = "GET") {
  if (!db.managementToken) throw new RequestError(503, "Worker management is unavailable");
  return fetch(db.workerOrigin + "/manage/" + path, {
    method,
    headers: {Authorization: "Bearer " + db.managementToken},
    redirect: "error",
    cache: "no-store",
    signal: AbortSignal.timeout(method === "POST" ? 305_000 : 20_000),
  });
}

export async function workerExecution(db: Database, method: string, id: string) {
  if (!db.workerToken) throw new RequestError(503, "Worker not configured");
  return fetch(db.workerOrigin + "/backup", {
    method,
    headers: {Authorization: "Bearer " + db.workerToken, "Idempotency-Key": id},
    cache: "no-store",
    redirect: "error",
    signal: AbortSignal.timeout(method === "POST" ? 31 * 60_000 : 15_000),
  });
}
