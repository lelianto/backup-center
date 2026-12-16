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

export const primaryButton = "rounded border border-teal-700 bg-teal-700 px-3 py-2 text-white disabled:opacity-45";
export const secondaryButton = "rounded border border-slate-300 px-3 py-2 disabled:opacity-45";
export const field = "rounded border border-slate-300 px-3 py-2";
