import {timingSafeEqual} from "node:crypto";
import {NextRequest} from "next/server";
import {getManagedConnection, managedTrigger} from "../../../../lib/managed-connections";
import {googleWorkspaces} from "../../../../lib/workspace-context";
import {managedWorkerOrigin} from "../../../../lib/managed-worker";
import {RequestError} from "../../../../lib/request-error";

export const runtime = "nodejs";

export async function POST(req: NextRequest, context: {params: Promise<{id: string}>}) {
  if (googleWorkspaces()) return new Response(null, {status: 404});
  try {
    const {id} = await context.params;
    if (!managedTrigger(id)) return new Response(null, {status: 404});
    const connection = getManagedConnection(id);
    const supplied = Buffer.from(req.headers.get("authorization") || "");
    const expected = Buffer.from("Bearer " + connection.workerToken);
    if (!connection.sendmqKey || supplied.length !== expected.length || !timingSafeEqual(supplied, expected)) {
      return new Response(null, {status: 401});
    }
    const delivery = req.headers.get("x-sendmq-delivery-id");
    if (!delivery || !/^[\x21-\x7e]{1,255}$/.test(delivery) || delivery.includes(",") || req.headers.has("idempotency-key")) {
      return new Response(null, {status: 400});
    }
    const origin = await managedWorkerOrigin(connection);
    const response = await fetch(origin + "/backup", {method: "POST", headers: {
      Authorization: "Bearer " + connection.workerToken, "X-SendMQ-Delivery-Id": delivery,
    }, signal: AbortSignal.timeout(15_000), redirect: "error", cache: "no-store"});
    const retry = response.headers.get("retry-after");
    return new Response(response.body, {status: response.status, headers: retry ? {"Retry-After": retry} : undefined});
  } catch (error) {
    return new Response(null, {status: error instanceof RequestError && error.status === 404 ? 404 : 503});
  }
}
