"use client";

import {FormEvent, useEffect, useState} from "react";
import {Card} from "./ui/card";
import {Picker} from "./ui/controls";
import {dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";
import {downloadLocalFile, type ManagedConnectionSummary} from "./connection-setup";

async function fileContents(value: FormDataEntryValue | null, limit: number) {
  if (!(value instanceof File) || !value.size) return "";
  if (value.size > limit) throw Error("The selected file exceeds the size limit.");
  return value.text();
}

function familyOf(provider: string) {
  if (provider === "mongo" || provider === "sqlite") return provider;
  if (provider === "mysql" || provider === "mariadb") return "mysql";
  return "postgres";
}

export function ConnectionTools({connection, connections}: {connection: ManagedConnectionSummary; connections: ManagedConnectionSummary[]}) {
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState("");
  const [failed, setFailed] = useState(false);
  const [backups, setBackups] = useState<string[]>([]);
  const [backup, setBackup] = useState("");
  const [target, setTarget] = useState("");
  const [iacFormat, setIacFormat] = useState("terraform");
  const [iacOutput, setIacOutput] = useState<{filename: string; content: string}>();
  const url = databaseURL("/api/connections/operations", connection.id);
  const targets = connections.filter(item => item.id !== connection.id && familyOf(item.provider) === familyOf(connection.provider));

  useEffect(() => {
    if (!connection.storage) return;
    let current = true;
    dashboardRequest<{items: string[]}>(databaseURL("/api/recovery", connection.id)).then(data => {
      if (current) setBackups(data.items);
    }).catch(() => {});
    return () => {current = false;};
  }, [connection.id, connection.storage]);

  async function action(label: string, operation: () => Promise<string>) {
    setBusy(label);
    setMessage("");
    setFailed(false);
    try {setMessage(await operation());}
    catch (error) {setFailed(true); setMessage((error as Error).message);}
    finally {setBusy("");}
  }

  async function download(payload: object, name: string) {
    const response = await fetch(url, {method: "POST", headers: {"Content-Type": "application/json", "x-backup-action": "manage"},
      body: JSON.stringify(payload)});
    if (!response.ok) throw Error((await response.json()).error || "Download failed.");
    const filename = response.headers.get("content-disposition")?.endsWith('filename="database-with-metadata.zip"') ?
      name.replace(/\.[^.]+$/, ".zip") : name;
    downloadLocalFile(await response.blob(), filename);
  }

  const extension = connection.provider === "mongo" ? ".archive" :
    connection.provider === "sqlite" ? ".db" :
    (connection.provider === "mysql" || connection.provider === "mariadb") ? ".sql" : ".dump";

  function recover(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = new FormData(form);
    const operation = (event.nativeEvent as SubmitEvent).submitter?.getAttribute("value") || "verify-manifest";
    void action("Working on the archive…", async () => {
      const manifestText = await fileContents(fields.get("manifest"), 65536);
      const manifest = manifestText ? JSON.parse(manifestText) : undefined;
      if (operation === "verify-manifest") {
        await dashboardRequest(url, {action: operation, manifest});
        return "Signed manifest and remote archive verified.";
      }
      const identity = await fileContents(fields.get("identity"), 8192);
      const selection = manifest ? {manifest} : {id: backup};
      if (operation === "download") {
        await download({action: operation, ...selection, identity}, connection.id + "-recovered" + extension);
        return "Recovered dump downloaded.";
      }
      await dashboardRequest(url, {action: "restore", ...selection, identity, target, confirmation: fields.get("confirmation")});
      form.reset();
      return "Database restore completed.";
    });
  }

  function importLocal(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const file = new FormData(event.currentTarget).get("dump");
    if (file instanceof File && file.size) {
      downloadLocalFile(file, "imported-" + file.name);
      setFailed(false);
      setMessage("Local copy downloaded. The dump stayed in your browser.");
    }
  }

  return <div className="dashboard-stack">
    <Card className="space-y-3">
      <h2 className="text-lg font-semibold">Backup tools</h2>
      <div className="flex flex-wrap gap-2">
        <button className={secondaryButton} disabled={!!busy || !connection.storage} onClick={() => void action("Checking configuration…", async () => {
          await dashboardRequest(url, {action: "check"});
          return "Database connectivity and encrypted backup configuration checks passed.";
        })}>Check configuration</button>
        <button className={primaryButton} disabled={!!busy} onClick={() => void action("Exporting database…", async () => {
          await download({action: "export"}, connection.id + extension);
          return "Database dump downloaded.";
        })}>Export database dump</button>
      </div>
      <form className="dashboard-form grid gap-2" onSubmit={importLocal}>
        <label className="grid gap-1">Import an existing dump as a local copy
          <input className={field} type="file" name="dump" required disabled={!!busy}/>
        </label>
        <button className={secondaryButton + " justify-self-start"} disabled={!!busy}>Save a local copy</button>
      </form>
    </Card>
    <Card className="space-y-3">
      <h2 className="text-lg font-semibold">Export IaC policy</h2>
      <div className="flex flex-wrap items-end gap-3">
        <div className="grid gap-1">
          <label htmlFor="iac-format">Format</label>
          <Picker id="iac-format" value={iacFormat} onChange={setIacFormat} placeholder="Select format" disabled={!!busy}
            options={[{value: "terraform", label: "Terraform"}, {value: "k8s", label: "Kubernetes CRD"}, {value: "github-actions", label: "GitHub Actions"}]}/>
        </div>
        <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => void action("Rendering IaC policy…", async () => {
          const result = await dashboardRequest<{filename: string; content: string}>("/api/tools", {
            action: "iac", database: connection.id, format: iacFormat,
          });
          setIacOutput(result);
          return `Rendered ${result.filename}.`;
        })}>Generate template</button>
        {iacOutput && <button type="button" className={primaryButton} disabled={!!busy}
          onClick={() => downloadLocalFile(new Blob([iacOutput.content], {type: "text/plain"}), iacOutput.filename)}>
          Download {iacOutput.filename}
        </button>}
      </div>
      {iacOutput && <pre className="notice overflow-x-auto text-xs">{iacOutput.content}</pre>}
    </Card>
    {connection.storage && <Card className="space-y-3">
      <h2 className="text-lg font-semibold">Restore and verify archives</h2>
      <form className="dashboard-form grid gap-3" onSubmit={recover}>
        {!!backups.length && <div className="grid gap-1">
          <label htmlFor="operations-backup">Recovery point</label>
          <Picker id="operations-backup" value={backup} onChange={setBackup} options={backups.map(value => ({value, label: value}))}
            placeholder="Select a backup" disabled={!!busy}/>
        </div>}
        <label className="grid gap-1">Signed manifest file (optional)
          <input className={field} name="manifest" type="file" accept=".json,application/json" disabled={!!busy}/>
        </label>
        <label className="grid gap-1">Age identity file for recovery
          <input className={field} name="identity" type="file" disabled={!!busy}/>
        </label>
        <div className="grid gap-1">
          <label htmlFor="restore-target">Empty restore database</label>
          <Picker id="restore-target" value={target} onChange={setTarget} options={targets.map(item => ({value: item.id, label: item.name + " · " + item.database}))}
            placeholder="Select a separate database" disabled={!!busy}/>
        </div>
        {target && <label className="grid gap-1">Type the destination database name
          <input className={field} name="confirmation" autoComplete="off" disabled={!!busy}/>
        </label>}
        <div className="flex flex-wrap gap-2">
          <button className={secondaryButton} value="verify-manifest" disabled={!!busy}>Verify local manifest</button>
          <button className={secondaryButton} value="download" disabled={!!busy}>Download recovered dump</button>
          <button className={primaryButton} value="restore" disabled={!!busy || !target}>Restore to database</button>
        </div>
      </form>
    </Card>}
    <div aria-live="polite">{(busy || message) && <p className={failed ? "notice notice-error" : "notice"}>{busy || message}</p>}</div>
  </div>;
}
