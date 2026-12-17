import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {execFile} from "node:child_process";
import {promisify} from "node:util";
import {NextRequest} from "next/server";
import {getManagedConnection, updateManagedConnection, type ManagedConnection, type NativeSchedule} from "../../../../lib/managed-connections";
import {checkOrigin, failure, json, readBody} from "../../../../lib/management-http";
import {serverToolEnv} from "../../../../lib/managed-tools";
import {changeManagedWorker, dbraftBinary, managedWorkerOrigin} from "../../../../lib/managed-worker";
import {recordAudit} from "../../../../lib/audit";
import {RequestError} from "../../../../lib/request-error";

const exec = promisify(execFile);
export const runtime = "nodejs";
export const dynamic = "force-dynamic";

function connectionFor(req: NextRequest) {
  return getManagedConnection(req.nextUrl.searchParams.get("database") || "");
}

async function status(connection: ManagedConnection) {
  const result = {schedule: connection.nativeSchedule ?? null, storageReady: !!connection.storage, workerReady: false,
    items: [] as {ID: string; Status: string; Started: string; Trigger?: string}[]};
  if (!connection.storage) return result;
  try {
    const origin = await managedWorkerOrigin(connection);
    const history = await fetch(origin + "/manage/history", {headers: {Authorization: "Bearer " + connection.managementToken},
      redirect: "error", cache: "no-store", signal: AbortSignal.timeout(5_000)});
    if (history.ok) {
      result.items = (await history.json() as typeof result.items)
        .filter(item => item.Trigger === "local_schedule")
        .sort((a, b) => Date.parse(b.Started) - Date.parse(a.Started)).slice(0, 6);
      result.workerReady = true;
    } else await history.body?.cancel();
  } catch {
    // The supervisor retries a worker with a saved schedule.
  }
  return result;
}

async function parseSchedule(body: Record<string, unknown>, signal: AbortSignal): Promise<NativeSchedule | undefined> {
  if (body.kind === "off") return;
  const {kind, expression} = body;
  if ((kind !== "cron" && kind !== "interval") || typeof expression !== "string" ||
      !expression.trim() || expression.length > 200 || /[\p{Cc}]/u.test(expression)) {
    throw new RequestError(400, "Enter a cron expression or an interval.");
  }
  const value = expression.trim();
  const timezone = typeof body.timezone === "string" ? body.timezone.trim() : "";
  if (kind === "cron" && (!timezone || !/^[A-Za-z0-9_+/-]{1,100}$/.test(timezone))) {
    throw new RequestError(400, "Enter an IANA timezone for cron, such as Asia/Jakarta.");
  }
  const args = ["check-schedule", "-" + kind, value];
  if (kind === "cron") args.push("-timezone", timezone);
  try {
    await exec(dbraftBinary(), args, {env: serverToolEnv(), signal, timeout: 5000, maxBuffer: 8192});
  } catch (error) {
    if ((error as {code?: unknown}).code !== 1) throw new RequestError(503, "Schedule validation is unavailable on this host.");
    throw new RequestError(400, kind === "cron" ? "Enter a valid cron expression and IANA timezone." : "Enter a Go duration of at least 1s, such as 30m.");
  }
  return kind === "cron" ? {kind, expression: value, timezone} : {kind, expression: value};
}

async function getWorkspace(req: NextRequest) {
  try {
    return json(await status(connectionFor(req)));
  } catch (error) {
    return failure(error, "Native scheduling is unavailable.");
  }
}

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const connection = connectionFor(req);
    const schedule = await parseSchedule(await readBody(req), req.signal);
    if (schedule && !connection.storage) throw new RequestError(409, "Set up a backup destination before enabling a schedule.");
    if (JSON.stringify(schedule) === JSON.stringify(connection.nativeSchedule)) return json(await status(connection));
    const saved = await changeManagedWorker(connection, () => updateManagedConnection(connection, {nativeSchedule: schedule}));
    recordAudit("schedule.update", connection.id, schedule ? `${schedule.kind}:${schedule.expression}` : "off");
    return json(await status(saved));
  } catch (error) {
    return failure(error, "Native schedule settings could not be saved.");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
