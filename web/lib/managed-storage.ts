import {execFile} from "node:child_process";
import {mkdtemp, readFile, rm, writeFile} from "node:fs/promises";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {promisify} from "node:util";
import {dbraftEnv} from "./env";
import type {ManagedConnection, ManagedStorage} from "./managed-connections";
import {serverToolEnv} from "./managed-tools";
import {RequestError} from "./request-error";
import {googleClient, googleRemote} from "./google-drive";
import {googleWorkspaces} from "./workspace-context";

const exec = promisify(execFile);
const remoteName = /^[A-Za-z0-9_-]{1,64}$/;

export function rcloneEnv(): NodeJS.ProcessEnv {
  if (googleWorkspaces()) return {...serverToolEnv(), RCLONE_CONFIG: "/dev/null"};
  return {...serverToolEnv(), RCLONE_CONFIG: dbraftEnv("RCLONE_CONFIG") || process.env.RCLONE_CONFIG};
}

export async function storageEnv(storage: ManagedStorage, dir: string) {
  const env = rcloneEnv();
  if (storage.google) {
    const client = googleClient();
    if (!client) throw new RequestError(503, "Google Drive OAuth is not configured on this server.");
    const file = join(dir, "rclone.conf");
    await writeFile(file, `[${googleRemote}]\ntype = drive\nscope = drive.file\nclient_id = ${client.clientId}\nclient_secret = ${client.secret}\ntoken = ${storage.google.token}\n`,
      {mode: 0o600, flag: "wx"});
    env.RCLONE_CONFIG = file;
  } else if (storage.s3) {
    const file = join(dir, "rclone.conf");
    await writeFile(file, s3Config(storage.s3), {mode: 0o600, flag: "wx"});
    env.RCLONE_CONFIG = file;
  } else if (googleWorkspaces()) {
    throw new RequestError(409, "Choose storage with credentials for this workspace.");
  }
  return env;
}

export async function driveFolderURL(storage: ManagedStorage | undefined, signal: AbortSignal) {
  if (!storage || storage.s3) return null;
  const [remote, path] = storage.destination.split(":");
  if (!remoteName.test(remote) || !path || !/^[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/.test(path)) return null;
  const dir = await mkdtemp(join(tmpdir(), "dbraft-drive-folder-"));
  try {
    const env = await storageEnv(storage, dir);
    const opts = {env, signal, timeout: 12_000, maxBuffer: 65_536};
    if (!storage.google) {
      const {stdout} = await exec("rclone", ["listremotes", "--long"], opts);
      if (!stdout.split(/\r?\n/).some(line => {
        const [name, type] = line.trim().split(/\s+/);
        return name === remote + ":" && type === "drive";
      })) return null;
    }
    const parts = path.split("/");
    const name = parts.pop()!;
    const parent = `${remote}:${parts.join("/")}`;
    // Listing the parent returns the existing folder ID without creating a shared link.
    const {stdout} = await exec("rclone", ["lsjson", "--dirs-only", "--max-depth", "1", "--include", `/${name}/`, "--", parent], opts);
    const folders = (JSON.parse(stdout) as Array<{Name: string; ID?: string; IsDir?: boolean}>)
      .filter(item => item.Name === name && item.IsDir);
    const id = folders.length === 1 ? folders[0].ID : undefined;
    return id && /^[A-Za-z0-9_-]{1,200}$/.test(id) ? `https://drive.google.com/drive/folders/${id}` : null;
  } finally {
    await rm(dir, {recursive: true, force: true});
  }
}

export async function storageRemotes(signal: AbortSignal) {
  if (googleWorkspaces()) return [];
  const {stdout} = await exec("rclone", ["listremotes"], {env: rcloneEnv(), signal, timeout: 10_000, maxBuffer: 32_768});
  return stdout.split(/\r?\n/).flatMap(line => line.endsWith(":") && remoteName.test(line.slice(0, -1)) ? [line.slice(0, -1)] : []);
}

export async function storageRemoteBackends(signal: AbortSignal) {
  if (googleWorkspaces()) return {};
  const {stdout} = await exec("rclone", ["listremotes", "--long"], {env: rcloneEnv(), signal, timeout: 1500, maxBuffer: 65536});
  return Object.fromEntries(stdout.split(/\r?\n/).flatMap(line => {
    const [remote, backend] = line.trim().split(/\s+/);
    const name = remote.endsWith(":") ? remote.slice(0, -1).toLowerCase() : "";
    return remoteName.test(name) && /^[a-z0-9_-]{1,40}$/.test(backend ?? "") ? [[name, backend]] : [];
  }));
}

export function storageSelection(input: Record<string, unknown>, connection: ManagedConnection, remote: string): ManagedStorage {
  const {folder, recipient} = input;
  if (typeof folder !== "string" || !/^[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/.test(folder) || folder.length > 240) {
    throw new RequestError(400, "Enter a relative destination folder with letters, digits, hyphens or underscores.");
  }
  if (typeof recipient !== "string" || !/^age1[023456789acdefghjklmnpqrstuvwxyz]{58}$/.test(recipient)) {
    throw new RequestError(400, "Enter a public age recipient.");
  }
  const storage = {destination: `${remote}:${folder}/${connection.id}`, recipient};
  if (connection.storage && (connection.storage.destination !== storage.destination || connection.storage.recipient !== recipient)) {
    throw new RequestError(409, "This connection already has a backup destination. Use a separate connection to keep its original recovery points accessible.");
  }
  return storage;
}

export async function validateRecipient(recipient: string, signal: AbortSignal) {
  try {
    await new Promise<void>((resolve, reject) => {
      const child = execFile("age", ["--encrypt", "--recipient", recipient], {env: serverToolEnv(), signal, timeout: 10_000, maxBuffer: 32768},
        error => error ? reject(error) : resolve());
      child.stdin?.end();
    });
  } catch (error) {
    if ((error as NodeJS.ErrnoException).code === "ENOENT") throw new RequestError(503, "The age tool is missing on the worker.");
    throw new RequestError(400, "The age recipient could not encrypt a test value.");
  }
}

export async function createAgeIdentity(signal: AbortSignal) {
  const dir = await mkdtemp(join(tmpdir(), "dbraft-age-"));
  const file = join(dir, "identity.txt");
  try {
    const options = {env: serverToolEnv(), signal, timeout: 10_000, maxBuffer: 8_192};
    await exec("age-keygen", ["-o", file], options);
    const {stdout} = await exec("age-keygen", ["-y", file], options);
    return {recipient: stdout.trim(), identity: await readFile(file, "utf8")};
  } finally {
    await rm(dir, {recursive: true, force: true});
  }
}

export async function checkStorage(destination: string, signal: AbortSignal, env = rcloneEnv()) {
  try {
    await exec("rclone", ["mkdir", "--", destination], {env, signal, timeout: 15_000, maxBuffer: 32768});
  } catch {
    throw new RequestError(422, "The worker could not create the backup folder. Check remote access and write permissions.");
  }
}

export const s3Remote = "dbraft-s3";

export function s3Storage(input: Record<string, unknown>, connection: ManagedConnection) {
  if (connection.storage && !connection.storage.s3) throw new RequestError(409, "This database already has a backup destination.");
  const {bucket, folder, region, accessKey, secretKey, sessionToken} = input;
  const credential = (value: unknown): value is string => typeof value === "string" && /^[\x21-\x7e]{1,4096}$/.test(value);
  if (typeof bucket !== "string" || !/^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$/.test(bucket) ||
      typeof folder !== "string" || typeof region !== "string" || !/^[a-z0-9-]{1,40}$/.test(region) ||
      !credential(accessKey) || !credential(secretKey) || (sessionToken && !credential(sessionToken))) {
    throw new RequestError(400, "Enter an S3 bucket, region, and valid credentials.");
  }
  let endpoint: string | undefined;
  if (input.endpoint) {
    try {
      if (typeof input.endpoint !== "string" || input.endpoint.length > 256) throw Error();
      const url = new URL(input.endpoint);
      const hosts = (dbraftEnv("S3_ENDPOINT_HOSTS") || "").split(",").map(host => host.trim().toLowerCase());
      if (url.protocol !== "https:" || !hosts.includes(url.host) || url.pathname !== "/" || url.search || url.hash || url.username || url.password) throw Error();
      endpoint = url.origin;
    } catch {
      throw new RequestError(400, "Use an approved HTTPS S3-compatible endpoint.");
    }
  }
  if (connection.storage?.s3 && connection.storage.s3.endpoint !== endpoint) {
    throw new RequestError(409, "Use the same endpoint to rotate storage credentials.");
  }
  const storage = storageSelection({...input, folder: bucket + "/" + folder}, connection, s3Remote);
  return {...storage, s3: {region, endpoint, key: accessKey, secret: secretKey, session: typeof sessionToken === "string" ? sessionToken : undefined}};
}

export function s3Config(storage: NonNullable<ManagedStorage["s3"]>) {
  return [
    `[${s3Remote}]`, "type = s3", `provider = ${storage.endpoint ? "Other" : "AWS"}`, "env_auth = false", "no_check_bucket = true",
    `region = ${storage.region}`, `access_key_id = ${storage.key}`, `secret_access_key = ${storage.secret}`,
    ...(storage.endpoint ? [`endpoint = ${storage.endpoint}`] : []), ...(storage.session ? [`session_token = ${storage.session}`] : []), "",
  ].join("\n");
}

export async function checkS3Bucket(destination: string, signal: AbortSignal, env: NodeJS.ProcessEnv) {
  try {
    await exec("rclone", ["lsf", "--max-depth", "1", "--include", "/dbraft-connection-probe", "--", destination.split("/")[0]],
      {env, signal, timeout: 15_000, maxBuffer: 32_768});
  } catch {
    throw new RequestError(422, "The S3 bucket could not be reached with these credentials.");
  }
}
