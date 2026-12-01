export type Obj = Record<string, any>;
let portalLocked = false;
export function lockPortal() {
  document.documentElement.style.visibility = "hidden";
  document.title = "栖站";
  // Concurrent polling can return several 401s while navigation is in flight.
  // Replacing the location again aborts the first navigation in Chromium.
  if (portalLocked) return;
  portalLocked = true;
  location.replace("/");
}
export const tab = crypto.randomUUID();
export async function api(path: string, body?: unknown): Promise<any> {
  const response = await fetch("/codex/api/" + path, {
    method: body === undefined ? "GET" : "POST",
    credentials: "same-origin",
    cache: "no-store",
    headers: body === undefined ? {} : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal: AbortSignal.timeout(50000),
  });
  if (response.status === 401) lockPortal();
  const data = await response.json();
  if (!response.ok)
    throw new Error(data.error || `请求失败 (${response.status})`);
  return data;
}
export async function rpc(
  device: string,
  method: string,
  params: Obj = {},
  command: string = crypto.randomUUID(),
): Promise<Obj> {
  const data = await api("rpc", {
    device,
    command,
    tab,
    rpc: { method, params },
  });
  if (data.error) throw new Error(data.error.message);
  return data.result || {};
}
