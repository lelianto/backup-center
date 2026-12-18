import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {mkdtemp, rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {NextRequest} from "next/server";
import {getManagedConnection} from "../../../../lib/managed-connections";
import {checkOrigin, failure, json, readBody} from "../../../../lib/management-http";
import {checkManagedBackup, downloadArchive, localExport, restoreDatabase, streamLocalArchive, verifyLocalManifest} from "../../../../lib/archive-operations";
import {recordAudit} from "../../../../lib/audit";
import {RequestError} from "../../../../lib/request-error";

export const runtime = "nodejs";

async function postWorkspace(req: NextRequest) {
  let dir: string | undefined;
  try {
    checkOrigin(req, "manage");
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    const body = await readBody(req);
    if (!["check", "download", "export", "restore", "verify-manifest"].includes(String(body.action))) throw new RequestError(400, "Unknown backup operation.");
    const signal = AbortSignal.any([req.signal, AbortSignal.timeout(body.action === "check" ? 30_000 : 30 * 60_000)]);
    dir = await mkdtemp(join(tmpdir(), "dbraft-operation-"));
    switch (body.action) {
      case "check":
        await checkManagedBackup(connection, dir, signal);
        return json({checked: true});
      case "verify-manifest":
        await verifyLocalManifest(connection, dir, body.manifest, signal);
        return json({verified: true});
      case "restore":
        await restoreDatabase(connection, dir, body, signal);
        recordAudit("archive.restore", connection.id, `target=${typeof body.target === "string" ? body.target : "unknown"}`);
        return json({restored: true});
      default: {
        const path = body.action === "export" ? await localExport(connection, dir, signal) : await downloadArchive(connection, dir, body, signal);
        recordAudit(body.action === "export" ? "archive.export" : "archive.download", connection.id, String(body.action));
        const response = await streamLocalArchive(path, dir);
        dir = undefined;
        return response;
      }
    }
  } catch (error) {
    return failure(error, "The backup operation is unavailable");
  } finally {
    if (dir) await rm(dir, {recursive: true, force: true}).catch(() => {});
  }
}

export const POST = workspaceRoute(postWorkspace);
