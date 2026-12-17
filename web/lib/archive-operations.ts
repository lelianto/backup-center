import {execFile} from "node:child_process";
import {createReadStream} from "node:fs";
import {mkdir, open, readFile, rm, writeFile} from "node:fs/promises";
import {join} from "node:path";
import {Readable} from "node:stream";
import {promisify} from "node:util";
import {getManagedConnection, type ManagedConnection} from "./managed-connections";
import {connectionEnv, testConnection} from "./managed-tools";
import {backupEnv, dbraftBinary} from "./managed-worker";
import {RequestError} from "./request-error";

const exec = promisify(execFile);
const backupID = /^[A-Za-z0-9_-]{1,100}$/;
const activeRestores = new Set<string>();

function source(connection: ManagedConnection) {
  return connection.provider === "supabase" || connection.provider === "mongo" ? connection.provider : "postgres";
}

export async function runTool(file: string, args: string[], env: NodeJS.ProcessEnv, signal: AbortSignal, errorMessage: string) {
  try {
    return (await exec(file, args, {env, signal, maxBuffer: 64 * 1024})).stdout.trim();
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") throw new RequestError(503, "A required backup or restore tool is missing on the server.");
    throw new RequestError(422, errorMessage);
  }
}

async function manifestFile(dir: string, manifest: unknown) {
  if (!manifest || typeof manifest !== "object" || Array.isArray(manifest)) throw new RequestError(400, "Select a local signed manifest.");
  const value = JSON.stringify(manifest);
  if (Buffer.byteLength(value) > 65536) throw new RequestError(400, "The manifest exceeds the size limit.");
  const path = join(dir, "archive-manifest.json");
  await writeFile(path, value, {mode: 0o600, flag: "wx"});
  return path;
}

export async function checkManagedBackup(connection: ManagedConnection, dir: string, signal: AbortSignal) {
  await testConnection(connection, signal);
  const env = await backupEnv(connection, dir);
  await runTool(dbraftBinary(), ["check-config", "-source", source(connection)], env, signal, "Encrypted backup configuration check failed.");
}

export async function verifyLocalManifest(connection: ManagedConnection, dir: string, manifest: unknown, signal: AbortSignal) {
  const path = await manifestFile(dir, manifest);
  await runTool(dbraftBinary(), ["verify", "-manifest", path], await backupEnv(connection, dir), signal,
    "The local manifest or its encrypted archive could not be verified.");
}

export async function localExport(connection: ManagedConnection, dir: string, signal: AbortSignal) {
  const file = join(dir, connection.provider === "mongo" ? "backup.archive" : "backup.dump");
  await runTool(dbraftBinary(), [source(connection), "-output", file], await connectionEnv(connection, dir), signal,
    "Database export failed. Check backup role permissions and database connectivity.");
  return file;
}

async function recoverArchive(connection: ManagedConnection, dir: string, body: Record<string, unknown>, signal: AbortSignal, native = false) {
  const {identity, id, manifest} = body;
  if (typeof identity !== "string" || identity.length > 8192 || !identity.split(/\r?\n/).some(line => /^AGE-SECRET-KEY-1[A-Z0-9]{58}$/.test(line))) {
    throw new RequestError(400, "Provide the native age identity file used for this backup.");
  }
  if ((typeof id === "string") === !!manifest || (typeof id === "string" && !backupID.test(id))) {
    throw new RequestError(400, "Select a backup or provide a signed manifest.");
  }
  const selection = typeof id === "string" ? ["-id", id] : ["-manifest", await manifestFile(dir, manifest)];
  const identityPath = join(dir, "age-identity.txt");
  await writeFile(identityPath, identity, {mode: 0o600, flag: "wx"});
  const path = join(dir, connection.provider === "mongo" ? "recovered.archive" : "recovered.dump");
  const format = native ? ["-native", connection.provider === "mongo" ? "mongo" : "postgres"] : [];
  await runTool(dbraftBinary(), ["restore-archive", ...selection, ...format, "-identity", identityPath, "-output", path],
    await backupEnv(connection, dir), signal, "The archive could not be verified and decrypted.");
  return path;
}

export async function downloadArchive(connection: ManagedConnection, dir: string, body: Record<string, unknown>, signal: AbortSignal) {
  return recoverArchive(connection, dir, body, signal);
}

function databaseName(connection: ManagedConnection) {
  return decodeURIComponent(new URL(connection.url).pathname.slice(1));
}

function databaseAddress(connection: ManagedConnection) {
  const url = new URL(connection.url);
  return JSON.stringify([url.hostname, url.port || (connection.provider === "mongo" ? "27017" : "5432"), databaseName(connection)]);
}

const postgresEmpty = `SELECT CASE WHEN
  EXISTS (SELECT FROM pg_namespace WHERE nspname NOT IN ('public','information_schema') AND nspname !~ '^pg_') OR
  EXISTS (SELECT FROM pg_class WHERE relnamespace = to_regnamespace('public')) OR
  EXISTS (SELECT FROM pg_proc WHERE pronamespace = to_regnamespace('public')) OR
  EXISTS (SELECT FROM pg_type WHERE typnamespace = to_regnamespace('public')) OR
  EXISTS (SELECT FROM pg_extension WHERE extname <> 'plpgsql')
  THEN 0 ELSE 1 END`;

export async function restoreDatabase(connection: ManagedConnection, dir: string, body: Record<string, unknown>, signal: AbortSignal) {
  if (typeof body.target !== "string" || body.target === connection.id) throw new RequestError(400, "Select a separate restore database.");
  const target = getManagedConnection(body.target);
  if (databaseAddress(target) === databaseAddress(connection) || (target.provider === "mongo") !== (connection.provider === "mongo")) {
    throw new RequestError(400, "Select a different database using the same database engine.");
  }
  const targetName = databaseName(target);
  if (body.confirmation !== targetName) throw new RequestError(400, "Type the restore database name to continue.");
  const address = databaseAddress(target);
  if (activeRestores.has(address)) throw new RequestError(409, "A restore is already running for this database.");
  activeRestores.add(address);
  try {
    const targetDir = join(dir, "target");
    await mkdir(targetDir, {mode: 0o700});
    const env = await connectionEnv(target, targetDir);
    if (target.provider === "mongo") {
      const configuration = join(targetDir, "mongo.yml");
      const {uri} = JSON.parse(await readFile(configuration, "utf8"));
      const probe = join(targetDir, "empty.js");
      await writeFile(probe, `if (new Mongo(${JSON.stringify(uri)}).getDB(${JSON.stringify(targetName)}).getCollectionNames().length) quit(1);`, {mode: 0o600});
      const checkEmpty = () => runTool("mongosh", ["--nodb", "--norc", "--quiet", "--file", probe], env, signal,
        "MongoDB restore destination must be reachable and empty.");
      await checkEmpty();
      const path = await recoverArchive(connection, dir, body, signal, true);
      await checkEmpty();
      const from = databaseName(connection) + ".*";
      await runTool("mongorestore", ["--config", configuration, "--archive=" + path, "--gzip", "--stopOnError", "--nsInclude", from,
        "--nsFrom", from, "--nsTo", targetName + ".*"], env, signal,
        "MongoDB restore failed. The isolated destination may contain partially restored data.");
    } else {
      const checkEmpty = async () => {
        if (await runTool("psql", ["-XAtw", "-v", "ON_ERROR_STOP=1", "-c", postgresEmpty], env, signal,
          "Restore destination could not be inspected.") !== "1") throw new RequestError(409, "The restore database must be empty.");
      };
      await checkEmpty();
      const path = await recoverArchive(connection, dir, body, signal, true);
      await checkEmpty();
      await runTool("pg_restore", ["--no-password", "--single-transaction", "--exit-on-error", "--no-owner", "--no-privileges",
        "--dbname", targetName, path], env, signal, "PostgreSQL restore failed and its transaction was rolled back.");
    }
  } finally {
    activeRestores.delete(address);
  }
}

export async function streamLocalArchive(path: string, dir: string) {
  const file = await open(path);
  const header = Buffer.alloc(4);
  let size: number;
  try {
    await file.read(header, 0, header.length, 0);
    size = (await file.stat()).size;
  } finally {
    await file.close();
  }
  const filename = header.equals(Buffer.from([0x50, 0x4b, 0x03, 0x04])) ? "database-with-metadata.zip" :
    path.endsWith(".archive") ? "database.archive" : "database.dump";
  const stream = createReadStream(path);
  stream.once("close", () => {void rm(dir, {recursive: true, force: true}).catch(() => {});});
  return new Response(Readable.toWeb(stream) as ReadableStream<Uint8Array>, {headers: {"Content-Type": "application/octet-stream",
    "Content-Disposition": `attachment; filename="${filename}"`,
    "Content-Length": String(size), "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"}});
}
