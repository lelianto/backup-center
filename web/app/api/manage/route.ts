import {dbraftEnv} from "../../../lib/env";
import {NextRequest} from "next/server";
import {execFile} from "node:child_process";
import {promisify} from "node:util";
import {databaseFor, databases, RequestError} from "../../../lib/databases";
import {checkOrigin, failure, json, readBody, workerManagement} from "../../../lib/management-http";
import {history, policy, savePolicy} from "../../../lib/management-state";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

export async function GET(req: NextRequest) {
  try {
    const query = req.nextUrl.searchParams;
    const view = query.get("view");
    if (view === "inventory") {
      const connections = databases().map(({id, name, type}) => ({id, name, type, configuration: "server-managed"}));
      return json({connections});
    }
    const db = databaseFor(query.get("database"));
    switch (view) {
      case "history": {
        const page = Number(query.get("page") || "1");
        if (!Number.isSafeInteger(page) || page < 1 || page > 100000) throw new RequestError(400, "Invalid page");
        return json(await history(db, page));
      }
      case "alerts": {
        const response = await workerManagement(db, "alerts");
        if (!response.ok) throw Error("Alerts unavailable");
        return json(await response.json());
      }
      case "storage": {
        if (!db.legacy || db.managementToken) {
          const response = await workerManagement(db, "storage");
          if (!response.ok) throw Error("Storage unavailable");
          return json(await response.json());
        }
        const remote = dbraftEnv("REMOTE");
        if (!remote || !/^[A-Za-z0-9_-]+:[A-Za-z0-9_/-]*$/.test(remote)) throw Error("Remote not configured");
        const {stdout} = await promisify(execFile)("rclone", ["about", remote.split(":")[0] + ":", "--json"], {timeout: 15000, maxBuffer: 65536});
        const {total, used, free} = JSON.parse(stdout);
        return json({total: total ?? null, used: used ?? null, free: free ?? null});
      }
      case "policy":
        return json(policy(db));
      default:
        throw new RequestError(400, "Unknown view");
    }
  } catch (error) {
    return failure(error, "Management data unavailable");
  }
}

export async function POST(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const db = databaseFor(req.nextUrl.searchParams.get("database"));
    const body = await readBody(req);
    if (body.action === "retention-policy") {
      savePolicy(db, body.days, body.minKeep);
      return json({saved: true, automaticDeletion: false});
    }
    if (body.action === "retention-dry-run") {
      const {days, minKeep} = policy(db);
      const response = await workerManagement(db, `retention?days=${days}&minKeep=${minKeep}`, "POST");
      if (!response.ok) throw Error("Dry run unavailable");
      return json(await response.json());
    }
    throw new RequestError(400, "Unknown action");
  } catch (error) {
    return failure(error, "Management operation unavailable");
  }
}
