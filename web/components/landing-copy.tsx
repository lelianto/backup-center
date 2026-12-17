"use client";

import {Copy} from "lucide-react";
import {toast, Toaster} from "sonner";

export function CopyCommand({command}: {command: string}) {
  async function copy() {
    try {
      await navigator.clipboard.writeText(command);
      toast.success("Command copied");
    } catch {
      toast.error("Couldn't copy. You can select the command and copy it manually.");
    }
  }

  return <>
    <button type="button" className="landing-copy" onClick={() => void copy()} aria-label="Copy command"><Copy size={16} aria-hidden="true"/></button>
    <Toaster theme="light" position="bottom-right"/>
  </>;
}
