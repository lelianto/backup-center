import Dashboard from "../../components/dashboard";
import {dbraftEnv} from "../../lib/env";

export const dynamic = "force-dynamic";

export default function Page() {
  return <Dashboard googleSignOut={dbraftEnv("GOOGLE_SESSION") === "1"}/>;
}
