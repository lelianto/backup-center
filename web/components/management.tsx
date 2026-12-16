"use client";

import {FormEvent, useEffect, useState} from "react";
import {Card} from "./ui/card";
import {dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";
import type {Policy} from "../lib/management-state";

type Execution = {ID: string; Status: string; Started: string; Finished: string};
type History = {items: Execution[]; total: number; page: number};
type Quota = {total: number | null; used: number | null; free: number | null};
type BackupAlert = {id: string; kind: "failed" | "stalled"; since: string};
type Plan = {candidates: string[]; unverified: string[]; verifiedCount: number};
const size = (n: number | null) => n === null ? "Unavailable" : (n / 1e9).toFixed(2) + " GB";

export function Management({database}: {database: string}) {
  const url = databaseURL("/api/manage", database);
  const [alerts, setAlerts] = useState<BackupAlert[]>();
  const [alertsUnavailable, setAlertsUnavailable] = useState(false);
  const [quota, setQuota] = useState<Quota>();
  const [history, setHistory] = useState<History>();
  const [page, setPage] = useState(1);
  const [historyRefresh, setHistoryRefresh] = useState(0);
  const [historyError, setHistoryError] = useState("");
  const [policy, setPolicy] = useState<Policy>();
  const [days, setDays] = useState(30);
  const [keep, setKeep] = useState(2);
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState("");
  const [plan, setPlan] = useState<Plan>();

  useEffect(() => {
    let current = true;
    dashboardRequest<Quota>(url + "&view=storage").then(q => {if (current) setQuota(q);}).catch(() => {});
    dashboardRequest<Policy>(url + "&view=policy").then(p => {
      if (!current) return;
      setPolicy(p);
      setDays(p.days);
      setKeep(p.minKeep);
    }).catch(error => {if (current) setMessage(error.message);});
    return () => {current = false;};
  }, [url]);

  useEffect(() => {
    let current = true;
    setHistory(undefined);
    setHistoryError("");
    dashboardRequest<History>(url + "&view=history&page=" + page).then(result => {
      if (current) setHistory(result);
    }).catch(error => {if (current) setHistoryError(error.message);});
    return () => {current = false;};
  }, [page, historyRefresh, url]);

  useEffect(() => {
    let current = true;
    let timer: ReturnType<typeof setTimeout>;
    async function refresh() {
      try {
        const {items} = await dashboardRequest<{items: BackupAlert[]}>(url + "&view=alerts");
        if (current) {
          setAlerts(items);
          setAlertsUnavailable(false);
        }
      } catch {
        if (current) setAlertsUnavailable(true);
      } finally {
        if (current) timer = setTimeout(refresh, 30_000);
      }
    }
    void refresh();
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [url]);

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setBusy("Saving policy…");
    setMessage("");
    setPlan(undefined);
    try {
      await dashboardRequest(url, {action: "retention-policy", days, minKeep: keep});
      setPolicy({days, minKeep: keep, configured: true});
      setMessage("Policy saved.");
    } catch (error) {
      setMessage((error as Error).message);
    } finally {
      setBusy("");
    }
  }

  async function dryRun() {
    setBusy("Verifying encrypted backups…");
    setMessage("");
    setPlan(undefined);
    try {
      setPlan(await dashboardRequest<Plan>(url, {action: "retention-dry-run"}));
    } catch (error) {
      setMessage((error as Error).message);
    } finally {
      setBusy("");
    }
  }

  const dirty = policy?.days !== days || policy?.minKeep !== keep;
  return <section className="space-y-4">
    <Card className="space-y-2">
      <h2 className="text-lg font-semibold">Backup alerts</h2>
      <p role="status">{alertsUnavailable ? "Backup alerts unavailable." :
        alerts ? (alerts.length ? `${alerts.length} backup alerts` : "No recent backup alerts.") : "Loading backup alerts…"}</p>
      {alerts && alerts.length > 0 && <ul className="space-y-1 break-all text-sm">
        {alerts.map(alert => <li key={alert.id}>
          <strong>{alert.kind === "failed" ? "Failed" : "Stalled"}</strong> · {alert.id} · {alert.since}
        </li>)}
      </ul>}
    </Card>
    <Card>
      <h2 className="text-lg font-semibold">Storage quota</h2>
      <p>{quota ? `Used ${size(quota.used)} / ${size(quota.total)} · Free ${size(quota.free)}` : "Account quota unavailable"}</p>
    </Card>

    <Card className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-lg font-semibold">Execution history</h2>
        <button className={secondaryButton} onClick={() => setHistoryRefresh(value => value + 1)}>Refresh history</button>
      </div>
      {history ? <>
        {history.items.length > 0 && <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead><tr><th scope="col">ID</th><th scope="col">Status</th><th scope="col">Started</th></tr></thead>
            <tbody>{history.items.map(item => <tr key={item.ID}>
              <td className="break-all pr-3">{item.ID}</td><td className="pr-3">{item.Status}</td><td>{item.Started}</td>
            </tr>)}</tbody>
          </table>
        </div>}
        <div className="flex flex-wrap items-center gap-2">
          <p>{history.total} records</p>
          <button className={secondaryButton} disabled={page === 1} onClick={() => setPage(page - 1)}>Previous</button>
          <button className={secondaryButton} disabled={page * 20 >= history.total} onClick={() => setPage(page + 1)}>Next</button>
        </div>
      </> : <p role="status">{historyError || "Loading history…"}</p>}
    </Card>

    <Card className="space-y-3">
      <h2 className="text-lg font-semibold">Retention</h2>
      <form className="flex flex-wrap items-end gap-3" onSubmit={save}>
        <label className="grid gap-1">Days to keep
          <input className={field + " w-36"} type="number" min={1} max={3650} required
            value={days || ""} disabled={!!busy || !policy} onChange={event => setDays(Number(event.target.value))}/>
        </label>
        <label className="grid gap-1">Minimum verified copies
          <input className={field + " w-36"} type="number" min={2} max={1000} required
            value={keep || ""} disabled={!!busy || !policy} onChange={event => setKeep(Number(event.target.value))}/>
        </label>
        <button className={primaryButton} disabled={!!busy || !policy || (!dirty && policy.configured)}>Save policy</button>
        <button type="button" className={secondaryButton} disabled={!!busy || !policy || dirty} onClick={dryRun}>
          Run verified dry run
        </button>
      </form>
      <p role="status">{busy || message}</p>
      {plan && <div className="space-y-2 text-sm">
        <p>{plan.verifiedCount} verified · {plan.candidates.length} candidates · {plan.unverified.length} unverified</p>
        {plan.candidates.length > 0 && <div>
          <h3 className="font-semibold">Candidates</h3>
          <ul>{plan.candidates.map(id => <li className="break-all" key={id}>{id}</li>)}</ul>
        </div>}
        {plan.unverified.length > 0 && <div>
          <h3 className="font-semibold">Unverified backups kept</h3>
          <ul>{plan.unverified.map(id => <li className="break-all" key={id}>{id}</li>)}</ul>
        </div>}
      </div>}
    </Card>
  </section>;
}
