export function databaseURL(path: string, database: string, params?: Record<string, string>) {
  return path + "?" + new URLSearchParams({database, ...params});
}

export async function dashboardRequest<T>(url: string, body?: object): Promise<T> {
  const response = await fetch(url, body ? {
    method: "POST",
    headers: {"Content-Type": "application/json", "x-backup-action": "manage"},
    body: JSON.stringify(body),
  } : {cache: "no-store"});
  const data = await response.json();
  if (!response.ok) throw Error(data.error || "Request failed");
  return data;
}

export const primaryButton = "control-button control-primary";
export const secondaryButton = "control-button control-secondary";
export const dangerButton = "control-button control-danger";
export const field = "control-field";
