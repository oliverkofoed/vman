export function dashboardHeaders() {
  const session = sessionStorage.getItem("vman.session");
  return { "X-VMAN": "1", ...(session ? { "X-VMAN-Session": session } : {}) };
}
export async function dashboard(path, body, signal) {
  const res = await fetch("/v1/" + path, {
    signal,
    headers: { ...dashboardHeaders(), "Content-Type": "application/json" },
    ...(body ? { method: "POST", body: JSON.stringify(body) } : {}),
  });
  const data = await res.json();
  if (!res.ok) throw Error(data.error || "Request failed");
  return data;
}
