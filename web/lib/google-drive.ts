import {createHash, randomBytes} from "node:crypto";
import {dbraftEnv} from "./env";
import type {ManagedStorage} from "./managed-connections";
import {RequestError} from "./request-error";

export const googleCookie = "dbraft_google_drive";
export const googleCallback = "/api/connections/google/callback";
export const googleRemote = "dbraft-google";
export const googleStateLifetime = 600;
export type GoogleState = {state: string; verifier: string; id: string; revision: number; storage: ManagedStorage; expires: number};

export function googleClient() {
  const clientId = dbraftEnv("GOOGLE_CLIENT_ID");
  const secret = dbraftEnv("GOOGLE_CLIENT_SECRET");
  const origin = dbraftEnv("DASHBOARD_ORIGIN", "DASHBOARD_ORIGIN");
  if (!clientId || !/^[A-Za-z0-9_.-]+$/.test(clientId) || !secret || !/^[A-Za-z0-9_-]+$/.test(secret) || !origin) return undefined;
  const url = new URL(origin);
  if (url.origin !== origin || (url.protocol !== "https:" && !["localhost", "127.0.0.1", "[::1]"].includes(url.hostname))) return undefined;
  return {clientId, secret, origin, secure: url.protocol === "https:", redirectURI: origin + googleCallback};
}

export function googleAuthorization(id: string, revision: number, storage: ManagedStorage) {
  const client = googleClient();
  if (!client) throw new RequestError(503, "Google Drive OAuth is not configured on this server.");
  const state: GoogleState = {state: randomBytes(32).toString("base64url"), verifier: randomBytes(32).toString("base64url"),
    storage, id, revision, expires: Date.now() + googleStateLifetime * 1000};
  const query = new URLSearchParams({client_id: client.clientId, redirect_uri: client.redirectURI,
    scope: "https://www.googleapis.com/auth/drive.file", response_type: "code", access_type: "offline", prompt: "consent",
    state: state.state, code_challenge_method: "S256", code_challenge: createHash("sha256").update(state.verifier).digest("base64url")});
  return {url: "https://accounts.google.com/o/oauth2/v2/auth?" + query, state, secure: client.secure};
}

export async function exchangeGoogleCode(code: string, verifier: string, signal: AbortSignal) {
  const client = googleClient();
  if (!client) throw Error("Google OAuth client unavailable");
  const response = await fetch("https://oauth2.googleapis.com/token", {method: "POST", redirect: "error",
    body: new URLSearchParams({code, code_verifier: verifier, grant_type: "authorization_code", client_id: client.clientId,
      client_secret: client.secret, redirect_uri: client.redirectURI}), signal: AbortSignal.any([signal, AbortSignal.timeout(15_000)])});
  if (!response.ok) throw Error("Google code exchange failed");
  const {access_token, refresh_token, expires_in} = await response.json();
  if (typeof access_token !== "string" || !access_token || typeof refresh_token !== "string" || !refresh_token ||
      !Number.isSafeInteger(expires_in) || expires_in < 1 || expires_in > 86400) throw Error("Google did not grant offline access");
  const about = await fetch("https://www.googleapis.com/drive/v3/about?fields=user(permissionId)", {redirect: "error",
    headers: {Authorization: "Bearer " + access_token}, signal: AbortSignal.any([signal, AbortSignal.timeout(12_000)])});
  if (!about.ok) throw Error("Google Drive account lookup failed");
  const {user} = await about.json();
  if (typeof user?.permissionId !== "string" || !user.permissionId) throw Error("Google Drive account could not be identified");
  return {account: user.permissionId, token: JSON.stringify({access_token, refresh_token, token_type: "Bearer",
    expiry: new Date(Date.now() + expires_in * 1000).toISOString()})};
}
