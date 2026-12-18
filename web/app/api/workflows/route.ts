import {workspaceRoute} from "../../../lib/google-workspace-auth";
import {NextRequest} from "next/server";
import {checkOrigin, failure, json, readBody} from "../../../lib/management-http";
import {continueWorkflow, startWorkflow, workflowInventory} from "../../../lib/workflows";
import {recordAudit} from "../../../lib/audit";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

function getWorkspace() {
  try {
    return json(workflowInventory());
  } catch (error) {
    return failure(error, "Workflow runs are unavailable.");
  }
}

async function postWorkspace(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const body = await readBody(req);
    const result = body.id ? continueWorkflow(body) : startWorkflow(body);
    recordAudit(body.id ? `workflow.${String(body.action || "continue")}` : `workflow.${String(body.kind || "start")}`, result.id, result.source.name);
    return json(result, 202);
  } catch (error) {
    return failure(error, "The workflow could not start.");
  }
}

export const GET = workspaceRoute(getWorkspace);

export const POST = workspaceRoute(postWorkspace);
