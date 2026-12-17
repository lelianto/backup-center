import {workspaceRoute} from "../../../../../lib/google-workspace-auth";
import {NextRequest, NextResponse} from "next/server";
import {getManagedConnection, openGoogleState, updateManagedConnection} from "../../../../../lib/managed-connections";
import {exchangeGoogleCode, googleCallback, googleClient, googleCookie, type GoogleState} from "../../../../../lib/google-drive";
import {backupEnv, changeManagedWorker} from "../../../../../lib/managed-worker";
import {checkStorage} from "../../../../../lib/managed-storage";
import {mkdtemp, rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  const client = googleClient();
  if (!client) return new Response(null, {status: 503});
  let status = "failed";
  let selected = "";
  try {
    const envelope = req.cookies.get(googleCookie)?.value;
    const code = req.nextUrl.searchParams.get("code");
    if (!envelope || !code || code.length > 4096) throw Error("Missing Google authorization code");
    const grant = openGoogleState<GoogleState>(envelope);
    if (grant.expires <= Date.now() || grant.state !== req.nextUrl.searchParams.get("state")) throw Error("Invalid OAuth state");
    const connection = getManagedConnection(grant.id);
    if (connection.revision !== grant.revision || (connection.storage && !connection.storage.google)) throw Error("Connection changed");
    const google = await exchangeGoogleCode(code, grant.verifier, req.signal);
    if (connection.storage?.google && connection.storage.google.account !== google.account) throw Error("Google Drive account changed");
    const storage = {...grant.storage, google};
    const dir = await mkdtemp(join(tmpdir(), "dbraft-drive-test-"));
    try {
      await checkStorage(storage.destination, req.signal, await backupEnv({...connection, storage}, dir));
      await changeManagedWorker(connection, () => updateManagedConnection(connection, {storage}));
    } finally {
      await rm(dir, {recursive: true, force: true});
    }
    selected = connection.id;
    status = "connected";
  } catch {
    // Keep OAuth parameters and provider errors out of the dashboard response.
  }
  const url = new URL(`/?google=${status}${selected ? "&database=" + selected : ""}#connections`, client.origin);
  const response = NextResponse.redirect(url, {headers: {"Cache-Control": "no-store", "Referrer-Policy": "no-referrer"}});
  response.cookies.set(googleCookie, "", {httpOnly: true, secure: client.secure, sameSite: "lax", maxAge: 0, path: googleCallback});
  return response;
}

export const GET = workspaceRoute(getWorkspace);
