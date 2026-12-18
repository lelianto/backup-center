import {createRemoteJWKSet, jwtVerify} from "jose";
import {NextRequest, NextResponse} from "next/server";
import {accountsDatabaseEnabled, type GoogleAccountIdentity, syncWorkspaceAccount} from "./account-store";
import {googleWorkspaces, provisionWorkspace, withWorkspace} from "./workspace-context";

const googleKeys = createRemoteJWKSet(new URL("https://www.googleapis.com/oauth2/v3/certs"));

export async function googleIdentity(headers: Pick<Headers, "get">): Promise<GoogleAccountIdentity | undefined> {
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
    if (payload.sub && payload.sub.length <= 255 && payload.email_verified === true) {
      return {
        sub: payload.sub,
        email: typeof payload.email === "string" ? payload.email : "",
        name: typeof payload.name === "string" ? payload.name : "",
        picture: typeof payload.picture === "string" ? payload.picture : "",
      };
    }
  } catch {
    // Verification is required. An unavailable verifier does not grant access.
  }
}

export async function googleSubject(headers: Pick<Headers, "get">) {
  return (await googleIdentity(headers))?.sub;
}

export function workspaceRoute<Args extends unknown[]>(handler: (req: NextRequest, ...args: Args) => Response | Promise<Response>) {
  return async (req: NextRequest, ...args: Args) => {
    if (!googleWorkspaces()) return handler(req, ...args);
    const identity = await googleIdentity(req.headers);
    if (!identity) return NextResponse.json({error: "Google authentication required."}, {status: 401, headers: {"Cache-Control": "no-store"}});
    let workspace: string;
    try {
      workspace = provisionWorkspace(identity.sub);
    } catch {
      return NextResponse.json({error: "Workspace storage is unavailable."}, {status: 503, headers: {"Cache-Control": "no-store"}});
    }
    if (accountsDatabaseEnabled()) {
      try {
        await syncWorkspaceAccount(workspace, identity);
      } catch {
        return NextResponse.json({error: "Workspace account registry is unavailable."}, {status: 503, headers: {"Cache-Control": "no-store"}});
      }
    }
    return withWorkspace(workspace, () => handler(req, ...args));
  };
}
