"use client";

import {useState} from "react";
import {Check, Clock3, Database, Route} from "lucide-react";

const examples = [
  {name: "Backup", title: "Encrypted PostgreSQL backup", label: "Local rclone remote", icon: Database, steps: [
    ["Export", "Capture schema and data with pg_dump"],
    ["Encrypt", "Create an age-encrypted archive"],
    ["Upload", "Write the archive and signed manifest"],
    ["Verify", "Read back ciphertext and validate its checksum"],
  ]},
  {name: "Recovery", title: "Restore an encrypted backup", label: "Empty PostgreSQL target", icon: Clock3, steps: [
    ["Choose a recovery point", "Find the backup in Recovery"],
    ["Verify and decrypt", "Check the manifest and use the age identity"],
    ["Restore", "Load the native archive into an empty database"],
    ["Check the result", "Confirm that sample rows and a view were recovered"],
  ]},
  {name: "Migration", title: "Rehearse a PostgreSQL cutover", label: "Isolated scratch database", icon: Route, steps: [
    ["Export and verify", "Prepare the source archive and checkpoint"],
    ["Mask and restore", "Transform the fixture in an isolated scratch database"],
    ["Reconcile", "Check the target against the migration policy"],
    ["Confirm cutover", "Switch the libpq route after reconciliation"],
  ]},
] as const;

export function LandingWorkflow() {
  const [selected, setSelected] = useState(0);
  const {title, label, icon: Icon, steps} = examples[selected];
  return <figure className="landing-diagram" aria-label="Interactive DBRaft workflow examples">
    <div className="landing-diagram-toolbar">
      <div className="landing-workflow-picker" role="group" aria-label="Workflow example">
        {examples.map(({name}, index) => <button type="button" key={name} aria-pressed={selected === index}
          onClick={() => setSelected(index)}>{name}</button>)}
      </div>
      <span className="landing-example-tag">Synthetic data</span>
    </div>
    <div className="landing-diagram-detail" aria-live="polite">
      <div className="landing-diagram-source">
        <Icon size={19} aria-hidden="true"/>
        <div><h2>{title}</h2><small>{label}</small></div>
      </div>
      <ol>
        {steps.map(([name, description]) => <li key={name}>
          <span className="landing-step-icon"><Check size={14} aria-hidden="true"/></span>
          <div><strong>{name}</strong><small>{description}</small></div>
        </li>)}
      </ol>
    </div>
    <figcaption>Illustrated runs from <a href="https://github.com/lelianto/dbraft/blob/main/docs/validation-plan-1-2.md">the validation report</a>.</figcaption>
  </figure>;
}
