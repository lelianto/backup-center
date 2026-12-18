import {workspaceRoute} from "../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {addManagedConnection, connectionSummary, dashboardCapabilities, deleteManagedConnection, getManagedConnection, managedConnections, managedEnabled, parseConnection, updateManagedConnection} from "../../../lib/managed-connections";
import {recordAudit} from "../../../lib/audit";
import {checkOrigin, failure, json, readBody} from "../../../lib/management-http";
import {testConnection} from "../../../lib/managed-tools";
import {RequestError} from "../../../lib/request-error";
import {changeManagedWorker} from "../../../lib/managed-worker";
import {configuredDatabases} from "../../../lib/databases";
import {storageRemoteBackends} from "../../../lib/managed-storage";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

async function getWorkspace(req: NextRequest) {
  try {
    const connections = managedConnections().map(connectionSummary);
    const workers = configuredDatabases().map(({id, name, type}) => ({id, name, provider: type}));
    const backends = managedEnabled()
      ? await storageRemoteBackends(req.signal).catch(() => ({})) : {};
    return json({enabled: managedEnabled(), connections, workers, backends, capabilities: dashboardCapabilities()});
  } catch (error) {
    return failure(error, "Connection settings unavailable");
  }
}

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    if (!managedEnabled()) throw new RequestError(503, "Connection management has not been enabled on the server.");
    const body = await readBody(req);
    if (body.action === "delete") {
      const connection = getManagedConnection(typeof body.id === "string" ? body.id : "");
      if (body.confirmation !== connection.name) throw new RequestError(400, "Type the connection name to delete it.");
      await changeManagedWorker(connection, () => deleteManagedConnection(connection));
      recordAudit("connection.delete", connection.id, `${connection.provider} ${connection.name}`);
      return json({deleted: true, id: connection.id});
    }
    if (body.action === "duplicate") {
      const previous = getManagedConnection(typeof body.id === "string" ? body.id : "");
      const settings = parseConnection({name: body.name, provider: previous.provider, connectionURL: previous.url, ca: previous.ca});
      await testConnection(settings, req.signal);
      const created = addManagedConnection(settings);
      recordAudit("connection.duplicate", created.id, `${created.provider} ${created.name}`);
      return json({connection: connectionSummary(created)}, 201);
    }
    if (body.action !== "create" && body.action !== "test" && body.action !== "update") throw new RequestError(400, "Unknown connection action");
    const settings = parseConnection(body);
    if (body.action === "update") {
      const connection = getManagedConnection(typeof body.id === "string" ? body.id : "");
      const current = new URL(connection.url);
      const replacement = new URL(settings.url);
      if (settings.provider !== connection.provider || current.host !== replacement.host || current.pathname !== replacement.pathname ||
          current.protocol !== replacement.protocol) {
        throw new RequestError(400, "Add a separate connection to target another database.");
      }
      settings.ca ??= connection.ca;
      await testConnection(settings, req.signal);
      const update = () => updateManagedConnection(connection, {name: settings.name, url: settings.url, ca: settings.ca});
      const saved = connection.url !== settings.url || connection.ca !== settings.ca ? await changeManagedWorker(connection, update) : update();
      recordAudit("connection.update", saved.id, `${saved.provider} ${saved.name}`);
      return json({connection: connectionSummary(saved)});
    }
    await testConnection(settings, req.signal);
    if (body.action === "test") return json({connected: true});
    const created = addManagedConnection(settings);
    recordAudit("connection.create", created.id, `${created.provider} ${created.name}`);
    return json({connection: connectionSummary(created)}, 201);
  } catch (error) {
    return failure(error, "Connection settings could not be saved");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
