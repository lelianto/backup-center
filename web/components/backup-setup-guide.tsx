import {Check} from "lucide-react";
import {primaryButton} from "../lib/dashboard-client";
import type {ManagedConnectionSummary} from "./connection-setup";
import {Card} from "./ui/card";

function focusSection(id: string) {
  document.getElementById(id)?.focus();
}

export function BackupSetupGuide({connection, onOpenDatabase}: {connection?: ManagedConnectionSummary; onOpenDatabase: () => void}) {
  const current = connection ? connection.storage ? 2 : 1 : 0;
  const steps = [
    {title: "Connect a database", detail: "Choose a supported database provider (Neon, Supabase, PostgreSQL, MySQL, MariaDB, MongoDB, or SQLite). Test and save the connection from this server."},
    {title: "Choose backup storage", detail: "Choose Google Drive, S3, or an existing rclone remote such as local storage. Save your age identity for restore."},
    {title: "Run and verify a backup", detail: "Run an encrypted backup in Overview, then select it in Recovery and verify the signed manifest."},
  ];

  return <Card role="region" aria-labelledby="backup-guide-title" className="space-y-4">
    <h2 className="text-lg font-semibold" id="backup-guide-title">Backup setup guide</h2>
    <ol className="setup-guide-steps">
      {steps.map(({title, detail}, index) => <li key={title} aria-current={index === current ? "step" : undefined}>
        <span className="setup-guide-number" aria-hidden="true">{index < current ? <Check size={14}/> : index + 1}</span>
        <div><strong>{title}</strong>{index < current && <span className="sr-only"> Complete</span>}
          <p>{detail}</p>
        </div>
      </li>)}
    </ol>
    {current === 0 && <button type="button" className={primaryButton} onClick={onOpenDatabase}>Open database form</button>}
    {current === 1 && <button type="button" className={primaryButton} onClick={() => focusSection("backup-storage")}>Open storage setup</button>}
    {current === 2 && <a className={primaryButton} href="#overview">Open Overview</a>}
  </Card>;
}
