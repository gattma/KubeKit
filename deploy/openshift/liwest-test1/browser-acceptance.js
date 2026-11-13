// Paste this complete expression into the console of each authenticated KubeKit
// browser profile. It returns a sanitized report and creates no probe Jobs.
await (async () => {
  if (location.origin !== "https://kubekit-liwest-debugging.apps.c-liwest-test1.ocp.liwest.at")
    throw new Error("Open the intended KubeKit HTTPS page first.");
  const configured = [
    "hsm-connector-vprod-100", "merkurbooster-vprod-100",
    "workitem-routing-vprod-100", "ktpweb-vprod-100", "ems-acs-vprod-100",
  ];
  const expected = new Map([
    ["marko.gattringer@gepardec.com", configured],
    ["gepa-mgattringer1", configured],
  ]);
  const report = { user: "", namespaces: [], checks: [], historyIds: [], notes: [] };
  const check = (name, pass, detail = "") =>
    report.checks.push({ name, result: pass ? "PASS" : "FAIL", detail });
  const request = (path, init = {}) => fetch(path, {
    ...init, credentials: "same-origin", cache: "no-store",
  });
  const status = async (name, path, expectedStatus, init = {}) => {
    const response = await request(path, init);
    check(name, response.status === expectedStatus, `${response.status}; expected ${expectedStatus}`);
    // Never parse or print private-key responses, even on a regression.
    await response.body?.cancel();
  };
  const sessionResponse = await request("/api/auth/session");
  if (sessionResponse.status !== 200)
    throw new Error(`Session check failed (${sessionResponse.status}); authenticate first.`);
  const session = await sessionResponse.json();
  report.user = session.username;
  check("OpenShift session", session.provider === "openshift");
  if (session.provider !== "openshift")
    throw new Error("Use an OpenShift session; this check does not exercise local administrator key access.");
  check("No decryption capability", session.canDecrypt === false);

  const nsResponse = await request("/api/namespaces");
  if (nsResponse.status !== 200)
    throw new Error(`Namespace check failed (${nsResponse.status}).`);
  report.namespaces = (await nsResponse.json()).namespaces;
  if (!Array.isArray(report.namespaces)) throw new Error("Invalid namespace response.");
  const visible = new Set(report.namespaces);
  check("Namespace upper bound", report.namespaces.every(n => configured.includes(n)));
  const reference = expected.get(session.username);
  if (reference) {
    check("Matches independent Projects API reference",
      JSON.stringify([...visible].sort()) === JSON.stringify([...reference].sort()));
  } else {
    report.notes.push("No independent reference recorded for this identity; compare with its own OpenShift project list.");
  }

  for (const namespace of [...configured, "kube-system"]) {
    const allowed = visible.has(namespace);
    const prefix = `/api/namespaces/${encodeURIComponent(namespace)}`;
    await status(`${namespace}: services`, `${prefix}/services`, allowed ? 200 : 403);
    await status(`${namespace}: pod labels`, `${prefix}/pods`, allowed ? 200 : 403);
    if (!allowed) {
      await status(`${namespace}: denied test submission`, "/api/tests", 403, {
        method: "POST", headers: { "Content-Type": "application/json" },
        // Invalid URL prevents a Job even if namespace authorization regresses.
        body: JSON.stringify({ namespace, url: "invalid-authz-check-url" }),
      });
    }
  }
  await status("Private controller keys denied", "/api/sealed-secrets/keys", 403);
  await status("Public certificates accessible", "/api/sealed-secrets/certificates", 200);

  const historyResponse = await request("/api/tests");
  check("History accessible", historyResponse.status === 200);
  if (historyResponse.ok) {
    const items = await historyResponse.json();
    check("History contains only visible source namespaces",
      Array.isArray(items) && items.every(item => visible.has(item.request?.namespace)));
    if (Array.isArray(items))
      report.historyIds = items.slice(0, 10).map(item => ({ id: item.id, namespace: item.request.namespace }));
  }
  const topologyResponse = await request("/api/network-policy-topology");
  check("Topology accessible", topologyResponse.status === 200);
  if (topologyResponse.ok) {
    const topology = await topologyResponse.json();
    check("Topology nodes limited to visible namespaces",
      Array.isArray(topology.namespaces) && topology.namespaces.every(n => visible.has(n.name)));
    check("Topology edges limited to visible namespaces",
      Array.isArray(topology.connections) && topology.connections.every(c => visible.has(c.source) && visible.has(c.target)));
  }
  const inventoryResponse = await request("/api/sealed-secrets");
  check("SealedSecrets inventory accessible", inventoryResponse.status === 200);
  if (inventoryResponse.ok) {
    const inventory = await inventoryResponse.json();
    check("Inventory objects and errors limited to visible namespaces",
      Array.isArray(inventory.items) && Array.isArray(inventory.errors) &&
      inventory.items.every(item => visible.has(item.metadata?.namespace)) &&
      inventory.errors.every(error => visible.has(error.namespace)));
  }
  if (!configured.some(n => !visible.has(n)))
    report.notes.push("Personal namespace isolation NOT tested: this identity sees every configured namespace. kube-system tests only the installation upper bound.");
  report.notes.push("Cross-profile test IDs, real job execution, rights revocation, local administrator recovery and rollback need separate checks.");
  report.notes.push("Only copy this report; do not copy network headers, cookies, OAuth codes, or tokens.");
  return JSON.stringify(report, null, 2);
})();
