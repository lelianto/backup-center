"use client";

import {useState, type FormEvent} from "react";
import {Copy, Terminal} from "lucide-react";
import {toast} from "sonner";
import {Card} from "./ui/card";
import {Picker} from "./ui/controls";
import {field, primaryButton, secondaryButton} from "../lib/dashboard-client";

const workflows = [
  {value: "backup", label: "Encrypted backup"},
  {value: "restore", label: "Restore into PostgreSQL"},
  {value: "schedule", label: "Local backup schedule"},
  {value: "migrate", label: "Migrate with masking"},
  {value: "resume", label: "Resume migration"},
  {value: "migrate-route", label: "Initialize migration route"},
  {value: "migrate-cutover", label: "Cut over to target"},
  {value: "migrate-rollback", label: "Roll back to source"},
];
const dumpModes = [
  {value: "full", label: "Full"},
  {value: "selective", label: "Selective"},
  {value: "schema-only", label: "Schema only"},
  {value: "data-only", label: "Data only"},
];

function shellQuote(value: string) {
  return "'" + value.replaceAll("'", "'\"'\"'") + "'";
}

function CommandInput({name, label, placeholder, required = true}: {
  name: string; label: string; placeholder: string; required?: boolean;
}) {
  return <label className="grid gap-1.5">
    <span>{label}</span>
    <input className={field} name={name} placeholder={placeholder} required={required} autoComplete="off"/>
  </label>;
}

export function PostgresWorkflows() {
  const [workflow, setWorkflow] = useState("backup");
  const [mode, setMode] = useState("full");
  const [scope, setScope] = useState("table");
  const [schedule, setSchedule] = useState("interval");
  const [source, setSource] = useState("postgres");
  const [metadata, setMetadata] = useState("none");
  const [command, setCommand] = useState("");
  const [error, setError] = useState("");
  const switching = workflow === "migrate-cutover" || workflow === "migrate-rollback";
  const migrating = !["backup", "restore", "schedule"].includes(workflow);

  function clearResult() {
    setCommand("");
    setError("");
  }

  function prepare(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    clearResult();
    const values = new FormData(event.currentTarget);
    const read = (name: string) => String(values.get(name) ?? "");
    const parts = ["dbraft", workflow === "resume" ? "migrate" : workflow];
    const add = (flag: string, value: string) => parts.push(flag, shellQuote(value));

    if (workflow === "backup") {
      add("-source", source);
      add("-mode", mode);
      if (metadata !== "none") add("-metadata", metadata);
      if (mode !== "full") {
        const objects = read("objects").split(",").map(value => value.trim()).filter(Boolean);
        if (mode === "selective" && objects.length === 0) {
          setError("Enter at least one schema or table for a selective backup.");
          return;
        }
        const identifier = /^[A-Za-z_][A-Za-z0-9_$]*$/;
        const valid = objects.every(object => {
          const names = object.split(".");
          if (!names.every(name => identifier.test(name))) return false;
          if (scope === "schema") return names.length === 1;
          return names.length === 2 || (names.length === 1 && !values.has("dependencies"));
        });
        if (!valid) {
          setError(scope === "table" ? "Use valid table names. Include the schema when requesting dependencies." : "Use unqualified schema names.");
          return;
        }
        for (const object of objects) add("-" + scope, object);
        if (objects.length && values.has("dependencies")) parts.push("-include-dependencies");
      }
    } else if (workflow === "schedule") {
      const key = schedule === "cron" ? "DBRAFT_SCHEDULE_CRON" : "DBRAFT_SCHEDULE_INTERVAL";
      const other = schedule === "cron" ? "DBRAFT_SCHEDULE_INTERVAL" : "DBRAFT_SCHEDULE_CRON";
      const timezone = schedule === "interval" ? "DBRAFT_SCHEDULE_TIMEZONE= " : "";
      setCommand(other + "= " + timezone + key + "=" + shellQuote(read("schedule")) + " dbraft serve");
      return;
    } else {
      add("-target-db", read("target"));
      if (workflow === "restore") {
        add("-id", read("backup"));
        add("-identity", read("identity"));
      } else {
        add("-mask-policy", read("policy"));
        if (read("checkpoint")) add("-checkpoint-dir", read("checkpoint"));
        if (workflow === "resume") parts.push("-resume");
        if (switching) parts.push("-confirm-quiesced");
      }
    }
    setCommand(parts.join(" "));
  }

  async function copyCommand() {
    try {
      await navigator.clipboard.writeText(command);
      toast.success("Command copied");
    } catch {
      toast.error("Select the command to copy it manually");
    }
  }

  return <div className="grid max-w-3xl gap-5">
    <Card className="space-y-5">
      <div className="grid max-w-sm gap-1.5">
        <label htmlFor="postgres-workflow">Workflow</label>
        <Picker placeholder="Select an option" id="postgres-workflow" value={workflow} options={workflows} onChange={value => {
          setWorkflow(value);
          clearResult();
        }}/>
      </div>
      <p className="text-sm text-raft-muted">Run the command in a POSIX shell on your DBRaft host. Use paths from that host and keep credentials in its configuration.</p>
      <form key={workflow} className="dashboard-form grid gap-4" onSubmit={prepare} onChange={clearResult}>
        {workflow === "backup" && <>
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <label htmlFor="workflow-source">PostgreSQL provider</label>
              <Picker placeholder="Select an option" id="workflow-source" value={source} options={[
                {value: "postgres", label: "PostgreSQL / Neon"}, {value: "supabase", label: "Supabase"},
              ]} onChange={value => {setSource(value); setMetadata("none"); clearResult();}}/>
            </div>
            <div className="grid gap-1.5">
              <label htmlFor="workflow-mode">Dump mode</label>
              <Picker placeholder="Select an option" id="workflow-mode" value={mode} options={dumpModes} onChange={value => {setMode(value); clearResult();}}/>
            </div>
          </div>
          <div className="grid max-w-sm gap-1.5">
            <label htmlFor="workflow-metadata">Provider inventory</label>
            <Picker placeholder="Select an option" id="workflow-metadata" value={metadata} options={[
              {value: "none", label: "Skip inventory"},
              source === "supabase" ? {value: "supabase", label: "Supabase"} : {value: "neon", label: "Neon"},
            ]} onChange={value => {setMetadata(value); clearResult();}}/>
          </div>
          {mode !== "full" && <>
            <div className="grid gap-1.5">
              <label htmlFor="workflow-scope">Object type</label>
              <Picker placeholder="Select an option" id="workflow-scope" value={scope} options={[
                {value: "table", label: "Tables"}, {value: "schema", label: "Schemas"},
              ]} onChange={value => {setScope(value); clearResult();}}/>
            </div>
            <CommandInput name="objects" label={scope === "table" ? "Tables (comma-separated)" : "Schemas (comma-separated)"}
              placeholder={scope === "table" ? "public.orders, public.customers" : "public, reporting"} required={mode === "selective"}/>
            <label className="flex items-center gap-2"><input name="dependencies" type="checkbox"/>Include catalog dependencies for selected objects</label>
          </>}
        </>}
        {workflow === "schedule" && <>
          <div className="grid gap-1.5">
            <label htmlFor="workflow-schedule">Schedule type</label>
            <Picker placeholder="Select an option" id="workflow-schedule" value={schedule} options={[
              {value: "interval", label: "Interval"}, {value: "cron", label: "Cron"},
            ]} onChange={value => {setSchedule(value); clearResult();}}/>
          </div>
          <CommandInput key={schedule} name="schedule" label={schedule === "interval" ? "Interval" : "Cron expression"}
            placeholder={schedule === "interval" ? "24h" : "0 2 * * *"}/>
          <p className="text-sm text-raft-muted">The worker uses its configured backup source and remote. Set DBRAFT_SCHEDULE_TIMEZONE on the host to choose a time zone for cron.</p>
        </>}
        {workflow === "restore" && <>
          <CommandInput name="backup" label="Backup ID" placeholder="postgres-20261217T010000Z-example"/>
          <CommandInput name="identity" label="Age identity file path" placeholder="/secure/backup.agekey"/>
        </>}
        {workflow !== "schedule" && workflow !== "backup" &&
          <CommandInput name="target" label="Target database name" placeholder="app_staging"/>}
        {workflow === "restore" && <p className="text-sm text-raft-muted">Choose an existing, empty PostgreSQL database. DBRaft verifies the backup before restoring it.</p>}
        {migrating && <>
          <CommandInput name="policy" label="Masking policy file path" placeholder="/secure/masking.json"/>
          <CommandInput name="checkpoint" label="Private checkpoint directory" placeholder="/secure/migrations/app-staging" required={workflow !== "migrate"}/>
          {switching && <label className="flex items-start gap-2"><input className="mt-1" type="checkbox" required/>
            <span>Writers and connection pools on both databases are stopped. DBRaft checks the reconciled checkpoint and database drift before switching the libpq route.</span>
          </label>}
        </>}
        <button className={primaryButton + " justify-self-start"} type="submit"><Terminal size={16} aria-hidden="true"/>Prepare command</button>
      </form>
      {error && <p className="notice notice-error" role="alert">{error}</p>}
    </Card>
    {command && <Card className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="font-semibold">Host command</h2>
        <button className={secondaryButton} onClick={copyCommand}><Copy size={15} aria-hidden="true"/>Copy command</button>
      </div>
      <pre className="notice overflow-auto whitespace-pre-wrap break-words font-mono text-sm" aria-live="polite"><code>{command}</code></pre>
    </Card>}
  </div>;
}
