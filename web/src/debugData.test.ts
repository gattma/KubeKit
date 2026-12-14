import assert from "node:assert/strict";
import test from "node:test";
import { DebugData } from "./debugData";

const config = "/api/debug-pods/config";
const namespaces = "/api/namespaces";
const inventory = "/api/debug-pods";
const images = ["one", "two"].map(id => ({ id, displayName: "Tool", image: id }));
function response(url: string) {
  if (url === config) return Response.json({ enabled: true, images });
  if (url === namespaces) return Response.json({ namespaces: ["team"] });
  return Response.json({ items: [], errors: {} });
}
function deferred() {
  let resolve!: (value: Response) => void;
  const promise = new Promise<Response>(done => { resolve = done; });
  return { promise, resolve };
}

test("navigation shares parallel reads and caches empty inventory", async t => {
  const cfg = deferred(), ns = deferred();
  const calls: string[] = [];
  t.mock.method(globalThis, "fetch", async (url: string) => {
    calls.push(url);
    return url === config ? cfg.promise : url === namespaces ? ns.promise : response(url);
  });
  const data = new DebugData();
  const first = data.ensureLoaded();
  data.ensureLoaded();
  assert.deepEqual(calls, [config, namespaces]);
  cfg.resolve(response(config));
  await new Promise(done => setImmediate(done));
  assert.deepEqual(calls, [config, namespaces, inventory]);
  ns.resolve(response(namespaces));
  await first;
  await data.ensureLoaded();
  assert.equal(calls.length, 3);
  assert.ok(data.snapshot().updated);
  assert.deepEqual(data.snapshot().inventory.items, []);
});

test("session disposal discards late results and a new session loads independently", async t => {
  const pending = deferred();
  let previous = true;
  t.mock.method(globalThis, "fetch", async (url: string) => url === inventory && previous ? pending.promise : response(url));
  const old = new DebugData();
  const first = old.ensureLoaded();
  await new Promise(done => setImmediate(done));
  old.dispose();
  pending.resolve(Response.json({ items: [{ id: "old" }], errors: {} }));
  await first;
  assert.equal(old.snapshot().updated, undefined);
  previous = false;
  const next = new DebugData();
  await next.ensureLoaded();
  assert.ok(next.snapshot().updated);
  assert.deepEqual(next.snapshot().inventory.items, []);
});

test("disabled config clears inventory and skips further reads", async t => {
  const calls: string[] = [];
  t.mock.method(globalThis, "fetch", async (url: string) => {
    calls.push(url);
    return url === config ? Response.json({ enabled: false }) : response(url);
  });
  const data = new DebugData();
  await data.ensureLoaded();
  await data.ensureLoaded();
  assert.equal(data.snapshot().config?.enabled, false);
  assert.deepEqual(calls, [config, namespaces]);
});

test("actions refresh once on success, retain valid IDs and recover after errors", async t => {
  const calls: string[] = [];
  let fail = false;
  let catalog = images;
  t.mock.method(globalThis, "fetch", async (url: string, init: RequestInit) => {
    if (init.method === "POST") {
      assert.deepEqual(JSON.parse(String(init.body)), { namespace: "team", imageId: "two" });
      return fail ? Response.json({ error: "failed" }, { status: 500 }) : Response.json({});
    }
    calls.push(url);
    return url === config ? Response.json({ enabled: true, images: catalog }) : response(url);
  });
  const data = new DebugData();
  await data.ensureLoaded();
  data.select({ imageId: "two" });
  fail = true;
  await data.launch();
  assert.equal(data.snapshot().actionError?.text, "failed");
  assert.equal(calls.length, 3);
  fail = false;
  await data.launch();
  assert.equal(data.snapshot().imageId, "two");
  assert.equal(calls.length, 6);
  const deletion = deferred();
  const action = data.action("inventory", async () => { await deletion.promise; });
  data.ensureLoaded();
  assert.equal(calls.length, 6);
  catalog = images.slice(0, 1);
  deletion.resolve(response(inventory));
  await action;
  assert.equal(calls.length, 9);
  assert.equal(data.snapshot().imageId, "one");
  catalog = [];
  await data.refresh();
  await data.launch();
  assert.equal(data.snapshot().imageId, "");
  assert.equal(calls.length, 12);
});
