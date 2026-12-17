import type {Metadata} from "next";
import Dashboard from "../components/dashboard";
import Landing from "../components/landing";
import {dbraftEnv} from "../lib/env";
import {googleWorkspaces} from "../lib/workspace-context";

export const dynamic = "force-dynamic";

export function generateMetadata(): Metadata {
  if (dbraftEnv("PUBLIC_LANDING") !== "1") return {};
  const origin = dbraftEnv("DASHBOARD_ORIGIN", "DASHBOARD_ORIGIN");
  return {
    title: "DBRaft | Open-source database backup and recovery",
    description: "Run database backups on your infrastructure, choose where encrypted archives go, and verify recovery before you need it.",
    alternates: origin?.startsWith("https://") ? {canonical: origin + "/"} : undefined,
    robots: origin?.startsWith("https://") ? undefined : {index: false, follow: false},
  };
}

export default function Page() {
  return dbraftEnv("PUBLIC_LANDING") === "1" ? <Landing googleSignup={googleWorkspaces()}/>
    : <Dashboard googleSignOut={googleWorkspaces()} personalWorkspace={googleWorkspaces()}/>;
}
