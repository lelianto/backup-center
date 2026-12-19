"use client";

import {FormEvent, useEffect, useState} from "react";
import {Card} from "./ui/card";
import {dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";

type Settings = {
  enabled: boolean;
  configured: boolean;
  host?: string;
  maxAgeSeconds?: number;
  quotaWarningPercent?: number;
  quotaCriticalPercent?: number;
};

export function ConnectionAlerts({database}: {database: string}) {
  const url = databaseURL("/api/connections/notifications", database);
  const [settings, setSettings] = useState<Settings>();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let current = true;
    dashboardRequest<Settings>(url).then(value => {if (current) setSettings(value);}).catch(error => {
      if (current) {setFailed(true); setMessage(error.message);}
    });
    return () => {current = false;};
  }, [url]);

  async function update(payload: object, success: string) {
    setBusy(true);
    setFailed(false);
    setMessage("");
    try {
      const response = await dashboardRequest<Settings | {delivered: boolean}>(url, payload);
      if ("enabled" in response) setSettings(response);
      setMessage(success);
      return true;
    } catch (error) {
      setFailed(true);
      setMessage((error as Error).message);
      return false;
    } finally {
      setBusy(false);
    }
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const data = new FormData(form);
    const age = data.get("maxAge");
    const warn = data.get("quotaWarningPercent");
    const crit = data.get("quotaCriticalPercent");
    void update({
      action: "save",
      webhook: data.get("webhook"),
      bearer: data.get("bearer"),
      maxAgeSeconds: age ? Number(age) * 60 : undefined,
      quotaWarningPercent: warn ? Number(warn) : undefined,
      quotaCriticalPercent: crit ? Number(crit) : undefined,
    }, "Notification settings saved.").then(ok => {
      if (ok) form.reset();
    });
  }

  return <Card className="space-y-3">
    <h2 className="text-lg font-semibold">External backup alerts</h2>
    {settings?.configured && <p>
      Webhook connected to {settings.host}
      {settings.maxAgeSeconds ? ` · Backup age limit ${settings.maxAgeSeconds / 60} minutes` : ""}
      {` · Quota alerts ${settings.quotaWarningPercent ?? 80}% / ${settings.quotaCriticalPercent ?? 95}%`}
    </p>}
    {settings?.enabled ? <form className="dashboard-form grid gap-3" onSubmit={save}>
      <label className="grid gap-1">Webhook URL
        <input className={field} name="webhook" type="password" autoComplete="off" required disabled={busy}/>
      </label>
      <label className="grid gap-1">Webhook bearer token (optional)
        <input className={field} name="bearer" type="password" autoComplete="off" disabled={busy}/>
      </label>
      <label className="grid gap-1">Maximum scheduled backup age in minutes (optional)
        <input className={field} name="maxAge" type="number" min={1} max={525600} defaultValue={settings.maxAgeSeconds ? settings.maxAgeSeconds / 60 : ""} disabled={busy}/>
      </label>
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="grid gap-1">Storage quota warning % (optional)
          <input className={field} name="quotaWarningPercent" type="number" min={1} max={99} placeholder="80" defaultValue={settings.quotaWarningPercent ?? ""} disabled={busy}/>
        </label>
        <label className="grid gap-1">Storage quota critical % (optional)
          <input className={field} name="quotaCriticalPercent" type="number" min={2} max={100} placeholder="95" defaultValue={settings.quotaCriticalPercent ?? ""} disabled={busy}/>
        </label>
      </div>
      <div className="flex flex-wrap gap-2">
        <button className={primaryButton} disabled={busy}>Save webhook</button>
        {settings.configured && <>
          <button type="button" className={secondaryButton} disabled={busy} onClick={() => void update({action: "test"}, "Test notification delivered.")}>Send test notification</button>
          <button type="button" className={secondaryButton} disabled={busy} onClick={() => void update({action: "disable"}, "External alerts disabled.")}>Disable alerts</button>
        </>}
      </div>
    </form> : settings && <p className="notice">The deployment needs an approved HTTPS notification host.</p>}
    <div aria-live="polite">{(busy || message) && <p className={failed ? "notice notice-error" : "notice"}>{busy ? "Updating notifications…" : message}</p>}</div>
  </Card>;
}
