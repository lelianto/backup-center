"use client";

import {useEffect, useState} from "react";
import Image from "next/image";
import {Card} from "../components/ui/card";
import {Management} from "../components/management";
import {Recovery} from "../components/recovery";
import {Schedules} from "../components/schedules";
import {dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";

type DatabaseOption = {id: string; name: string; type: string};

function BackupExecution({database}: {database: string}) {
  const [id, setID] = useState("");
  const [result, setResult] = useState("");
  const [busy, setBusy] = useState(false);

  async function action(method: string) {
    setBusy(true);
    try {
      const response = await fetch(databaseURL("/api/backup", database, {id}), {method, headers: {"x-backup-action": "run"}});
      setResult(await response.text());
    } catch {
      setResult("Request failed. Check the execution status before retrying.");
    } finally {
      setBusy(false);
    }
  }

  const valid = /^[a-zA-Z0-9_-]{1,100}$/.test(id);
  return <Card className="space-y-3">
    <h2 className="text-lg font-semibold">Backup execution</h2>
    <label className="grid max-w-xl gap-1">Execution ID
      <input className={field} disabled={busy} value={id} onChange={event => setID(event.target.value)} placeholder="project-20261214"/>
    </label>
    <div className="flex flex-wrap gap-2">
      <button disabled={busy || !valid || /^smq-[a-f0-9]{64}$/.test(id)} onClick={() => action("POST")} className={primaryButton}>Run backup</button>
      <button disabled={busy || !valid} onClick={() => action("GET")} className={secondaryButton}>Check execution</button>
    </div>
    <pre aria-live="polite" className="whitespace-pre-wrap break-all rounded-md bg-raft-code p-3 text-sm">
      {busy ? "Request in progress…" : result || "Use the same execution ID when checking a backup."}
    </pre>
  </Card>;
}

export default function Page() {
  const [connections, setConnections] = useState<DatabaseOption[]>([]);
  const [database, setDatabase] = useState("");
  const [status, setStatus] = useState("Loading database inventory…");

  useEffect(() => {
    let current = true;
    dashboardRequest<{connections: DatabaseOption[]}>("/api/manage?view=inventory").then(data => {
      if (!current) return;
      setConnections(data.connections);
      if (data.connections.length === 1) setDatabase(data.connections[0].id);
      setStatus(data.connections.length ? "" : "No databases configured.");
    }).catch(error => {if (current) setStatus(error.message);});
    return () => {current = false;};
  }, []);

  return <main className="mx-auto max-w-6xl space-y-6 p-6 md:p-10">
    <header className="space-y-4">
      <h1>
        <picture>
          <source media="(prefers-color-scheme: dark)" srcSet="/brand/dbraft-logo-dark.svg" />
          <Image alt="DBRaft" src="/brand/dbraft-logo.svg" width={206} height={64} unoptimized />
        </picture>
      </h1>
      {connections.length > 0 && <div className="grid max-w-xl gap-1 font-medium">
        <label htmlFor="database-choice">Database</label>
        <select id="database-choice" className={field + " w-full min-w-0"} value={database} onChange={event => setDatabase(event.target.value)}>
          <option value="" disabled>Select a database</option>
          {connections.map(item => <option key={item.id} value={item.id}>{item.name} · {item.type}</option>)}
        </select>
      </div>}
      {status && <p role="status">{status}</p>}
    </header>
    {database && <div key={database} className="space-y-6">
      <Management database={database}/>
      <Schedules database={database}/>
      <BackupExecution database={database}/>
      <Recovery database={database}/>
    </div>}
  </main>;
}
