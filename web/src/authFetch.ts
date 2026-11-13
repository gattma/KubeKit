export const sessionExpiredEvent = "kubekit-session-expired";
export const accessChangedEvent = "kubekit-access-changed";
let epoch = 0;
let accessVersion = "";
export function setAccessVersion(version: string) {
  accessVersion = version;
}
export function advanceAuthEpoch() {
  epoch++;
}
export async function authFetch(input: RequestInfo | URL, init?: RequestInit) {
  const started = epoch;
  const response = await fetch(input, { ...init, credentials: "same-origin" });
  if (started !== epoch)
    throw new Error("Anfrage gehört zu einer vorherigen Sitzung.");
  const version = response.headers.get("X-KubeKit-Access-Version");
  if (
    (version && accessVersion && version !== accessVersion) ||
    response.status === 403 ||
    response.status === 503
  ) {
    advanceAuthEpoch();
    window.dispatchEvent(new Event(accessChangedEvent));
    throw new Error("Zugriffsrechte werden erneut geprüft.");
  }
  if (response.status === 401 && started === epoch)
    window.dispatchEvent(new Event(sessionExpiredEvent));
  return response;
}
