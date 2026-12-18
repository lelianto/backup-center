import {workspaceRoute} from "../../../lib/google-workspace-auth";
import {getWorkspaceAccount} from "../../../lib/account-store";
import {dbraftEnv} from "../../../lib/env";
import {NextRequest} from "next/server";
import {databaseFor, databases, RequestError} from "../../../lib/databases";
import {checkOrigin, failure, json, readBody, workerManagement} from "../../../lib/management-http";
import {history, maxHistoryPage, policy, savePolicy} from "../../../lib/management-state";
import {listAuditEventsAsync, recordAudit} from "../../../lib/audit";
import {workspaceHealthSummary} from "../../../lib/health-summary";
import {legacyStorageUsage, storageUsage} from "../../../lib/storage-usage";
import {currentWorkspace} from "../../../lib/workspace-context";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  try {
    const query = req.nextUrl.searchParams;
    const view = query.get("view");
    if (view === "inventory") {
      const connections = databases().map(db => ({id: db.id, name: db.name, type: db.type, configuration: "server-managed",
        executionReady: Boolean(db.workerToken && (!db.managed || db.managed.storage)),
        managementReady: Boolean(db.managementToken && (!db.managed || db.managed.storage)),
        scheduleReady: Boolean(db.sendmqKey && db.target && db.managementToken && (!db.managed || db.managed.storage))}));
      const workspaceId = currentWorkspace();
      const account = workspaceId ? await getWorkspaceAccount(workspaceId) : undefined;
      return json({
        connections,
        ...(account ? {account: {email: account.email, name: account.name, createdAt: account.createdAt, lastSeenAt: account.lastSeenAt, signInCount: account.signInCount}} : {}),
      });
    }
    if (view === "audit") {
      const limit = Number(query.get("limit") || "50");
      return json({items: await listAuditEventsAsync(limit)});
    }
    if (view === "health") {
      return json(await workspaceHealthSummary(query.get("database"), req.signal));
    }
    const db = databaseFor(query.get("database"));
    switch (view) {
      case "history": {
        const page = Number(query.get("page") || "1");
        if (!Number.isSafeInteger(page) || page < 1 || page > maxHistoryPage) throw new RequestError(400, "Invalid page");
        return json(await history(db, page));
      }
      case "alerts": {
        const response = await workerManagement(db, "alerts");
        if (!response.ok) throw Error("Alerts unavailable");
        return json(await response.json());
      }
      case "storage-destination":
      case "storage": {
        const destinationOnly = view === "storage-destination";
        if (db.managed && !db.managed.storage) return json(storageUsage(null, false));
        if (db.legacy && !db.managementToken) return json(await legacyStorageUsage(dbraftEnv("REMOTE"), req.signal, destinationOnly));
        try {
          const response = await workerManagement(db, destinationOnly ? "storage?view=destination" : "storage");
          if (response.ok) return json(storageUsage(await response.json(), true, db.managed?.storage));
        } catch {
          // Keep the configured destination visible when its usage cannot be read.
        }
        return json(storageUsage(null, true, db.managed?.storage));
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

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const db = databaseFor(req.nextUrl.searchParams.get("database"));
    const body = await readBody(req);
    if (body.action === "retention-policy") {
      savePolicy(db, body.days, body.minKeep);
      recordAudit("retention.policy", db.id, `days=${body.days} minKeep=${body.minKeep}`);
      return json({saved: true, automaticDeletion: false});
    }
    if (body.action === "retention-dry-run") {
      const {days, minKeep} = policy(db);
      const response = await workerManagement(db, `retention?days=${days}&minKeep=${minKeep}`, "POST");
      if (!response.ok) throw Error("Dry run unavailable");
      return json(await response.json());
    }
    if (body.action === "retention-delete") {
      if (body.confirm !== "DELETE" || !Array.isArray(body.ids) || body.ids.length < 1 || body.ids.length > 100 ||
          body.ids.some(id => typeof id !== "string" || !/^[A-Za-z0-9_-]{1,100}$/.test(id))) {
        throw new RequestError(400, "Select the backup IDs and type DELETE to confirm.");
      }
      const {days, minKeep} = policy(db);
      const response = await workerManagement(db, `retention/delete?days=${days}&minKeep=${minKeep}`, "POST", {ids: body.ids, confirm: body.confirm});
      const result = await response.json();
      if (response.ok) recordAudit("retention.delete", db.id, `count=${body.ids.length}`);
      return json(result, response.status);
    }
    throw new RequestError(400, "Unknown action");
  } catch (error) {
    return failure(error, "Management operation unavailable");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
