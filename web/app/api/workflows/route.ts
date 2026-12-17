import {NextRequest} from "next/server";
import {checkOrigin, failure, json, readBody} from "../../../lib/management-http";
import {continueWorkflow, startWorkflow, workflowInventory} from "../../../lib/workflows";

export const runtime = "nodejs";
export const dynamic = "force-dynamic";

export function GET() {
  try {
    return json(workflowInventory());
  } catch (error) {
    return failure(error, "Workflow runs are unavailable.");
  }
}

export async function POST(req: NextRequest) {
  try {
    checkOrigin(req, "manage");
    const body = await readBody(req);
    return json(body.id ? continueWorkflow(body) : startWorkflow(body), 202);
  } catch (error) {
    return failure(error, "The workflow could not start.");
  }
}
