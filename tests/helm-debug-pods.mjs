import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { parseAllDocuments } from "../web/node_modules/yaml/dist/index.js";

const base = ["template", "test", "charts/connection-master", "--namespace", "diagnostics", "--set", "allowedNamespaces={team-a,team-b}", "--set", "auth.existingSecret=local-auth"];
const image = { id: "curl-debug", displayName: "curl Debug", image: "registry.example.org/curl:0.1.0", shell: ["/bin/sh"] };
const render = (config = {}) => parseAllDocuments(execFileSync("helm", [...base, "--set-json", `debugPods=${JSON.stringify({ enabled: false, maxLifetimeSeconds: 7200, cleanupAfterSeconds: 300, imagePullSecrets: [], images: [], ...config })}`], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] })).map(d => d.toJS());
const rules = docs => docs.filter(d => d.kind === "Role").flatMap(d => d.rules);
const disabled = render();
assert(!rules(disabled).some(r => r.resources.includes("pods/exec")));
const enabled = render({ enabled: true, images: [image], imagePullSecrets: [{ name: "registry" }] });
const roleRules = rules(enabled);
assert(roleRules.some(r => r.resources.includes("pods/exec") && r.verbs.join() === "create"));
assert(roleRules.some(r => r.resources.includes("jobs") && r.verbs.includes("list")));
assert(!roleRules.some(r => r.resources.includes("pods") && r.verbs.some(v => ["create", "delete", "patch"].includes(v))));
assert(!roleRules.some(r => r.resources.includes("secrets")));
assert.deepEqual(enabled.filter(d => d.kind === "ClusterRole"), disabled.filter(d => d.kind === "ClusterRole"));
const env = Object.fromEntries(enabled.find(d => d.kind === "Deployment").spec.template.spec.containers[0].env.map(e => [e.name, e.value]));
assert.equal(env.DEBUG_PODS_INSTALLATION, "diagnostics/test");
assert.equal(JSON.parse(env.DEBUG_PODS_CONFIG).images[0].image, image.image);
assert.doesNotThrow(() => render({ enabled: true, images: [] }));
for (const config of [
  { maxLifetimeSeconds: 0 }, { maxLifetimeSeconds: -1 }, { maxLifetimeSeconds: 1.5 },
  { cleanupAfterSeconds: -1 }, { cleanupAfterSeconds: 0.1 }, { enabled: "true" },
  { images: [image, image] }, { images: [{ ...image, id: "bad/id" }] },
  { images: [{ ...image, shell: [] }] }, { images: [{ ...image, image: "" }] },
  { images: [{ ...image, displayName: " " }] }, { images: [{ ...image, image: "a b" }] },
  { images: [{ ...image, arbitraryPod: {} }] }, { imagePullSecrets: [{ name: "bad/name" }] },
]) assert.throws(() => render(config), `accepted ${JSON.stringify(config)}`);
console.log("Debug Pod Helm rendering and validation checks passed.");
