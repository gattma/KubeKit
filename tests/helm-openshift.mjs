import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { parseAllDocuments } from "../web/node_modules/yaml/dist/index.js";

const base = ["template", "test", "charts/connection-master", "--set", "allowedNamespaces={team-a,team-b}", "--set", "auth.existingSecret=local-auth"];
const enabled = ["--set", "auth.openshift.enabled=true", "--set", "auth.openshift.publicURL=https://kubekit.example.com", "--set", "auth.openshift.oauthURL=https://oauth.example.com", "--set", "auth.openshift.clientID=kubekit", "--set", "auth.openshift.existingSecret=oauth-auth", "--set", "auth.openshift.allowedGroups={admins}"];
const render = (args = []) => parseAllDocuments(execFileSync("helm", [...base, ...args], { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] })).map(d => d.toJS());
const pod = docs => docs.find(d => d.kind === "Deployment").spec.template.spec;

const plain = render();
assert(!JSON.stringify(plain).includes("AUTH_OPENSHIFT"));
assert(!pod(plain).volumes.some(v => v.name.startsWith("openshift")));
assert(!plain.some(d => ["OAuthClient", "Route", "Ingress"].includes(d.kind)));
const configured = render([...enabled, "--set", "auth.openshift.caSecret=oauth-ca", "--set", "auth.openshift.clientSecretKey=custom", "--set", "auth.openshift.pkce=true"]);
const spec = pod(configured);
assert.equal(spec.volumes.find(v => v.name === "openshift-auth").secret.secretName, "oauth-auth");
assert.deepEqual(spec.volumes.find(v => v.name === "openshift-auth").secret.items, [{ key: "custom", path: "clientSecret" }]);
assert.equal(spec.volumes.find(v => v.name === "openshift-ca").secret.secretName, "oauth-ca");
const env = Object.fromEntries(spec.containers[0].env.map(e => [e.name, e.value]));
assert.equal(env.AUTH_OPENSHIFT_ALLOWED_GROUPS, '["admins"]');
assert.equal(env.AUTH_OPENSHIFT_PKCE, "true");
assert(!spec.containers[0].env.some(e => e.name.includes("CLIENT_SECRET")));
for (const override of [
  "auth.openshift.publicURL=http://insecure", "auth.openshift.publicURL=https://host/path",
  "auth.openshift.oauthURL=https://user:password@host", "auth.openshift.clientID=",
  "auth.openshift.existingSecret=", "auth.openshift.allowedGroups={}",
  "auth.allowInsecureHttp=true", "auth.existingSecret=", "auth.openshift.clientSecretKey=",
]) {
  assert.throws(() => render([...enabled, "--set", override]), `accepted invalid value: ${override}`);
}
assert.throws(() => render(["--set", "auth.openshift.enabled=true"]));
console.log("OpenShift Helm rendering checks passed.");
