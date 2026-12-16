import {createHash} from "node:crypto";
import {Database, RequestError} from "./databases";

export type Schedule = {id: string; target_url: string; expression: string; timezone: string; status: string; sync_status: string};
type SendMQRun = {id: string; status: string; manual: boolean; test_target?: boolean; created_at: string; delivery_id: string};
export type ScheduleRun = {id: string; status: string; executionID: string; created_at: string};
const validID = (value: unknown): value is string => typeof value === "string" && /^[A-Za-z0-9_-]{1,128}$/.test(value);

export async function sendmq(db: Database, path: string, method = "GET", payload?: object, key?: string) {
  if (!db.sendmqKey || !db.target) throw new RequestError(503, "Scheduling is not configured");
  const headers: Record<string, string> = {Authorization: "Bearer " + db.sendmqKey};
  if (payload) headers["Content-Type"] = "application/json";
  if (key) headers["Idempotency-Key"] = key;
  const response = await fetch("https://sendmq.com/v1/schedules" + path, {
    method, headers, body: payload && JSON.stringify(payload), cache: "no-store",
    redirect: "error", signal: AbortSignal.timeout(15_000),
  });
  if (!response.ok) {
    if (response.status === 403) {
      const details = await response.json().catch(() => null);
      if (details?.error?.code === "INSUFFICIENT_SCOPE") {
        throw new RequestError(403, "The SendMQ API key requires schedules:read and schedules:write permissions.");
      }
    }
    if ([400, 402, 409, 429].includes(response.status)) {
      throw new RequestError(response.status, "SendMQ declined the schedule request. Check schedule state and workspace limits.");
    }
    throw new RequestError(502, "SendMQ request failed. Refresh before retrying.");
  }
  return response;
}

export async function schedules(db: Database): Promise<Schedule[]> {
  const data = await (await sendmq(db, "")).json();
  if (!Array.isArray(data.schedules)) throw Error("Invalid response");
  return data.schedules
    .filter((s: Schedule) => s && validID(s.id) && s.target_url === db.target)
    .map(({id, target_url, expression, timezone, status, sync_status}: Schedule) =>
      ({id, target_url, expression, timezone, status, sync_status}));
}

export async function ownedSchedule(db: Database, id: unknown): Promise<Schedule> {
  if (!validID(id)) throw new RequestError(400, "Invalid schedule ID");
  const schedule = (await schedules(db)).find(item => item.id === id);
  if (!schedule) throw new RequestError(404, "Unknown schedule");
  return schedule;
}

async function trialRuns(db: Database, scheduleID: string, cursor = "") {
  const query = new URLSearchParams({limit: "50"});
  if (cursor) query.set("before", cursor);
  const data = await (await sendmq(db, "/" + scheduleID + "/runs?" + query)).json();
  if (!Array.isArray(data.runs)) throw Error("Invalid response");
  const runs: SendMQRun[] = data.runs.filter((run: SendMQRun) => run && validID(run.id) && run.manual === true &&
    !run.test_target && typeof run.delivery_id === "string" && !!run.delivery_id);
  return {runs, cursor: typeof data.next_cursor === "string" ? data.next_cursor : ""};
}

export function executionID(deliveryID: string) {
  return "smq-" + createHash("sha256").update(deliveryID).digest("hex");
}

export async function scheduleRuns(db: Database, id: unknown): Promise<ScheduleRun[]> {
  const schedule = await ownedSchedule(db, id);
  const {runs} = await trialRuns(db, schedule.id);
  return runs.map(run => ({id: run.id, status: run.status, created_at: run.created_at, executionID: executionID(run.delivery_id)}));
}

export async function successfulTrialExecution(db: Database, scheduleID: string, runID: string) {
  let cursor = "";
  const seen = new Set<string>();
  do {
    const page = await trialRuns(db, scheduleID, cursor);
    const run = page.runs.find(run => run.id === runID);
    if (run?.status === "succeeded") return executionID(run.delivery_id);
    if (run) break;
    cursor = page.cursor;
    if (seen.has(cursor)) break;
    seen.add(cursor);
  } while (cursor && seen.size < 10);
  throw new RequestError(409, "Choose a recent successful trial against the saved schedule target");
}
