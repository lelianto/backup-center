import Dashboard from "../../components/dashboard";
import {dbraftEnv} from "../../lib/env";
import {googleWorkspaces} from "../../lib/workspace-context";

export const dynamic = "force-dynamic";

export default function Page() {
  return <Dashboard googleSignOut={googleWorkspaces() || dbraftEnv("GOOGLE_SESSION") === "1"}
    personalWorkspace={googleWorkspaces()}/>;
}
