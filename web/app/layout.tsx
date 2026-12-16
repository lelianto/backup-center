import "@fontsource-variable/geist";
import "@fontsource/ibm-plex-mono/400.css";
import "./globals.css";
import type { Metadata } from "next";
import type { ReactNode } from "react";

export const metadata: Metadata = {
  title: "DBRaft Dashboard",
  description: "Manage DBRaft backup workers and recovery.",
};

export default function Layout({children}:{children:ReactNode}) {
 return <html lang="en"><body>{children}</body></html>;
}
