import {execFile} from "node:child_process";
import {promisify} from "node:util";
import {NextRequest} from "next/server";
import {workspaceRoute} from "../../../lib/google-workspace-auth";
import {getManagedConnection} from "../../../lib/managed-connections";
import {checkOrigin, failure, json, readBody} from "../../../lib/management-http";
import {serverToolEnv} from "../../../lib/managed-tools";
import {dbraftBinary} from "../../../lib/managed-worker";
import {RequestError} from "../../../lib/request-error";

const exec = promisify(execFile);
export const runtime = "nodejs";
export const dynamic = "force-dynamic";

function safeVersion(value: unknown, fallback: number) {
  if (value === undefined) return fallback;
  if (typeof value !== "number" || !Number.isInteger(value) || value < 10 || value > 25) {
    throw new RequestError(400, "Enter a PostgreSQL major version between 10 and 25.");
  }
  return value;
}

function slug(name: string, fallback: string) {
  const cleaned = name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 48);
  return cleaned || fallback;
}

const iacFilenames: Record<string, string> = {
  terraform: "dbraft-policy.tf",
  k8s: "dbraft-policy.yaml",
  "github-actions": "dbraft-backup.yml",
};

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const body = await readBody(req);
    const signal = AbortSignal.any([req.signal, AbortSignal.timeout(10_000)]);

    if (body.action === "migrate-check") {
      const src = getManagedConnection(typeof body.source === "string" ? body.source : "");
      const dst = getManagedConnection(typeof body.target === "string" ? body.target : "");
      const srcVer = safeVersion(body.sourceVersion, 16);
      const dstVer = safeVersion(body.targetVersion, 16);
      try {
        const {stdout} = await exec(dbraftBinary(), [
          "migrate-check",
          "-source", src.provider,
          "-target", dst.provider,
          "-source-version", String(srcVer),
          "-target-version", String(dstVer),
        ], {env: serverToolEnv(), signal, maxBuffer: 64 * 1024});
        return json({source: src.provider, target: dst.provider, report: JSON.parse(stdout)});
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code === "ENOENT") {
          throw new RequestError(503, "The dbraft binary is unavailable on this host.");
        }
        throw new RequestError(422, "Migration compatibility check failed for the selected engines.");
      }
    }

    if (body.action === "iac") {
      const connection = getManagedConnection(typeof body.database === "string" ? body.database : "");
      const format = typeof body.format === "string" ? body.format : "";
      if (!Object.hasOwn(iacFilenames, format)) {
        throw new RequestError(400, "Select terraform, k8s, or github-actions.");
      }
      const retention = body.retention === undefined ? 30 : body.retention;
      if (typeof retention !== "number" || !Number.isInteger(retention) || retention < 1 || retention > 3650) {
        throw new RequestError(400, "Retention days must be an integer between 1 and 3650.");
      }
      const defaultSchedule = connection.nativeSchedule?.kind === "cron" ? connection.nativeSchedule.expression : "0 2 * * *";
      const schedule = body.schedule === undefined ? defaultSchedule : body.schedule;
      if (typeof schedule !== "string" || !/^[A-Za-z0-9*/,\- ]{1,64}$/.test(schedule)) {
        throw new RequestError(400, "Enter a valid cron schedule expression.");
      }
      const name = slug(connection.name, connection.id);
      const engine = connection.provider === "neon" ? "postgres" : connection.provider;
      const destination = connection.storage?.destination ?? `remote:dbraft/${name}`;
      try {
        const {stdout} = await exec(dbraftBinary(), [
          "iac",
          "-format", format,
          "-name", name,
          "-engine", engine,
          "-destination", destination,
          "-schedule", schedule,
          "-retention", String(retention),
        ], {env: serverToolEnv(), signal, maxBuffer: 64 * 1024});
        return json({format, filename: `${name}-${iacFilenames[format]}`, content: stdout});
      } catch (error) {
        if ((error as NodeJS.ErrnoException).code === "ENOENT") {
          throw new RequestError(503, "The dbraft binary is unavailable on this host.");
        }
        throw new RequestError(422, "IaC policy template could not be rendered.");
      }
    }

    throw new RequestError(400, "Unknown tool action.");
  } catch (error) {
    return failure(error, "Tool operation unavailable.");
  }
}

export const POST = workspaceRoute(postWorkspace);
