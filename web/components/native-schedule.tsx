"use client";

import {useEffect, useRef, useState, type FormEvent} from "react";
import {Card} from "./ui/card";
import {Picker} from "./ui/controls";
import {dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";
import type {NativeSchedule} from "../lib/managed-connections";

type Status = {schedule: NativeSchedule | null; storageReady: boolean; workerReady: boolean;
  items: {ID: string; Status: string; Started: string}[]};

export function NativeScheduleSettings({database}: {database: string}) {
  const url = databaseURL("/api/connections/native-schedule", database);
  const [status, setStatus] = useState<Status>();
  const [kind, setKind] = useState("interval");
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [refreshError, setRefreshError] = useState("");
  const request = useRef({version: 0, saving: false});

  useEffect(() => {
    let current = true;
    let timer: ReturnType<typeof setTimeout>;
    async function refresh() {
      const version = request.current.version;
      try {
        if (request.current.saving) return;
        const next = await dashboardRequest<Status>(url);
        if (current && version === request.current.version) {
          setStatus(next);
          setRefreshError("");
        }
      } catch (err) {
        if (current && version === request.current.version) setRefreshError((err as Error).message);
      } finally {
        if (current) timer = setTimeout(refresh, 5000);
      }
    }
    void refresh();
    return () => {current = false; clearTimeout(timer);};
  }, [url]);

  const mode = dirty ? kind : status?.schedule?.kind ?? "interval";

  async function save(body: object) {
    request.current = {version: request.current.version + 1, saving: true};
    setBusy(true);
    setError("");
    try {
      setStatus(await dashboardRequest<Status>(url, body));
      setDirty(false);
      setRefreshError("");
    } catch (err) {
      setError((err as Error).message);
    } finally {
      request.current.saving = false;
      setBusy(false);
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    void save({kind: mode, expression: data.get("expression"), timezone: data.get("timezone")});
  }

  return <Card className="space-y-4">
    <h2 className="text-lg font-semibold">Worker schedule</h2>
    {!status && !refreshError && <p role="status" className="notice">Loading worker schedule…</p>}
    {status && !status.storageReady && <p className="notice">Set up encrypted backup storage in <a className="underline" href="#connections">Connections</a> first.</p>}
    {status?.storageReady && <>
      <p className="text-sm text-raft-muted" role="status">{status.schedule ?
        status.workerReady ? "Worker schedule active." : "Schedule saved. Waiting for the worker to start." : "Worker schedule off."}</p>
      <form className="dashboard-form flex flex-wrap items-end gap-3" onSubmit={submit}>
        <div className="grid gap-1">
          <label htmlFor="native-schedule-kind">Schedule type</label>
          <Picker id="native-schedule-kind" placeholder="Select a schedule type" value={mode} disabled={busy}
            options={[{value: "interval", label: "Interval"}, {value: "cron", label: "Cron"}]}
            onChange={value => {setKind(value); setDirty(true);}}/>
        </div>
        <label className="grid gap-1">{mode === "cron" ? "Worker cron expression" : "Backup interval"}
          <input key={`${mode}:${status.schedule?.expression || ""}`} className={field} name="expression" required disabled={busy} maxLength={200}
            defaultValue={mode === status.schedule?.kind ? status.schedule.expression : ""} placeholder={mode === "cron" ? "0 2 * * *" : "30m"}/>
        </label>
        {mode === "cron" && <label className="grid gap-1">Worker timezone
          <input key={status.schedule?.kind === "cron" ? status.schedule.timezone : "UTC"} className={field} name="timezone" required disabled={busy} maxLength={100}
            defaultValue={status.schedule?.kind === "cron" ? status.schedule.timezone : "UTC"} placeholder="Asia/Jakarta"/>
        </label>}
        <button className={primaryButton} disabled={busy}>Save worker schedule</button>
        {status.schedule && <button className={secondaryButton} disabled={busy} type="button" onClick={() => void save({kind: "off"})}>Turn off worker schedule</button>}
      </form>
      {status.items.length > 0 && <ul className="space-y-2 text-sm" aria-label="Recent worker backups">
        {status.items.map(item => <li key={item.ID} className="flex flex-wrap items-center gap-2">
          <span className="execution-status" data-status={item.Status}>{item.Status}</span>
          <code>{item.ID}</code><time dateTime={item.Started}>{new Date(item.Started).toLocaleString()}</time>
          {item.Status === "succeeded" && <a href="#recovery" className="underline">Recovery</a>}
        </li>)}
      </ul>}
    </>}
    {(error || refreshError) && <p role="alert" className="notice notice-error">{error || refreshError}</p>}
  </Card>;
}
