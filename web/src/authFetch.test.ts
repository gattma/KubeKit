import assert from "node:assert/strict";
import test from "node:test";
import { accessChangedEvent, advanceAuthEpoch, authFetch, sessionExpiredEvent, setAccessVersion } from "./authFetch";

test("authorization changes discard responses and notify the auth gate", async () => {
  const events = new EventTarget();
  Object.defineProperty(globalThis, "window", { value: events, configurable: true });
  const originalFetch = globalThis.fetch;
  try {
    setAccessVersion("old");
    let changes = 0;
    let expired = 0;
    events.addEventListener(accessChangedEvent, () => changes++);
    events.addEventListener(sessionExpiredEvent, () => expired++);
    globalThis.fetch = async () => new Response("{}", { headers: { "X-KubeKit-Access-Version": "new" } });
    await assert.rejects(authFetch("/api/tests"), /erneut geprüft/);
    assert.equal(changes, 1);
    for (const status of [403, 503]) {
      globalThis.fetch = async () => new Response("{}", { status });
      await assert.rejects(authFetch("/api/tests"));
    }
    assert.equal(changes, 3);
    globalThis.fetch = async () => new Response("{}", { status: 401 });
    await authFetch("/api/tests");
    assert.equal(expired, 1);
    globalThis.fetch = async () => { advanceAuthEpoch(); return new Response("{}"); };
    await assert.rejects(authFetch("/api/tests"), /vorherigen Sitzung/);
    assert.equal(changes, 3);
  } finally { globalThis.fetch = originalFetch; }
});
