"use client";

import {useEffect, useState} from "react";
import {ExternalLink} from "lucide-react";
import {databaseURL, secondaryButton} from "../lib/dashboard-client";

export function DriveFolderLink({database}: {database: string}) {
  const [link, setLink] = useState<{database: string; url: string}>();

  useEffect(() => {
    const controller = new AbortController();
    fetch(databaseURL("/api/connections/storage/folder", database), {cache: "no-store", signal: controller.signal})
      .then(response => response.ok ? response.json() : null)
      .then(result => {
        if (!controller.signal.aborted && result?.url) setLink({database, url: result.url});
      }).catch(() => {});
    return () => controller.abort();
  }, [database]);

  if (link?.database !== database) return null;
  return <a className={secondaryButton} href={link.url} target="_blank" rel="noopener noreferrer">
    <ExternalLink size={15} aria-hidden="true"/>Open in Google Drive
  </a>;
}
