import {createRemoteJWKSet, jwtVerify} from "jose";
import {NextRequest, NextResponse} from "next/server";
import {googleWorkspaces, provisionWorkspace, withWorkspace} from "./workspace-context";

const googleKeys = createRemoteJWKSet(new URL("https://www.googleapis.com/oauth2/v3/certs"));

export async function googleSubject(headers: Pick<Headers, "get">) {
  const audience = process.env.DBRAFT_GOOGLE_LOGIN_CLIENT_ID;
  const bearer = headers.get("authorization");
  if (!audience || !bearer?.startsWith("Bearer ") || bearer.length > 8192) return undefined;
  try {
    const {payload} = await jwtVerify(bearer.slice(7), googleKeys, {
      issuer: ["https://accounts.google.com", "accounts.google.com"],
      audience,
      algorithms: ["RS256"],
      requiredClaims: ["sub", "exp", "iat"],
    });
    if (payload.sub && payload.sub.length <= 255 && payload.email_verified === true) return payload.sub;
  } catch {
    // Verification is required. An unavailable verifier does not grant access.
  }
}

export function workspaceRoute<Args extends unknown[]>(handler: (req: NextRequest, ...args: Args) => Response | Promise<Response>) {
  return async (req: NextRequest, ...args: Args) => {
    if (!googleWorkspaces()) return handler(req, ...args);
    const subject = await googleSubject(req.headers);
    if (!subject) return NextResponse.json({error: "Google authentication required."}, {status: 401, headers: {"Cache-Control": "no-store"}});
    let workspace: string;
    try {
      workspace = provisionWorkspace(subject);
    } catch {
      return NextResponse.json({error: "Workspace storage is unavailable."}, {status: 503, headers: {"Cache-Control": "no-store"}});
    }
    return withWorkspace(workspace, () => handler(req, ...args));
  };
}
