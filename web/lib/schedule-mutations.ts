import {Database, RequestError} from "./databases";
import {executionID, ownedSchedule, sendmq, successfulTrialExecution} from "./schedules";
import {workerExecution} from "./management-http";

function timing(body: Record<string, unknown>, create = false) {
  const {expression, timezone} = body;
  if (typeof expression !== "string" || expression.length > 200 || !expression.trim() ||
      (create && !/^(cron|rate)\([^)]+\)$/.test(expression.trim())) ||
      typeof timezone !== "string" || !timezone.trim() || timezone.length > 100) {
    throw new RequestError(400, "Invalid schedule expression or timezone");
  }
  try {
    new Intl.DateTimeFormat("en", {timeZone: timezone.trim()});
  } catch {
    throw new RequestError(400, "Invalid timezone");
  }
  return {expression: expression.trim(), timezone: timezone.trim()};
}

export async function mutateSchedule(db: Database, body: Record<string, unknown>) {
  if (body.action === "create") {
    if (!db.workerToken || !db.target) throw new RequestError(503, "Scheduling is not configured");
    await sendmq(db, "", "POST", {
      ...timing(body, true), schedule_type: "cron", url: db.target, method: "POST",
      status: "paused", headers: {Authorization: "Bearer " + db.workerToken},
    });
    return {accepted: true};
  }

  if (!["delete", "pause", "resume", "update", "run-once"].some(action => action === body.action)) {
    throw new RequestError(400, "Invalid schedule action");
  }
  const schedule = await ownedSchedule(db, body.id);
  if (schedule.status === "canceled") throw new RequestError(409, "Schedule is canceled");
  const path = "/" + schedule.id;
  switch (body.action) {
    case "delete":
      await sendmq(db, path, "DELETE");
      break;
    case "pause":
      await sendmq(db, path, "PATCH", {status: "paused"});
      break;
    case "resume": {
      const id = body.successfulRunId;
      if (typeof id !== "string" || !/^[A-Za-z0-9_-]{1,128}$/.test(id)) {
        throw new RequestError(400, "Successful test run required");
      }
      if (schedule.status !== "paused") throw new RequestError(409, "Schedule must be paused");
      const execution = await successfulTrialExecution(db, schedule.id, id);
      const response = await workerExecution(db, "GET", execution);
      if (response.status === 404) throw new RequestError(409, "Worker has not recorded this test backup");
      if (!response.ok) throw new RequestError(502, "Test backup status unavailable");
      const record = await response.json();
      if (record.ID !== execution || record.Status !== "succeeded") {
        throw new RequestError(409, "Test backup has not succeeded. Check execution history.");
      }
      // SendMQ validates this run against the pending schedule revision.
      await sendmq(db, path, "PATCH", {status: "active", successful_run_id: id});
      break;
    }
    case "update":
      await sendmq(db, path, "PATCH", timing(body));
      break;
    case "run-once": {
      const key = body.idempotencyKey;
      if (typeof key !== "string" || !/^[A-Za-z0-9_-]{1,128}$/.test(key)) {
        throw new RequestError(400, "Test idempotency key required");
      }
      if (schedule.status !== "paused") throw new RequestError(409, "Schedule must be paused");
      const run = await (await sendmq(db, path + "/run-once", "POST", {}, key)).json();
      if (typeof run.id !== "string" || typeof run.status !== "string" || typeof run.delivery_id !== "string" || !run.delivery_id) throw Error("Invalid response");
      return {accepted: true, run: {id: run.id, status: run.status, executionID: executionID(run.delivery_id)}};
    }
  }
  return {accepted: true};
}
