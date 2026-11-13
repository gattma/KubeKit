// Run via TestDebugClusterAcceptance after npm run build. Playwright is supplied
// by KUBEKIT_PLAYWRIGHT_MODULE; it is not a production dependency.
import assert from "node:assert/strict";
const { chromium } = await import(process.env.KUBEKIT_PLAYWRIGHT_MODULE);
const browser = await chromium.launch({ executablePath: process.env.KUBEKIT_CHROME || "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", headless: true });
let page;
const frames = [];
try {
  const context = await browser.newContext({ viewport: { width: 1440, height: 1100 } });
  page = await context.newPage();
  const errors = [];
  let expectedHttpError = false;
  page.on("websocket", ws => {
    ws.on("framereceived", event => {
      const f = JSON.parse(String(event.payload));
      frames.push(f.type === "output" ? Buffer.from(f.data, "base64").toString() : f.type);
      if (frames.length > 30) frames.shift();
    });
  });
  const ready = async () => {
    await page.locator(".xterm-helper-textarea").focus();
    await page.waitForFunction(() => document.querySelector(".xterm-rows")?.textContent.trimEnd().endsWith("$"));
    // BusyBox finishes its cursor-position handshake after drawing the prompt.
    await page.waitForTimeout(100);
  };
  page.on("pageerror", e => errors.push(e.message));
  page.on("console", message => { if (message.type() === "error" && !message.text().includes("401 (Unauthorized)") && !(expectedHttpError && message.text().includes("502"))) errors.push(message.text()); });
  await page.goto(`${process.env.KUBEKIT_TEST_URL}/#/debug-pods`);
  await page.getByLabel("Benutzername", { exact: true }).fill("admin");
  await page.getByLabel("Passwort", { exact: true }).fill("correct-password");
  await page.getByRole("button", { name: "Anmelden", exact: true }).click();
  await page.getByRole("heading", { name: "Debug-Pods", exact: true }).waitFor();
  await page.getByRole("button", { name: "Debug-Pod starten", exact: true }).click();
  const terminalButton = page.getByRole("button", { name: "Terminal", exact: true });
  await terminalButton.waitFor();
  await page.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "Terminal" && !b.disabled), null, { timeout: 60000 });
  // Inject inventory failures without changing real cluster permissions/resources.
  const inventoryURL = `${process.env.KUBEKIT_TEST_URL}/api/debug-pods`;
  expectedHttpError = true;
  await page.route(inventoryURL, async route => route.request().method() === "GET"
    ? route.fulfill({ status: 502, json: { error: "Inventar-Testfehler" } }) : route.fallback());
  await page.getByRole("button", { name: "Aktualisieren", exact: true }).click();
  await page.getByText(/Angezeigte Daten sind vom letzten erfolgreichen Abruf/).waitFor();
  assert.equal(await terminalButton.isDisabled(), true);
  await page.unroute(inventoryURL);
  await page.route(inventoryURL, async route => {
    if (route.request().method() !== "GET") return route.fallback();
    const response = await route.fetch(); const data = await response.json();
    data.errors[process.env.KUBEKIT_TEST_NAMESPACE] = "Status-Testfehler";
    data.items = data.items.map(item => ({ ...item, state: "waiting", terminal: false, message: "ImagePullBackOff" }));
    await route.fulfill({ json: data });
  });
  await page.getByRole("button", { name: "Aktualisieren", exact: true }).click();
  await page.getByText("ImagePullBackOff", { exact: true }).waitFor();
  await page.getByText(/Die Übersicht ist unvollständig/).waitFor();
  assert.equal(await terminalButton.isDisabled(), true);
  await page.unroute(inventoryURL);
  await page.getByRole("button", { name: "Aktualisieren", exact: true }).click();
  await page.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "Terminal" && !b.disabled));
  expectedHttpError = false;
  await terminalButton.click();
  await page.getByText("Verbunden", { exact: true }).waitFor();
  await page.locator(".xterm-helper-textarea").focus();
  await ready(); await page.keyboard.type("curl --version"); await page.keyboard.press("Enter");
  await page.waitForFunction(() => document.querySelector(".xterm-rows")?.textContent.includes("libcurl/"));
  await ready(); await page.keyboard.type("curl -sSI --max-time 5 http://kubernetes.default.svc:443"); await page.keyboard.press("Enter");
  await page.waitForFunction(() => document.querySelector(".xterm-rows")?.textContent.includes("HTTP/"), null, { timeout: 20000 });
  await page.setViewportSize({ width: 1120, height: 900 });
  await ready(); await page.keyboard.type("sleep 60"); await page.keyboard.press("Enter");
  await page.keyboard.press("Control+c");
  await ready(); await page.keyboard.type("printf 'INTERRUPT_%s\\n' OK"); await page.keyboard.press("Enter");
  await page.waitForFunction(() => document.querySelector(".xterm-rows")?.textContent.includes("INTERRUPT_OK"));
  await ready(); await page.keyboard.type("exit"); await page.keyboard.press("Enter");
  await page.getByText("Shell beendet. Erneut verbinden öffnet eine neue Shell.", { exact: true }).waitFor();
  await page.getByRole("button", { name: "Erneut verbinden", exact: true }).click();
  await page.getByText("Verbunden", { exact: true }).waitFor();
  await page.locator(".xterm-helper-textarea").focus();
  await ready(); await page.keyboard.type("printf 'RECONNECTED_%s\\n' OK"); await page.keyboard.press("Enter");
  await page.waitForFunction(() => document.querySelector(".xterm-rows")?.textContent.includes("RECONNECTED_OK"));
  assert.equal(await page.locator(".debug-terminal-host style").evaluateAll(styles => {
    const nonce = document.querySelector('meta[name="csp-nonce"]').content;
    return !!nonce && styles.length >= 3 && styles.every(style => style.nonce === nonce);
  }), true, "all xterm styles must use the document nonce (CSP hides nonce attributes from selectors)");
  await page.screenshot({ path: "/private/tmp/kubekit-debug-pods-browser.png", fullPage: true });
  // A filtered namespace/inventory snapshot must dispose the terminal UI.
  const namespacesURL = `${process.env.KUBEKIT_TEST_URL}/api/namespaces`;
  await page.route(namespacesURL, route => route.fulfill({ json: { namespaces: [], clusterDomain: "cluster.local" } }));
  await page.route(inventoryURL, async route => route.request().method() === "GET"
    ? route.fulfill({ json: { items: [], errors: {} } }) : route.fallback());
  await page.getByRole("button", { name: "Aktualisieren", exact: true }).click();
  await page.getByText("Keine konfigurierten Namespaces sind für deinen Zugang verfügbar.", { exact: true }).waitFor();
  assert.equal(await page.locator(".debug-terminal-host").count(), 0);
  await page.unroute(namespacesURL); await page.unroute(inventoryURL);
  await page.getByRole("button", { name: "Aktualisieren", exact: true }).click();
  await page.getByRole("button", { name: "Terminal", exact: true }).waitFor();
  await page.getByRole("button", { name: "Beenden / Löschen", exact: true }).click();
  await page.waitForFunction(() => !document.querySelector(".debug-terminal-host"));
  await page.getByText("Keine eigenen Debug-Pods gefunden.", { exact: true }).waitFor({ timeout: 30000 });
  // Open a second workload and revoke its terminal session from another tab.
  await page.getByRole("button", { name: "Debug-Pod starten", exact: true }).click();
  await page.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "Terminal" && !b.disabled), null, { timeout: 60000 });
  await page.getByRole("button", { name: "Terminal", exact: true }).click();
  await page.getByText("Verbunden", { exact: true }).waitFor();
  const other = await context.newPage();
  await other.goto(`${process.env.KUBEKIT_TEST_URL}/#/debug-pods`);
  await other.getByRole("button", { name: "Abmelden", exact: true }).click();
  await page.getByRole("heading", { name: "Anmelden", exact: true }).waitFor({ timeout: 10000 });
  assert.deepEqual(errors, [], "browser must have no runtime/CSP errors");
  console.log("Browser acceptance passed: launch, curl/HTTP, resize/Ctrl+C, shell reconnect, CSP nonce, stale/partial/pull-error inventory, filtered namespace cleanup, deletion, cross-tab logout.");
} catch (error) {
  console.error("Recent terminal frames:", JSON.stringify(frames));
  console.error("Terminal at failure:", await page?.locator(".xterm-rows").textContent().catch(() => "unavailable"));
  await page?.screenshot({ path: "/private/tmp/kubekit-debug-pods-failure.png", fullPage: true }).catch(() => {});
  throw error;
} finally { await browser.close(); }
