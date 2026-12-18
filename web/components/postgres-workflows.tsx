"use client";

import {useCallback, useEffect, useState, type FormEvent} from "react";
import {ArrowRightLeft, DatabaseBackup, RefreshCw} from "lucide-react";
import {Card} from "./ui/card";
import {Modal, Picker} from "./ui/controls";
import {DashboardEmptyState} from "./dashboard-empty-state";
import {databaseProviders, isPostgresProvider, SupportedDatabases} from "./connection-directory";
import {dashboardRequest, dangerButton, field, primaryButton, secondaryButton} from "../lib/dashboard-client";

type Kind = "backup" | "migration";
type Connection = {id: string; name: string; provider: string; storageReady: boolean; metadata?: {ready: boolean; project?: string}};
type Run = {
  id: string; kind: Kind; source: {id: string; name: string}; target?: {name: string}; scratch?: {name: string};
  started: string; state: "running" | "succeeded" | "failed"; stage: string; steps: string[];
  action: string; reconciled?: boolean; active?: "source" | "target"; canResume: boolean;
  message?: string; backupID?: string; serviceFile?: string;
};
const endpoint = "/api/workflows";
const labels: Record<string, string> = {
  prepare: "Prepare saved connections",
  export: "Export database",
  upload: "Upload encrypted archive",
  verify: "Verify archive and publish signed manifest",
  "verify-source": "Verify source archive",
  mask: "Stage and mask data in scratch",
  restore: "Restore masked archive into target",
  reconcile: "Reconcile and commit",
  "check-route": "Check checkpoint and database state",
  "switch-route": "Update libpq service file",
};
const backupModes = [
  {value: "full", label: "Full"},
  {value: "selective", label: "Selective"},
  {value: "schema-only", label: "Schema only"},
  {value: "data-only", label: "Data only"},
];

export function PostgresWorkflows({kind, database, onDatabaseChange}: {
  kind: Kind; database: string; onDatabaseChange: (value: string) => void;
}) {
  const [inventory, setInventory] = useState<{connections: Connection[]; runs: Run[]}>();
  const [selectedProvider, setSelectedProvider] = useState<string>();
  const [runID, setRunID] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [target, setTarget] = useState("");
  const [scratch, setScratch] = useState("");
  const [mode, setMode] = useState("full");
  const [selector, setSelector] = useState("table");
  const [confirmation, setConfirmation] = useState<"cutover" | "rollback">();
  const [confirmationText, setConfirmationText] = useState("");
  const [quiesced, setQuiesced] = useState(false);
  const [preflight, setPreflight] = useState<{source: string; target: string; report: Record<string, unknown>}>();

  const load = useCallback(async () => {
    try {
      const result = await dashboardRequest<{connections: Connection[]; runs: Run[]}>(endpoint);
      setInventory(result);
    } catch (err) {
      setError((err as Error).message);
    }
  }, []);
  useEffect(() => {
    void load();
    const poller = setInterval(() => void load(), 2000);
    return () => clearInterval(poller);
  }, [load]);

  const connections = inventory?.connections.filter(item => kind === "backup" || isPostgresProvider(item.provider)) ?? [];
  const backup = kind === "backup";
  const provider = selectedProvider ?? connections.find(item => item.id === database)?.provider ??
    databaseProviders.find(item => connections.some(connection => connection.provider === item.value))?.value ?? "neon";
  const providerName = databaseProviders.find(item => item.value === provider)?.label ?? provider;
  const providerConnections = connections.filter(item => item.provider === provider);
  const source = providerConnections.find(item => item.id === database);
  const runs = inventory?.runs.filter(run => run.kind === kind && providerConnections.some(item => item.id === run.source.id)) ?? [];
  const run = runs.find(item => item.id === runID) ?? runs[0];
  const options = connections.map(item => ({value: item.id, label: item.name + " · " +
    (databaseProviders.find(entry => entry.value === item.provider)?.label ?? item.provider)}));
  const sourceOptions = options.filter(option => providerConnections.some(item => item.id === option.value));
  const targetAvailable = target && options.some(option => option.value === target && target !== database);
  const scratchAvailable = scratch && options.some(option => option.value === scratch && scratch !== database && scratch !== target);

  function chooseProvider(value: string) {
    if (value === provider) return;
    setSelectedProvider(value);
    const matching = connections.filter(item => item.provider === value);
    onDatabaseChange(matching.length === 1 ? matching[0].id : "");
    setTarget("");
    setScratch("");
    setRunID("");
    setMode("full");
    setSelector("table");
    setError("");
  }

  async function submit(body: object) {
    setBusy(true);
    setError("");
    try {
      const next = await dashboardRequest<Run>(endpoint, body);
      setRunID(next.id);
      setInventory(current => current && {...current, runs: [next, ...current.runs.filter(item => item.id !== next.id)]});
      setConfirmation(undefined);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setBusy(false);
    }
  }

  async function start(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!source) return;
    const form = new FormData(event.currentTarget);
    if (backup) {
      const dumpMode = isPostgresProvider(source.provider) ? mode : "full";
      const objects = dumpMode === "full" ? [] :
        String(form.get("objects") ?? "").split(",").map(value => value.trim()).filter(Boolean);
      await submit({kind, source: source.id, mode: dumpMode, selector, objects,
        dependencies: form.has("dependencies"), metadata: form.has("metadata")});
      return;
    }
    const file = form.get("policy");
    if (!(file instanceof File) || !file.size || file.size > 65536) {
      setError("Choose a JSON masking policy file of at most 64 KB.");
      return;
    }
    let policy: unknown;
    try { policy = JSON.parse(await file.text()); }
    catch { setError("The masking policy must be valid JSON."); return; }
    await submit({kind, source: source.id, target, scratch, policy});
  }

  function confirm(action: "cutover" | "rollback") {
    if (!run) return;
    setRunID(run.id);
    setConfirmationText("");
    setQuiesced(false);
    setConfirmation(action);
  }

  return <div className="grid gap-5 xl:grid-cols-2">
    {inventory && <div className="xl:col-span-2"><SupportedDatabases connections={connections} enabled={!busy}
      onConnect={chooseProvider} workflow={kind} selected={provider}/></div>}
    {!inventory && !error && <p className="notice" role="status">Loading saved connections and runs…</p>}
    {inventory && !providerConnections.length && <Card className="xl:col-span-2">
      <DashboardEmptyState title={`No saved ${providerName} connections`}
        description={backup ? "Save a connection and set up its encrypted backup destination." : "Save a source connection. The target and scratch may use other PostgreSQL providers."}>
        <a className={primaryButton} href="#connections">Open Connections</a>
      </DashboardEmptyState>
    </Card>}
    {!!providerConnections.length && <Card className="space-y-4">
      <h2 className="text-lg font-semibold">{providerName} {backup ? "backup" : "migration"}</h2>
      <form key={`${provider}:${database}`} className="dashboard-form grid gap-4" onSubmit={start}>
        <div className="grid gap-1.5">
          <label htmlFor="workflow-source">Source connection</label>
          <Picker id="workflow-source" value={source?.id ?? ""} placeholder="Select a saved connection"
            options={sourceOptions} onChange={value => {onDatabaseChange(value); setTarget(""); setScratch("");}}/>
        </div>
        {backup && source && !source.storageReady &&
          <p className="notice">Set up a destination for this connection in <a className="underline" href="#connections">Connections</a>.</p>}
        {backup && source?.metadata && <div className="grid gap-1.5">
          <label className="flex items-center gap-2"><input type="checkbox" name="metadata" disabled={!source.metadata.ready}/>
            Include provider metadata</label>
          <p className="text-sm text-raft-muted">{source.metadata.ready ?
            (source.metadata.project ? `Inventory for ${source.metadata.project} is stored in the encrypted backup.` :
              "Database inventory is stored in the encrypted backup.") : "Provider inventory requires API credentials configured on the DBRaft host."}</p>
        </div>}
        {backup && source && isPostgresProvider(source.provider) && <>
          <div className="grid gap-1.5">
            <label htmlFor="workflow-mode">Dump mode</label>
            <Picker id="workflow-mode" value={mode} placeholder="Select a dump mode" options={backupModes} onChange={setMode}/>
          </div>
          {mode !== "full" && <>
            <div className="grid gap-1.5">
              <label htmlFor="workflow-selector">Object type</label>
              <Picker id="workflow-selector" value={selector} onChange={setSelector} placeholder="Select an object type"
                options={[{value: "table", label: "Tables"}, {value: "schema", label: "Schemas"}]}/>
            </div>
            <label className="grid gap-1.5">{selector === "table" ? "Tables" : "Schemas"} (comma-separated)
              <input className={field} name="objects" placeholder={selector === "table" ? "public.orders, public.customers" : "public, reporting"}
                maxLength={4096} required={mode === "selective"}/>
            </label>
            <label className="flex items-center gap-2"><input name="dependencies" type="checkbox"/>Include catalog dependencies</label>
          </>}
        </>}
        {!backup && <>
          <div className="grid gap-1.5">
            <label htmlFor="workflow-target">Target connection</label>
            <Picker id="workflow-target" value={targetAvailable ? target : ""} onChange={value => {setTarget(value); if (scratch === value) setScratch("");}}
              options={options.filter(item => item.value !== database)} placeholder="Select an existing, empty database"/>
          </div>
          <div className="grid gap-1.5">
            <label htmlFor="workflow-scratch">Scratch connection</label>
            <Picker id="workflow-scratch" value={scratchAvailable ? scratch : ""} onChange={setScratch}
              options={options.filter(item => item.value !== database && item.value !== target)} placeholder="Select an isolated maintenance database"/>
            <p className="text-sm text-raft-muted">Scratch temporarily holds unmasked data. Use an isolated server and a role with CREATEDB.</p>
          </div>
          <label className="grid gap-1.5">Masking policy
            <input className={field} name="policy" type="file" accept=".json,application/json" required/>
          </label>
        </>}
        <div className="flex flex-wrap gap-2">
          <button type="submit" className={primaryButton}
            disabled={busy || !source || (backup ? !source.storageReady : !targetAvailable || !scratchAvailable)}>
            {backup ? <DatabaseBackup size={16} aria-hidden="true"/> : <ArrowRightLeft size={16} aria-hidden="true"/>}
            {backup ? "Run backup" : "Start migration"}
          </button>
          {!backup && source && targetAvailable && <button type="button" className={secondaryButton} disabled={busy} onClick={async () => {
            setBusy(true);
            setError("");
            setPreflight(undefined);
            try {
              const result = await dashboardRequest<{source: string; target: string; report: Record<string, unknown>}>("/api/tools", {
                action: "migrate-check", source: source.id, target,
              });
              setPreflight(result);
            } catch (err) {
              setError((err as Error).message);
            } finally {
              setBusy(false);
            }
          }}>Run compatibility check</button>}
        </div>
        {!backup && preflight && <div className="notice space-y-1">
          <p className="font-semibold">Migration preflight ({preflight.source} → {preflight.target})</p>
          <pre className="overflow-x-auto text-xs">{JSON.stringify(preflight.report, null, 2)}</pre>
        </div>}
      </form>
    </Card>}
    {(run || !!providerConnections.length) && <Card className="space-y-4">
      <div className="flex items-start justify-between gap-3">
        <h2 className="text-lg font-semibold">Run status</h2>
        <button className={secondaryButton} onClick={load}><RefreshCw size={15} aria-hidden="true"/>Refresh</button>
      </div>
      {!run && <DashboardEmptyState title={backup ? "No backup runs yet" : "No migration runs yet"}
        description="Start a run to monitor its progress here."/>}
      {run && <>
        <div className="grid gap-1.5">
          <label htmlFor="workflow-run">Recent runs</label>
          <Picker id="workflow-run" value={run.id} onChange={setRunID} placeholder="Select a run"
            options={runs.map(item => ({value: item.id, label: item.source.name + " · " + new Date(item.started).toLocaleString()}))}/>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <span className="execution-status" data-status={run.state}>{run.state}</span>
          <span className="text-sm">{run.source.name}{run.target && " → " + run.target.name}</span>
        </div>
        <ol className="workflow-stage-list" aria-label="Workflow stages">
          {run.steps.map((step, index) => {
            const current = run.steps.indexOf(run.stage);
            const state = run.state === "succeeded" || index < current ? "succeeded" : index === current ? run.state : "pending";
            return <li key={step} aria-current={index === current && run.state === "running" ? "step" : undefined}>
              <span>{labels[step]}</span><span className="execution-status" data-status={state}>{state}</span>
            </li>;
          })}
        </ol>
        {run.message && <p className={run.state === "failed" ? "notice notice-error" : "notice"} role="status">{run.message}</p>}
        {run.backupID && <div className="notice flex flex-wrap items-center justify-between gap-2">
          <span className="break-all">Verified backup <code>{run.backupID}</code></span>
          <a className={secondaryButton} href="#recovery" onClick={() => onDatabaseChange(run.source.id)}>Open Recovery</a>
        </div>}
        {run.canResume && <button className={secondaryButton} disabled={busy}
          onClick={() => void submit({id: run.id, action: "resume"})}>Resume checkpoint</button>}
        {run.reconciled && <>
          <p className="notice">Target committed and reconciled. {run.active && "Active libpq route: " + run.active + "."}</p>
          {run.serviceFile && <p className="break-all text-sm text-raft-muted">Set <code>PGSERVICEFILE</code> to <code>{run.serviceFile}</code> and <code>PGSERVICE=dbraft</code> on clients that can read the service file and its referenced files. Reconnect after switching.</p>}
          <div className="flex flex-wrap gap-2">
            {!run.active && <button className={secondaryButton} disabled={busy || run.state === "running"}
              onClick={() => void submit({id: run.id, action: "initialize"})}>Initialize route</button>}
            {run.active === "source" && <button className={primaryButton} disabled={busy || run.state === "running"}
              onClick={() => confirm("cutover")}>Cut over to target</button>}
            {run.active === "target" && <button className={dangerButton} disabled={busy || run.state === "running"}
              onClick={() => confirm("rollback")}>Roll back to source</button>}
          </div>
        </>}
      </>}
    </Card>}
    {error && <p className="notice notice-error xl:col-span-2" role="alert">{error}</p>}
    <Modal open={!!confirmation} onOpenChange={open => {if (!open) setConfirmation(undefined);}}
      title={confirmation === "cutover" ? "Cut over to target?" : "Roll back to source?"}
      description={run ? `${run.source.name} → ${run.target?.name}. DBRaft checks reconciliation and drift before changing the libpq service file.` : "DBRaft checks reconciliation and drift before changing the libpq service file."}>
      {confirmation && run && <form className="dashboard-form grid gap-4" onSubmit={event => {
        event.preventDefault();
        if (quiesced && confirmationText === confirmation.toUpperCase()) {
          void submit({id: run.id, action: confirmation, confirmation: confirmationText});
        }
      }}>
        <label className="flex items-start gap-2"><input type="checkbox" checked={quiesced} onChange={event => setQuiesced(event.target.checked)}/>
          <span>Writers and connection pools on both databases are stopped.</span>
        </label>
        <label className="grid gap-1.5">Type {confirmation.toUpperCase()} to confirm
          <input className={field} value={confirmationText} autoComplete="off" onChange={event => setConfirmationText(event.target.value)}/>
        </label>
        {error && <p className="notice notice-error" role="alert">{error}</p>}
        <button type="submit" className={dangerButton} disabled={busy || !quiesced || confirmationText !== confirmation.toUpperCase()}>
          {confirmation === "cutover" ? "Confirm cutover" : "Confirm rollback"}
        </button>
      </form>}
    </Modal>
  </div>;
}
