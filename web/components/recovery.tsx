"use client";

import {useState} from "react";
import {Card} from "./ui/card";
import {dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";

export function Recovery({database}: {database: string}) {
  const url = databaseURL("/api/recovery", database);
  const [items, setItems] = useState<string[]>();
  const [id, setID] = useState("");
  const [manifest, setManifest] = useState<object>();
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState("");

  async function load() {
    setBusy("Loading backup inventory…");
    setMessage("");
    setManifest(undefined);
    try {
      const data = await dashboardRequest<{items: string[]}>(url);
      setItems(data.items);
      if (!data.items.includes(id)) setID("");
    } catch (error) {
      setItems(undefined);
      setMessage((error as Error).message);
    } finally {
      setBusy("");
    }
  }

  async function verify() {
    setBusy("Verifying signed manifest and encrypted bytes…");
    setMessage("");
    setManifest(undefined);
    try {
      const data = await dashboardRequest<{manifest: object}>(url, {action: "verify", id});
      setManifest(data.manifest);
      setMessage("Backup verified.");
    } catch (error) {
      setMessage((error as Error).message);
    } finally {
      setBusy("");
    }
  }

  function download() {
    if (!manifest) return;
    const link = document.createElement("a");
    const href = URL.createObjectURL(new Blob([JSON.stringify(manifest, null, 2)], {type: "application/json"}));
    link.href = href;
    link.download = id + ".age.json";
    link.click();
    setTimeout(() => URL.revokeObjectURL(href), 1000);
  }

  return <Card className="space-y-3">
    <h2 className="text-lg font-semibold">Recovery</h2>
    <p className="text-sm text-raft-muted">Verify a backup and download its signed manifest for offline recovery with <code>restore-archive</code>.</p>
    <div className="flex flex-wrap items-end gap-3">
      <button className={secondaryButton} onClick={load} disabled={!!busy}>{items ? "Refresh backups" : "List backups"}</button>
      {items && (items.length ? <>
        <div className="grid min-w-0 max-w-full gap-1">
          <label htmlFor="recovery-backup">Backup ID</label>
          <select id="recovery-backup" className={field + " min-w-0"} value={id} disabled={!!busy} onChange={event => {
            setID(event.target.value);
            setManifest(undefined);
            setMessage("");
          }}>
            <option value="">Select a backup</option>
            {items.map(item => <option key={item} value={item}>{item}</option>)}
          </select>
        </div>
        <button className={primaryButton} disabled={!!busy || !id} onClick={verify}>Verify backup</button>
      </> : <p>No backup objects found.</p>)}
      {manifest && <button className={secondaryButton} onClick={download}>Download signed manifest</button>}
    </div>
    <p role="status">{busy || message}</p>
  </Card>;
}
