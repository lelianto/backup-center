import {workspaceRoute} from "../../../../../lib/google-workspace-auth";
import {mkdtemp, rm} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {NextRequest} from "next/server";
import {connectionSummary, getManagedConnection, updateManagedConnection} from "../../../../../lib/managed-connections";
import {checkOrigin, failure, json, readBody} from "../../../../../lib/management-http";
import {checkS3Bucket, s3Storage, validateRecipient} from "../../../../../lib/managed-storage";
import {backupEnv, changeManagedWorker} from "../../../../../lib/managed-worker";
import {recordAudit} from "../../../../../lib/audit";

export const runtime = "nodejs";

async function postWorkspace(req: NextRequest) {
  let dir: string | undefined;
  try {
    checkOrigin(req, "manage");
    const connection = getManagedConnection(req.nextUrl.searchParams.get("database") || "");
    const storage = s3Storage(await readBody(req), connection);
    await validateRecipient(storage.recipient, req.signal);
    dir = await mkdtemp(join(tmpdir(), "dbraft-s3-check-"));
    await checkS3Bucket(storage.destination, req.signal, await backupEnv({...connection, storage}, dir));
    const saved = await changeManagedWorker(connection, () => updateManagedConnection(connection, {storage}));
    recordAudit("storage.configure_s3", connection.id, storage.destination);
    return json({connection: connectionSummary(saved)});
  } catch (error) {
    return failure(error, "S3 storage could not be configured");
  } finally {
    if (dir) await rm(dir, {recursive: true, force: true}).catch(() => {});
  }
}

export const POST = workspaceRoute(postWorkspace);
