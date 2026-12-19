import {workspaceRoute} from "../../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {recordAudit} from "../../../../lib/audit";
import {databaseFor, RequestError} from "../../../../lib/databases";
import {issueDownloadLink} from "../../../../lib/download-links";
import {checkOrigin, failure, json, readBody, workerManagement} from "../../../../lib/management-http";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

const backupIdPattern = /^[A-Za-z0-9_-]{1,100}$/;

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const db = databaseFor(req.nextUrl.searchParams.get("database"));
    const body = await readBody(req);
    const id = typeof body.id === "string" ? body.id : "";
    if (!backupIdPattern.test(id)) {
      throw new RequestError(400, "Invalid backup ID.");
    }
    if (body.artifact !== "manifest" && body.artifact !== "encrypted-archive") {
      throw new RequestError(400, "Direct download links are limited to encrypted manifests or encrypted archives.");
    }

    // Re-verify the backup before issuing a short-lived download token.
    const verifyRes = await workerManagement(db, "recovery?id=" + encodeURIComponent(id), "POST");
    if (verifyRes.status === 422) throw new RequestError(422, "Backup could not be verified.");
    if (!verifyRes.ok) throw new RequestError(503, "Backup verification is unavailable.");

    const issued = issueDownloadLink({
      databaseId: db.id,
      backupId: id,
      artifact: body.artifact,
      ttlSeconds: body.ttlSeconds,
      maxDownloads: body.maxDownloads,
    });
    recordAudit("recovery.link.create", db.id, `id=${id} artifact=${issued.artifact} max=${issued.maxDownloads}`);

    const url = `/api/recovery/download?database=${encodeURIComponent(db.id)}&token=${encodeURIComponent(issued.token)}`;
    const response = json({
      url,
      artifact: issued.artifact,
      encrypted: true,
      expiresAt: issued.expiresAt,
      maxDownloads: issued.maxDownloads,
    });
    response.headers.set("Referrer-Policy", "no-referrer");
    return response;
  } catch (error) {
    return failure(error, "Download link could not be created");
  }
}

export const POST = workspaceRoute(postWorkspace);
