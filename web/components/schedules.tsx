"use client";

import {FormEvent, useEffect, useState} from "react";
import {Card} from "./ui/card";
import {dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";
import type {Schedule, ScheduleRun} from "../lib/schedules";

type Timing = {expression: string; timezone: string};

function ScheduleForm({initial, label, busy, onSave}: {
  initial: Timing; label: string; busy: boolean; onSave: (timing: Timing) => void;
}) {
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    onSave({expression: String(data.get("expression")), timezone: String(data.get("timezone"))});
  }

  return <form className="flex flex-wrap items-end gap-3" onSubmit={submit}>
    <label className="grid gap-1">Expression
      <input className={field} name="expression" defaultValue={initial.expression} maxLength={200}
        placeholder="cron(0 9 * * ? *)" required disabled={busy}/>
    </label>
    <label className="grid gap-1">Time zone
      <input className={field} name="timezone" defaultValue={initial.timezone} maxLength={100} required disabled={busy}/>
    </label>
    <button className={primaryButton} disabled={busy}>{label}</button>
  </form>;
}

export function Schedules({database}: {database: string}) {
  const [items, setItems] = useState<Schedule[]>();
  const [selected, setSelected] = useState("");
  const [runs, setRuns] = useState<ScheduleRun[]>([]);
  const [runID, setRunID] = useState("");
  const [testKeys, setTestKeys] = useState<Record<string, string>>({});
  const [deleting, setDeleting] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const url = databaseURL("/api/schedules", database);
  const active = items?.find(item => item.id === selected);

  useEffect(() => {
    let current = true;
    dashboardRequest<{items: Schedule[]}>(url)
      .then(data => {if (current) setItems(data.items);})
      .catch(error => {if (current) setMessage(error.message);});
    return () => {current = false;};
  }, [url]);

  async function refreshRuns(id: string) {
    const data = await dashboardRequest<{items: ScheduleRun[]}>(databaseURL("/api/schedules", database, {runsFor: id}));
    setRuns(data.items);
  }

  async function refresh() {
    setBusy(true);
    setMessage("");
    try {
      setItems((await dashboardRequest<{items: Schedule[]}>(url)).items);
      if (active?.status === "paused") await refreshRuns(active.id);
    } catch (error) {
      setMessage((error as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function mutate(action: string, data: object = {}) {
    setBusy(true);
    setMessage("");
    let saved = false;
    try {
      const result = await dashboardRequest<{run?: {id: string; status: string; executionID: string}}>(url, {action, id: selected, ...data});
      saved = true;
      if (action === "run-once") {
        setTestKeys(keys => {
          const next = {...keys};
          delete next[selected];
          return next;
        });
      }
      setMessage(result.run ? `Test queued (${result.run.id}). Backup execution ID ${result.run.executionID}.` : "Schedule change accepted.");
      setDeleting("");
      setRunID("");
      setRuns([]);
      setItems((await dashboardRequest<{items: Schedule[]}>(url)).items);
      if (action === "run-once") await refreshRuns(selected);
    } catch (error) {
      setMessage(saved ? "Schedule change accepted. Refresh to load the latest state." : (error as Error).message);
      if (saved) setItems(undefined);
    } finally {
      setBusy(false);
    }
  }

  function runOnce() {
    const key = testKeys[selected] || crypto.randomUUID();
    setTestKeys(keys => ({...keys, [selected]: key}));
    void mutate("run-once", {idempotencyKey: key});
  }

  return <Card className="space-y-4">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="text-lg font-semibold">SendMQ schedules</h2>
      <button className={secondaryButton} onClick={refresh} disabled={busy}>Refresh schedules and tests</button>
    </div>
    {items ? <>
      <ScheduleForm initial={{expression: "", timezone: "Asia/Jakarta"}} label="Create paused schedule" busy={busy}
        onSave={timing => void mutate("create", timing)}/>
      {items.length ? <div className="grid max-w-xl gap-1">
        <label htmlFor="schedule-choice">Schedule</label>
        <select id="schedule-choice" className={field + " w-full min-w-0"} value={selected} disabled={busy} onChange={event => {
          setSelected(event.target.value);
          setRunID("");
          setRuns([]);
          setDeleting("");
          setMessage("");
        }}>
          <option value="">Select a schedule</option>
          {items.map(item => <option key={item.id} value={item.id}>
            {item.expression} · {item.timezone} · {item.status} · {item.sync_status} · {item.id}
          </option>)}
        </select>
      </div> : <p>No matching schedules.</p>}
      {active && active.status !== "canceled" && <div className="space-y-4 border-t border-slate-200 pt-4">
        <ScheduleForm key={JSON.stringify([active.id, active.expression, active.timezone])} initial={active}
          label="Save changes" busy={busy} onSave={timing => void mutate("update", timing)}/>
        {active.status === "paused" && <div className="space-y-3">
          <button className={secondaryButton} onClick={runOnce} disabled={busy}>Run one backup test</button>
          {runs.length > 0 && <ul className="space-y-1 break-all text-sm">
            {runs.map(run => <li key={run.id}>Delivery {run.status} · {run.id}<br/>Backup execution {run.executionID}</li>)}
          </ul>}
          <form className="flex flex-wrap items-end gap-3" onSubmit={event => {
            event.preventDefault();
            void mutate("resume", {successfulRunId: runID.trim()});
          }}>
            <label className="grid gap-1">Successful test run ID
              <input className={field} list="successful-tests" value={runID} onChange={event => setRunID(event.target.value)}
                maxLength={128} required disabled={busy}/>
            </label>
            <datalist id="successful-tests">
              {runs.filter(run => run.status === "succeeded").map(run => <option key={run.id} value={run.id}/>)}
            </datalist>
            <button className={primaryButton} disabled={busy || !runID.trim()}>Resume schedule</button>
          </form>
        </div>}
        <div className="flex flex-wrap gap-2">
          {active.status === "active" && <button className={secondaryButton} disabled={busy}
            onClick={() => void mutate("pause")}>Pause schedule</button>}
          {deleting === active.id ? <>
            <button className={secondaryButton} disabled={busy} onClick={() => void mutate("delete")}>Confirm delete schedule</button>
            <button className={secondaryButton} disabled={busy} onClick={() => setDeleting("")}>Cancel</button>
          </> : <button className={secondaryButton} disabled={busy} onClick={() => setDeleting(active.id)}>Delete schedule</button>}
        </div>
      </div>}
    </> : !message && <p>Loading schedules…</p>}
    <p className="break-words" role="status">{busy ? "SendMQ request in progress…" : message}</p>
  </Card>;
}
