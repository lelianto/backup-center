import {workspaceRoute} from "../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {recordAudit} from "../../../lib/audit";
import {databaseFor} from "../../../lib/databases";
import {checkOrigin, failure, json, readBody} from "../../../lib/management-http";
import {scheduleRuns, schedules} from "../../../lib/schedules";
import {mutateSchedule} from "../../../lib/schedule-mutations";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  try {
    const query = req.nextUrl.searchParams;
    const db = databaseFor(query.get("database"));
    const id = query.get("runsFor");
    return json({items: id === null ? await schedules(db) : await scheduleRuns(db, id)});
  } catch (error) {
    return failure(error, "Scheduling unavailable");
  }
}

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const db = databaseFor(req.nextUrl.searchParams.get("database"));
    const body = await readBody(req);
    const result = await mutateSchedule(db, body);
    recordAudit(`schedule.${typeof body.action === "string" ? body.action : "update"}`, db.id, typeof body.id === "string" ? `id=${body.id}` : "");
    return json(result);
  } catch (error) {
    return failure(error, "Schedule outcome unknown. Refresh before retrying.", 502);
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
