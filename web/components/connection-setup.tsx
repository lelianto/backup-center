"use client";

import {FormEvent, useEffect, useState} from "react";
import {Card} from "./ui/card";
import {Picker} from "./ui/controls";
import {DriveFolderLink} from "./drive-folder-link";
import {dangerButton, dashboardRequest, databaseURL, field, primaryButton, secondaryButton} from "../lib/dashboard-client";

export type ManagedConnectionSummary = {id: string; name: string; provider: string; host: string; database: string;
  storage?: {destination: string; recipient: string; google: boolean; s3: boolean};
  manifestKey?: {active: string; keyCount: number; keyIds?: string[]}; scheduling: boolean};

type KeyLifecycleEntry = {id: string; state: "active" | "retained"; backups: string[]; canRetire: boolean};
type BackupKeyRef = {id: string; keyId: string | null; verified: boolean};
type KeyLifecycleReport = {active: string; keys: KeyLifecycleEntry[]; backups: BackupKeyRef[]; inspected: boolean; unverifiedBackups: string[]};

export function downloadLocalFile(file: Blob, name: string) {
  const href = URL.createObjectURL(file);
  const link = document.createElement("a");
  link.href = href;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
}

export function ConnectionSetup({connection, showSendMQ = true, onUpdate}: {connection: ManagedConnectionSummary; showSendMQ?: boolean; onUpdate: (value: ManagedConnectionSummary) => void}) {
  const storageURL = databaseURL("/api/connections/storage", connection.id);
  const scheduleURL = databaseURL("/api/connections/scheduling", connection.id);
  const [remotes, setRemotes] = useState<string[]>([]);
  const [remote, setRemote] = useState("");
  const [target, setTarget] = useState<string>();
  const [google, setGoogle] = useState(false);
  const [showS3, setShowS3] = useState(false);
  const [showRotateAge, setShowRotateAge] = useState(false);
  const [newRecipient, setNewRecipient] = useState("");
  const [showKeys, setShowKeys] = useState(false);
  const [keyReport, setKeyReport] = useState<KeyLifecycleReport>();
  const [showDetach, setShowDetach] = useState(false);
  const [detachConfirm, setDetachConfirm] = useState("");
  const [recipient, setRecipient] = useState(connection.storage?.recipient || "");
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState("");
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let current = true;
    Promise.allSettled([
      dashboardRequest<{remotes: string[]; googleEnabled: boolean}>(storageURL),
      dashboardRequest<{target?: string}>(scheduleURL),
    ]).then(([storage, scheduling]) => {
      if (!current) return;
      if (storage.status === "fulfilled") {
        setRemotes(storage.value.remotes);
        setGoogle(storage.value.googleEnabled);
      } else {
        setFailed(true);
        setMessage(storage.reason.message);
      }
      if (scheduling.status === "fulfilled") setTarget(scheduling.value.target);
    });
    return () => {current = false;};
  }, [scheduleURL, storageURL]);

  async function action(label: string, work: () => Promise<void>) {
    setBusy(label);
    setFailed(false);
    setMessage("");
    try {await work();} catch (error) {setFailed(true); setMessage((error as Error).message);}
    finally {setBusy("");}
  }

  function saveStorage(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const folder = new FormData(event.currentTarget).get("folder");
    const useGoogle = (event.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "google";
    void action(useGoogle ? "Opening Google Drive…" : "Checking destination…", async () => {
      if (useGoogle) {
        const result = await dashboardRequest<{url: string}>(databaseURL("/api/connections/google", connection.id), {folder, recipient});
        window.location.assign(result.url);
      } else {
        const result = await dashboardRequest<{connection: ManagedConnectionSummary}>(storageURL, {remote, folder, recipient});
        onUpdate(result.connection);
        setMessage("Backup destination saved.");
      }
    });
  }

  function saveScheduling(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const sendmqKey = new FormData(form).get("sendmqKey");
    void action("Checking SendMQ access…", async () => {
      const result = await dashboardRequest<{connection: ManagedConnectionSummary}>(scheduleURL, {sendmqKey});
      onUpdate(result.connection);
      form.reset();
      setMessage("SendMQ key saved. Open Schedules to run a trial.");
    });
  }

  function saveS3(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const values = Object.fromEntries(new FormData(form));
    void action("Checking S3 access…", async () => {
      const saved = await dashboardRequest<{connection: ManagedConnectionSummary}>(storageURL.replace("storage?", "storage/s3?"), {...values, recipient});
      onUpdate(saved.connection);
      form.reset();
      setShowS3(false);
      setMessage("S3 destination saved.");
    });
  }

  function reconnectGoogle() {
    const storage = connection.storage;
    if (!storage?.google) return;
    const folder = storage.destination.split(":")[1].split("/").slice(0, -1).join("/");
    void action("Opening Google Drive…", async () => {
      const result = await dashboardRequest<{url: string}>(databaseURL("/api/connections/google", connection.id), {folder, recipient: storage.recipient});
      window.location.assign(result.url);
    });
  }

  const s3Path = connection.storage?.s3 ? connection.storage.destination.split(":")[1].split("/") : [];

  return <div className="dashboard-stack">
    <Card className="space-y-3 setup-section" id="backup-storage" tabIndex={-1}>
      <h2 className="text-lg font-semibold">Backup storage for {connection.name}</h2>
      {connection.storage ? <div className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="break-all">{connection.storage.destination}</p>
          <DriveFolderLink database={connection.id}/>
        </div>
        <p className="text-sm text-raft-muted break-all">
          Age recipient: <code>{connection.storage.recipient}</code>
          {connection.manifestKey ? ` · Manifest signing key: ${connection.manifestKey.active} (${connection.manifestKey.keyCount} ${connection.manifestKey.keyCount === 1 ? "key" : "keys"} in keyring)` : ""}
        </p>
        <div className="flex flex-wrap gap-2">
          <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => setShowRotateAge(v => !v)}>
            {showRotateAge ? "Hide age rotation" : "Rotate age recipient"}
          </button>
          <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => void action("Rotating manifest signing key…", async () => {
            const result = await dashboardRequest<{connection: ManagedConnectionSummary}>(storageURL, {action: "rotate-manifest-key"});
            onUpdate(result.connection);
            if (showKeys) setKeyReport(await dashboardRequest<KeyLifecycleReport>(storageURL + "&view=keys"));
            setMessage(`Manifest signing key rotated to ${result.connection.manifestKey?.active}. Existing backups remain verifiable.`);
          })}>Rotate manifest key</button>
          <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => {
            if (showKeys) {
              setShowKeys(false);
              return;
            }
            setShowKeys(true);
            void action("Inspecting manifest signing keys…", async () => {
              setKeyReport(await dashboardRequest<KeyLifecycleReport>(storageURL + "&view=keys"));
            });
          }}>{showKeys ? "Hide signing keys" : "Manage signing keys"}</button>
          <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => {setShowDetach(v => !v); setDetachConfirm("");}}>
            {showDetach ? "Cancel disconnect" : "Disconnect storage"}
          </button>
        </div>
        {showKeys && keyReport && <div className="space-y-3 rounded-lg border border-raft-line p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold">Manifest signing keyring</h3>
            <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => void action("Refreshing keyring status…", async () => {
              setKeyReport(await dashboardRequest<KeyLifecycleReport>(storageURL + "&view=keys"));
            })}>Refresh keys</button>
          </div>
          <ul className="space-y-2 text-sm">
            {keyReport.keys.map(entry => <li key={entry.id} className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-raft-line px-3 py-2">
              <div className="space-y-0.5">
                <div className="flex flex-wrap items-center gap-2">
                  <code>{entry.id}</code>
                  <span className="health-pill" data-health={entry.state === "active" ? "healthy" : "setup"}>
                    {entry.state === "active" ? "Active" : "Retained"}
                  </span>
                  <span className="text-xs text-raft-muted">
                    {entry.backups.length === 0 ? "No backups reference this key" : `Used by ${entry.backups.length} backup${entry.backups.length === 1 ? "" : "s"}`}
                  </span>
                </div>
                {entry.backups.length > 0 && <div className="flex flex-wrap gap-1.5 pt-1">
                  {entry.backups.map(backupId => <button key={backupId} type="button" className={secondaryButton} disabled={!!busy}
                    onClick={() => void action(`Verifying ${backupId}…`, async () => {
                      const verified = await dashboardRequest<{verified: boolean; backupId: string; keyId: string}>(storageURL, {action: "verify-backup-key", backupId});
                      setMessage(`Backup ${verified.backupId} verified with key ${verified.keyId}.`);
                    })}>Verify {backupId}</button>)}
                </div>}
              </div>
              {entry.state !== "active" && <button type="button" className={dangerButton} disabled={!!busy || !entry.canRetire}
                title={entry.canRetire ? `Retire unused key ${entry.id}` : "Key is still required by retained backups"}
                onClick={() => void action(`Retiring key ${entry.id}…`, async () => {
                  const result = await dashboardRequest<{connection: ManagedConnectionSummary; retired: string}>(storageURL, {action: "retire-manifest-key", keyId: entry.id});
                  onUpdate(result.connection);
                  setKeyReport(await dashboardRequest<KeyLifecycleReport>(storageURL + "&view=keys"));
                  setMessage(`Retired unused manifest key ${result.retired}.`);
                })}>Retire key</button>}
            </li>)}
          </ul>
          {keyReport.unverifiedBackups.length > 0 && <p className="notice notice-error">
            {keyReport.unverifiedBackups.length} backup(s) could not be inspected. Key retirement is blocked until all backups verify.
          </p>}
        </div>}
        {showRotateAge && <form className="dashboard-form grid gap-2" onSubmit={event => {
          event.preventDefault();
          void action("Rotating age recipient…", async () => {
            const result = await dashboardRequest<{connection: ManagedConnectionSummary}>(storageURL, {action: "rotate-recipient", recipient: newRecipient});
            onUpdate(result.connection);
            setNewRecipient("");
            setShowRotateAge(false);
            setMessage("Age recipient rotated. Keep previous age identities to decrypt older backups.");
          });
        }}>
          <label className="grid gap-1">New public age recipient
            <input className={field} value={newRecipient} onChange={event => setNewRecipient(event.target.value)} required maxLength={62} disabled={!!busy}/>
          </label>
          <div className="flex flex-wrap gap-2">
            <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => void action("Creating new age identity…", async () => {
              const result = await dashboardRequest<{recipient: string; identity: string}>(storageURL, {action: "generate-identity"});
              setNewRecipient(result.recipient);
              downloadLocalFile(new Blob([result.identity], {type: "text/plain"}), connection.id + "-identity-rotated.txt");
              setMessage("New age identity downloaded. Save it, then confirm rotation.");
            })}>Generate new age identity</button>
            <button className={primaryButton} disabled={!!busy || !newRecipient}>Save new recipient</button>
          </div>
        </form>}
        {showDetach && <form className="dashboard-form grid gap-2" onSubmit={event => {
          event.preventDefault();
          void action("Disconnecting storage…", async () => {
            const result = await dashboardRequest<{connection: ManagedConnectionSummary}>(storageURL, {action: "detach", confirmation: detachConfirm});
            onUpdate(result.connection);
            setShowDetach(false);
            setDetachConfirm("");
            setMessage("Storage disconnected. Existing remote backups were not deleted.");
          });
        }}>
          <label className="grid gap-1">Type <strong>{connection.name}</strong> to disconnect storage and disable worker schedules
            <input className={field} value={detachConfirm} onChange={event => setDetachConfirm(event.target.value)} required autoComplete="off" disabled={!!busy}/>
          </label>
          <button className={dangerButton + " justify-self-start"} disabled={!!busy || detachConfirm !== connection.name}>Confirm disconnect</button>
        </form>}
      </div> : <form className="dashboard-form grid gap-3" onSubmit={saveStorage}>
        {!!remotes.length && <div className="grid gap-1">
          <label htmlFor="storage-remote">Existing storage</label>
          <Picker id="storage-remote" placeholder="Select a remote" value={remote} onChange={setRemote} disabled={!!busy}
            options={remotes.map(value => ({value, label: value}))}/>
        </div>}
        <label className="grid gap-1">Backup folder
          <input className={field} name="folder" defaultValue="dbraft" maxLength={240} disabled={!!busy} required/>
        </label>
        <label className="grid gap-1">Public age recipient
          <input className={field} value={recipient} onChange={event => setRecipient(event.target.value)} required maxLength={62} disabled={!!busy}/>
        </label>
        <p className="text-sm text-raft-muted">Keep the age identity in a safe place. You need it to restore backups.</p>
        <p className="text-sm text-raft-muted">{google ? "Connect Google Drive to sign in, grant access, and return here. If your server already has a Drive remote, select it under Existing storage." :
          "To use Google Drive, select its existing storage remote or ask your deployment administrator to enable Google Drive OAuth."}</p>
        <div className="flex flex-wrap gap-2">
          <button type="button" className={secondaryButton} disabled={!!busy} onClick={() => void action("Creating an age identity…", async () => {
            const result = await dashboardRequest<{recipient: string; identity: string}>(storageURL, {action: "generate-identity"});
            setRecipient(result.recipient);
            downloadLocalFile(new Blob([result.identity], {type: "text/plain"}), connection.id + "-identity.txt");
            setMessage("Age identity downloaded.");
          })}>Generate and download age identity</button>
          {!!remotes.length && <button className={primaryButton} value="remote" disabled={!!busy || !remote}>Save storage</button>}
          {google && <button className={primaryButton} value="google" disabled={!!busy}>Connect Google Drive</button>}
        </div>
      </form>}
      {connection.storage?.google && google && <button type="button" className={secondaryButton} disabled={!!busy}
        onClick={reconnectGoogle}>Reconnect Google Drive</button>}
      {(!connection.storage || connection.storage.s3) && <button type="button" className={secondaryButton} disabled={!!busy}
        onClick={() => setShowS3(value => !value)}>{showS3 ? "Hide S3 settings" : connection.storage ? "Rotate S3 credentials" : "Connect S3 storage"}</button>}
      {showS3 && <form className="dashboard-form grid gap-3" onSubmit={saveS3}>
        <label className="grid gap-1">S3 bucket<input className={field} name="bucket" defaultValue={s3Path[0]} required disabled={!!busy}/></label>
        <label className="grid gap-1">S3 folder<input className={field} name="folder" defaultValue={s3Path.slice(1, -1).join("/") || "dbraft"} required disabled={!!busy}/></label>
        <label className="grid gap-1">S3 region<input className={field} name="region" defaultValue="us-east-1" required disabled={!!busy}/></label>
        <label className="grid gap-1">S3-compatible HTTPS endpoint (optional)
          <input className={field} name="endpoint" type="url" disabled={!!busy}/>
        </label>
        <label className="grid gap-1">S3 access key<input className={field} name="accessKey" type="password" autoComplete="off" required disabled={!!busy}/></label>
        <label className="grid gap-1">S3 secret key<input className={field} name="secretKey" type="password" autoComplete="off" required disabled={!!busy}/></label>
        <label className="grid gap-1">S3 session token (optional)<input className={field} name="sessionToken" type="password" autoComplete="off" disabled={!!busy}/></label>
        {!recipient && <p className="text-sm text-raft-muted">Enter or generate an age recipient in the storage form.</p>}
        <button className={primaryButton + " justify-self-start"} disabled={!!busy || !recipient}>Save S3 destination</button>
      </form>}
    </Card>
    {(showSendMQ || !!target) && <Card className="space-y-3">
      <h2 className="text-lg font-semibold">SendMQ</h2>
      {target ? <form className="dashboard-form grid gap-3" onSubmit={saveScheduling}>
        <p className="break-all text-sm text-raft-muted">{target}</p>
        <label className="grid gap-1">{connection.scheduling ? "Replacement SendMQ key" : "SendMQ API key"}
          <input className={field} type="password" name="sendmqKey" autoComplete="off" required disabled={!!busy}/>
        </label>
        <p className="text-sm text-raft-muted">Use a workspace key with schedules:read and schedules:write permissions.</p>
        <button className={primaryButton + " justify-self-start"} disabled={!!busy}>Save SendMQ key</button>
      </form> : <p className="notice">Set the public HTTPS trigger origin on this deployment to connect SendMQ.</p>}
    </Card>}
    <div aria-live="polite">{(busy || message) && <p className={failed ? "notice notice-error" : "notice"}>{busy || message}</p>}</div>
  </div>;
}
