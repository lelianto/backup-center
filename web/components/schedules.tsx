"use client";

import {FormEvent, useEffect, useRef, useState} from "react";
import {RefreshCw} from "lucide-react";
import {toast} from "sonner";
import {Modal, Picker} from "./ui/controls";
import {Card} from "./ui/card";
import {dangerButton, dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";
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

  return <form className="dashboard-form flex flex-wrap items-end gap-3" onSubmit={submit}>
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
  const [workerCheck, setWorkerCheck] = useState<{trial: ScheduleRun; status: string}>();
  const [testKeys, setTestKeys] = useState<Record<string, string>>({});
  const [deleting, setDeleting] = useState("");
  const deleteButton = useRef<HTMLButtonElement>(null);
  const refreshButton = useRef<HTMLButtonElement>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const url = databaseURL("/api/schedules", database);
  const active = items?.find(item => item.id === selected);
  const trial = runs.find(run => run.id === runID.trim());
  const workerStatus = trial && workerCheck?.trial === trial ? workerCheck.status : undefined;

  useEffect(() => {
    if (!trial || trial.status !== "succeeded") return;
    let current = true;
    const execution = databaseURL("/api/backup", database, {id: trial.executionID});
    dashboardRequest<{ID: string; Status: string}>(execution).then(record => {
      if (current) setWorkerCheck({trial, status: record.ID === trial.executionID ? record.Status : "unavailable"});
    }).catch(() => {
      if (current) setWorkerCheck({trial, status: "unavailable"});
    });
    return () => {current = false;};
  }, [database, trial]);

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
      toast.success(result.run ? "Backup test queued" : action === "delete" ? "Schedule deleted" : "Schedule updated");
      if (result.run) setMessage(`Test queued (${result.run.id}). Backup execution ID ${result.run.executionID}.`);
      setDeleting("");
      if (action === "delete") {
        setSelected("");
        requestAnimationFrame(() => refreshButton.current?.focus());
      }
      setRunID("");
      setRuns([]);
      setItems((await dashboardRequest<{items: Schedule[]}>(url)).items);
      if (action === "run-once") await refreshRuns(selected);
    } catch (error) {
      setMessage(saved ? "Schedule change accepted. Refresh to load the latest state." : (error as Error).message);
      if (!saved) toast.error("Schedule change failed");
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

  return <Card className="space-y-5">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 className="text-lg font-semibold">SendMQ schedules</h2>
      <button ref={refreshButton} className={secondaryButton} onClick={refresh} disabled={busy} aria-label="Refresh schedules"><RefreshCw size={15} aria-hidden="true"/>Refresh</button>
    </div>
    {items ? <>
      <ScheduleForm initial={{expression: "", timezone: "Asia/Jakarta"}} label="Create paused schedule" busy={busy}
        onSave={timing => void mutate("create", timing)}/>
      {items.length ? <div className="grid max-w-xl gap-1">
        <label htmlFor="schedule-choice">Schedule</label>
        <Picker id="schedule-choice" value={selected} disabled={busy} placeholder="Select a schedule" onChange={value => {
          setSelected(value);
          setRunID("");
          setRuns([]);
          setDeleting("");
          setMessage("");
        }} options={items.map(item => ({
          value: item.id, label: [item.expression, item.timezone, item.status, item.sync_status, item.id].join(" · "),
        }))}/>
      </div> : <p className="notice">No matching schedules.</p>}
      {active && active.status !== "canceled" && <div className="space-y-4 border-t border-raft-line pt-4">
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
              <input className={field} value={runID} onChange={event => setRunID(event.target.value)}
                maxLength={128} required disabled={busy}/>
            </label>
            {runs.some(run => run.status === "succeeded") && <div className="grid max-w-xs gap-1">
              <label htmlFor="successful-tests">Recent successful tests</label>
              <Picker id="successful-tests" value={runs.some(run => run.status === "succeeded" && run.id === runID) ? runID : ""}
                onChange={setRunID} options={runs.filter(run => run.status === "succeeded").map(run => ({value: run.id, label: run.id}))}
                placeholder="Choose a test" disabled={busy}/>
            </div>}
            <button className={primaryButton} disabled={busy || !runID.trim() || (!!trial && workerStatus !== "succeeded")}>
              Resume schedule
            </button>
          </form>
          {trial && <p role="status" className="text-sm text-raft-muted">
            {trial.status !== "succeeded" ? `SendMQ delivery status is ${trial.status}.` :
              workerStatus === "succeeded" ? "Worker backup succeeded." :
              workerStatus === "running" ? "Worker backup is still running." :
              workerStatus === "failed" ? "Worker backup failed." :
              workerStatus ? "Worker backup status is unavailable. Refresh to check again." :
              "Checking worker backup status…"}
          </p>}
        </div>}
        <div className="flex flex-wrap gap-2">
          {active.status === "active" && <button className={secondaryButton} disabled={busy}
            onClick={() => void mutate("pause")}>Pause schedule</button>}
          <button ref={deleteButton} className={secondaryButton + " text-raft-danger"} disabled={busy}
            onClick={() => setDeleting(active.id)}>Delete schedule</button>
          <Modal open={deleting === active.id} onOpenChange={open => {
            if (!open && !busy) {
              setDeleting("");
              requestAnimationFrame(() => deleteButton.current?.focus());
            }
          }} title="Delete schedule?" description="Future backups from this schedule will stop.">
            <div aria-live="polite">{message && <p className="notice notice-error mb-4">{message}</p>}</div>
            <div className="flex flex-wrap justify-end gap-2.5">
              <button autoFocus className={secondaryButton} disabled={busy} onClick={() => {
                setDeleting("");
                requestAnimationFrame(() => deleteButton.current?.focus());
              }}>Cancel</button>
              <button className={dangerButton} disabled={busy} onClick={() => void mutate("delete")}>
                {busy ? "Deleting…" : "Delete schedule"}
              </button>
            </div>
          </Modal>
        </div>
      </div>}
    </> : !message && <p>Loading schedules…</p>}
    <div aria-live="polite">{(busy || message) && <p className="notice break-words">{busy ? "SendMQ request in progress…" : message}</p>}</div>
  </Card>;
}
