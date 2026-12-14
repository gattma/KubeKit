import React, { useEffect, useRef, useState, lazy, Suspense } from "react";
import { createRoot } from "react-dom/client";
import "./style.css";
import { DebugContext, DebugData } from "./debugData";
import { AuthGate, useAuth } from "./Auth";
import { authFetch } from "./authFetch";
import { Topology } from "./Topology";
import { PodLabels } from "./PodLabels";
import { ThemeProvider, ThemeToggle } from "./Theme";
const SealedSecrets = lazy(() =>
  import("./SealedSecrets").then((module) => ({
    default: module.SealedSecrets,
  })),
);
const DebugPods = lazy(() => import("./DebugPods").then(module => ({ default: module.DebugPods })));
type TestRequest = {
  labels?: Record<string, string>;
  namespace: string;
  url: string;
  method: string;
  connectTimeout: number;
  timeout: number;
  insecure: boolean;
};
type Test = {
  id: string;
  request: TestRequest;
  state: string;
  created: string;
  finished?: string;
  output: string;
  error?: string;
  metrics?: Record<string, unknown>;
};
type Service = { name: string; ports: { name?: string; port: number }[] };
async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const r = await authFetch("/api/" + path, init);
  const data = await r.json();
  if (!r.ok) throw new Error(data.error || r.statusText);
  return data;
}
const stateNames: Record<string, string> = {
  waiting: "Wartet",
  running: "Läuft",
  completed: "Abgeschlossen",
  failed: "Fehlgeschlagen",
};
type ResultTone = "positive" | "negative" | "warning" | "neutral";
function testResult(test: Test) {
  const rawCode = test.metrics?.http_code;
  const parsedCode =
    typeof rawCode === "number" || typeof rawCode === "string"
      ? Number(rawCode)
      : NaN;
  const code =
    Number.isInteger(parsedCode) && parsedCode >= 100 && parsedCode <= 599
      ? parsedCode
      : null;
  const http: { tone: ResultTone; label: string } =
    code === null
      ? { tone: "neutral", label: "Keine HTTP-Antwort" }
      : code >= 400
        ? { tone: "negative", label: "HTTP-Fehler" }
        : code >= 300
          ? { tone: "warning", label: "Weiterleitung" }
          : code >= 200
            ? { tone: "positive", label: "Erfolgreich" }
            : { tone: "neutral", label: "Informative HTTP-Antwort" };
  if (test.state === "waiting" || test.state === "running")
    return {
      code: null,
      http: { tone: "neutral" as ResultTone, label: "Noch keine HTTP-Antwort" },
      tone: "warning" as ResultTone,
      label: stateNames[test.state],
    };
  if (code !== null && code >= 200)
    return {
      code,
      http,
      tone: http.tone,
      label: code >= 400 ? "Fehlgeschlagen" : http.label,
    };
  const rawExit = test.metrics?.exitcode;
  const exitFailed =
    (typeof rawExit === "number" || typeof rawExit === "string") &&
    Number.isFinite(Number(rawExit)) &&
    Number(rawExit) !== 0;
  if (
    test.state === "failed" ||
    (test.state === "completed" && (exitFailed || !!test.error))
  )
    return {
      code,
      http: code === null ? { ...http, tone: "negative" as ResultTone } : http,
      tone: "negative" as ResultTone,
      label: "Fehlgeschlagen",
    };
  return {
    code,
    http,
    tone: "neutral" as ResultTone,
    label: "Ergebnis unklar",
  };
}
function App() {
  const [labelError, setLabelError] = useState("");
  const [namespaces, setNamespaces] = useState<string[]>([]),
    [domain, setDomain] = useState("cluster.local");
  const [form, setForm] = useState<TestRequest>({
    namespace: "",
    url: "",
    method: "GET",
    connectTimeout: 5,
    timeout: 20,
    insecure: false,
  });
  const [mode, setMode] = useState("url"),
    [targetNS, setTargetNS] = useState(""),
    [services, setServices] = useState<Service[]>([]),
    [service, setService] = useState(""),
    [port, setPort] = useState(""),
    [protocol, setProtocol] = useState("http");
  const [tests, setTests] = useState<Test[]>([]),
    [selected, setSelected] = useState(""),
    [error, setError] = useState(""),
    [pollError, setPollError] = useState(""),
    [servicesError, setServicesError] = useState(""),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    api<{ namespaces: string[]; clusterDomain: string }>("namespaces")
      .then((d) => {
        setNamespaces(d.namespaces);
        setDomain(d.clusterDomain);
        setForm((f) => ({ ...f, namespace: d.namespaces[0] || "" }));
        setTargetNS(d.namespaces[0] || "");
      })
      .catch((e) => setError(e.message));
  }, []);
  useEffect(() => {
    let disposed = false;
    let timer: ReturnType<typeof setTimeout>;
    const refresh = async () => {
      try {
        const items = await api<Test[]>("tests");
        if (!disposed) {
          setTests(items);
          setPollError("");
        }
      } catch (e) {
        if (!disposed) setPollError(String(e));
      } finally {
        if (!disposed) timer = setTimeout(refresh, 2000);
      }
    };
    void refresh();
    return () => {
      disposed = true;
      clearTimeout(timer);
    };
  }, []);
  useEffect(() => {
    if (!targetNS) return;
    let disposed = false;
    setServices([]);
    setService("");
    setPort("");
    setServicesError("");
    api<Service[]>(`namespaces/${encodeURIComponent(targetNS)}/services`)
      .then((s) => {
        if (!disposed) {
          setServices(s);
          setService(s[0]?.name || "");
          setPort(String(s[0]?.ports[0]?.port || ""));
        }
      })
      .catch((e) => {
        if (!disposed) setServicesError(e.message);
      });
    return () => {
      disposed = true;
    };
  }, [targetNS]);
  useEffect(() => {
    if (mode === "service")
      setForm((f) => ({
        ...f,
        url:
          service && port
            ? `${protocol}://${service}.${targetNS}.svc.${domain}:${port}/`
            : "",
      }));
  }, [mode, service, targetNS, port, protocol, domain]);
  const current = tests.find((t) => t.id === selected) || tests[0];
  const result = current ? testResult(current) : undefined;
  const set = <K extends keyof TestRequest>(key: K, value: TestRequest[K]) =>
    setForm((f) => ({ ...f, [key]: value }));
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    if (labelError) {
      setError(labelError);
      return;
    }
    setError("");
    setBusy(true);
    try {
      const t = await api<Test>("tests", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(form),
      });
      setTests((old) => [t, ...old].slice(0, 100));
      setSelected(t.id);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div>
      <div className="layout">
        <section className="form-layout">
          <h2>Neuer Verbindungstest</h2>
          <p className="muted">
            Ein kurzlebiger Debug-Pod führt den Test im Quell-Namespace aus.
          </p>
          {!namespaces.length && <p role="status">Keine konfigurierten Namespaces sind für diesen Benutzer zugänglich.</p>}
          <form onSubmit={submit}>
            <label>
              Quell-Namespace
              <select
                aria-label="Quell-Namespace"
                required
                value={form.namespace}
                onChange={(e) => {
                  setForm((f) => ({
                    ...f,
                    namespace: e.target.value,
                    labels: {},
                  }));
                  setLabelError("");
                }}
              >
                {namespaces.map((n) => (
                  <option key={n}>{n}</option>
                ))}
              </select>
            </label>
            <PodLabels
              key={form.namespace}
              namespace={form.namespace}
              onChange={(labels, error) => {
                set("labels", labels);
                setLabelError(error);
              }}
            />
            {labelError && (
              <p role="alert" className="error">
                {labelError}
              </p>
            )}
            <fieldset>
              <legend>Ziel</legend>
              <div className="segmented">
                <button
                  type="button"
                  aria-pressed={mode === "url"}
                  onClick={() => setMode("url")}
                >
                  URL eingeben
                </button>
                <button
                  type="button"
                  aria-pressed={mode === "service"}
                  onClick={() => setMode("service")}
                >
                  Cluster-Service
                </button>
              </div>
              {mode === "service" && (
                <>
                  <label>
                    Ziel-Namespace
                    <select
                      value={targetNS}
                      onChange={(e) => setTargetNS(e.target.value)}
                    >
                      {namespaces.map((n) => (
                        <option key={n}>{n}</option>
                      ))}
                    </select>
                  </label>
                  {servicesError && (
                    <p role="alert" className="error">
                      {servicesError}
                    </p>
                  )}
                  <label>
                    Service
                    <select
                      required
                      value={service}
                      onChange={(e) => {
                        setService(e.target.value);
                        setPort(
                          String(
                            services.find((s) => s.name === e.target.value)
                              ?.ports[0]?.port || "",
                          ),
                        );
                      }}
                    >
                      <option value="">Service wählen</option>
                      {services.map((s) => (
                        <option key={s.name}>{s.name}</option>
                      ))}
                    </select>
                  </label>
                  <div className="form-row">
                    <label>
                      <span>Protokoll</span>
                      <select
                        value={protocol}
                        onChange={(e) => setProtocol(e.target.value)}
                      >
                        <option value="http">HTTP</option>
                        <option value="https">HTTPS</option>
                      </select>
                    </label>
                    <label>
                      <span>Port</span>
                      <select
                        required
                        value={port}
                        onChange={(e) => setPort(e.target.value)}
                      >
                        <option value="">Port wählen</option>
                        {services
                          .find((s) => s.name === service)
                          ?.ports.map((p) => (
                            <option key={p.port} value={p.port}>
                              {p.port} {p.name}
                            </option>
                          ))}
                      </select>
                    </label>
                  </div>
                </>
              )}
              <label>
                Ziel-URL
                <input
                  required
                  type="url"
                  pattern="https?://.*"
                  placeholder="https://example.org/health"
                  value={form.url}
                  onChange={(e) => set("url", e.target.value)}
                />
              </label>
            </fieldset>
            <div className="form-row">
              <label>
                <span>Methode</span>
                <select
                  value={form.method}
                  onChange={(e) => set("method", e.target.value)}
                >
                  <option>GET</option>
                  <option>HEAD</option>
                </select>
              </label>
              <label>
                <span>Connect (Sek.)</span>
                <input
                  type="number"
                  required
                  min="1"
                  max={form.timeout}
                  value={form.connectTimeout}
                  onChange={(e) =>
                    set("connectTimeout", Number(e.target.value))
                  }
                />
              </label>
              <label>
                <span>Gesamt (Sek.)</span>
                <input
                  type="number"
                  required
                  min={form.connectTimeout}
                  max="60"
                  value={form.timeout}
                  onChange={(e) => set("timeout", Number(e.target.value))}
                />
              </label>
            </div>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={form.insecure}
                onChange={(e) => set("insecure", e.target.checked)}
              />{" "}
              TLS-Zertifikatsprüfung überspringen
            </label>
            <button
              className="primary"
              disabled={busy || !form.namespace || !!labelError}
            >
              {busy ? "Wird gestartet …" : "Verbindung testen →"}
            </button>
            {error && (
              <p role="alert" className="error">
                {error}
              </p>
            )}
          </form>
        </section>
        <section className="results">
          <div className="section-title">
            <h2>Testergebnisse</h2>
            <span className="muted">{tests.length} / 100</span>
          </div>
          {pollError && (
            <p role="alert" className="error">
              Aktualisierung fehlgeschlagen: {pollError}
            </p>
          )}
          {tests.length === 0 ? (
            <div className="empty">
              <span>↗</span>
              <h3>Bereit für den ersten Test</h3>
              <p>Wähle einen Quell-Namespace und ein Ziel.</p>
            </div>
          ) : (
            <>
              <label>
                Test auswählen
                <select
                  value={current?.id || ""}
                  onChange={(e) => setSelected(e.target.value)}
                >
                  {tests.map((t) => (
                    <option key={t.id} value={t.id}>
                      {new Date(t.created).toLocaleTimeString()} ·{" "}
                      {t.request.namespace} → {t.request.url} ·{" "}
                      {testResult(t).label}
                    </option>
                  ))}
                </select>
              </label>
              {current && result && (
                <>
                  <div className="result-heading">
                    <span className={"status " + result.tone} role="status">
                      {result.label}
                    </span>
                    <time>{new Date(current.created).toLocaleString()}</time>
                  </div>
                  {Object.keys(current.request.labels || {}).length > 0 && (
                    <p className="muted probe-result-labels">
                      Pod-Labels:{" "}
                      {Object.entries(current.request.labels || {})
                        .sort(([a], [b]) => a.localeCompare(b))
                        .map(([key, value]) => (
                          <code key={key}>
                            {key}={value}{" "}
                          </code>
                        ))}
                    </p>
                  )}
                  <p className="route">
                    {current.request.namespace} <span>→</span>{" "}
                    {current.request.url}
                  </p>
                  <p className="muted">
                    {current.request.method} · TLS-Prüfung{" "}
                    {current.request.insecure ? "deaktiviert" : "aktiviert"} ·
                    Keine Weiterleitungen
                  </p>
                  <p className="muted">
                    Ausführung: {stateNames[current.state] || current.state}
                  </p>
                  {current.error && <p className="error">{current.error}</p>}
                  <>
                    <div className="metrics">
                      <div>
                        <small>HTTP-Status</small>
                        <strong className={"http-status " + result.http.tone}>
                          {result.code !== null && <span>{result.code}</span>}
                          <span className="http-status-description">
                            {result.http.label}
                          </span>
                        </strong>
                      </div>
                      <div>
                        <small>curl-Exitcode</small>
                        <strong>
                          {String(current.metrics?.exitcode ?? "—")}
                        </strong>
                      </div>
                      <div>
                        <small>Ziel-IP</small>
                        <strong>
                          {String(current.metrics?.remote_ip || "—")}
                        </strong>
                      </div>
                    </div>
                    {result.code !== null && result.code >= 400 && (
                      <p className="error">
                        Die Gegenstelle wurde erreicht und hat einen HTTP-Fehler
                        zurückgegeben.
                      </p>
                    )}
                    {current.metrics && (
                      <>
                        <div className="timings">
                          {[
                            ["DNS", "time_namelookup"],
                            ["TCP", "time_connect"],
                            ["TLS", "time_appconnect"],
                            ["Gesamt", "time_total"],
                          ].map(([label, key]) => (
                            <div key={key}>
                              <span>{label}</span>
                              <strong>
                                {(
                                  Number(current.metrics?.[key] || 0) * 1000
                                ).toFixed(1)}{" "}
                                ms
                              </strong>
                            </div>
                          ))}
                        </div>
                        <p className="muted">
                          Zeitpunkte seit Testbeginn, TLS nur bei HTTPS.
                        </p>
                      </>
                    )}
                  </>
                  <h3>Response & Diagnose</h3>
                  <pre>
                    {current.output || "Ausgabe wird nach Abschluss geladen …"}
                  </pre>
                </>
              )}
            </>
          )}
        </section>
      </div>
    </div>
  );
}

const pages = [
  { href: "#/tests", title: "Verbindungstests", View: App, icon: "M2 12h4l3-7 4 14 3-7h6" },
  // TODO { href: "#/policies", title: "NetworkPolicies", View: Topology, icon: "M12 3a3 3 0 1 0 0 6 3 3 0 1 0 0-6ZM5 15a3 3 0 1 0 0 6 3 3 0 1 0 0-6Zm14 0a3 3 0 1 0 0 6 3 3 0 1 0 0-6ZM10.5 8.6l-4 6.8m7-6.8 4 6.8" },
  { href: "#/sealed-secrets", title: "SealedSecrets", View: SealedSecrets, icon: "M6 10h12v11H6zM9 10V6a3 3 0 0 1 6 0v4m-3 5v2" },
  { href: "#/debug-pods", title: "Debug-Pods", View: DebugPods, icon: "M3 5h18v14H3zM7 9l3 3-3 3m6 0h4" },
];

function NavigationIcon({ path }: { path: string }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.75"
      strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
      <path d={path} />
    </svg>
  );
}

function Shell() {
  const [debugData] = useState(() => new DebugData());
  useEffect(() => () => debugData.dispose(), [debugData]);
  const auth = useAuth();
  const [hash, setHash] = useState(window.location.hash);
  const [menuOpen, setMenuOpen] = useState(false);
  const [navigationCollapsed, setNavigationCollapsed] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const menuButton = useRef<HTMLButtonElement>(null);
  const previousHash = useRef(hash);
  const { href, title, View } = pages.find((page) => page.href === hash) || pages[0];

  useEffect(() => {
    const change = () => {
      setHash(window.location.hash);
      setMenuOpen(false);
    };
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);

  useEffect(() => {
    if (previousHash.current === hash) return;
    previousHash.current = hash;
    heading.current?.focus();
  }, [hash]);

  return (
    <div className="dashboard" data-nav-collapsed={navigationCollapsed}>
      <header
        className="dashboard-sidebar"
        onKeyDown={(event) => {
          if (event.key !== "Escape" || !menuOpen) return;
          setMenuOpen(false);
          menuButton.current?.focus();
        }}
      >
        <a className="brand" href="#/tests" aria-label="KubeKit – Startseite">
          <img className="brand-icon" src="/kubekit.svg" width="36" height="36" alt="" />
          <span>KubeKit</span>
        </a>
        <button
          className="secondary dashboard-collapse"
          type="button"
          aria-controls="dashboard-nav"
          aria-expanded={!navigationCollapsed}
          aria-label={navigationCollapsed ? "Navigation ausklappen" : "Navigation einklappen"}
          title={navigationCollapsed ? "Navigation ausklappen" : "Navigation einklappen"}
          onClick={() => setNavigationCollapsed((collapsed) => !collapsed)}
        >
          <NavigationIcon path={navigationCollapsed ? "M8 5l7 7-7 7" : "m16 5-7 7 7 7"} />
        </button>
        <button
          className="secondary dashboard-menu"
          type="button"
          ref={menuButton}
          aria-controls="dashboard-nav"
          aria-expanded={menuOpen}
          onClick={() => setMenuOpen((open) => !open)}
        >
          Menü
        </button>
        <nav id="dashboard-nav" className="dashboard-nav" aria-label="Hauptnavigation">
          {pages.map((page) => (
            <a
              key={page.href}
              href={page.href}
              aria-label={page.title}
              aria-current={page.href === href ? "page" : undefined}
              onClick={(event) => {
                if (!menuOpen || page.href !== hash ||
                    event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
                setMenuOpen(false);
                heading.current?.focus();
              }}
            >
              <NavigationIcon path={page.icon} />
              <span className="dashboard-nav-label">{page.title}</span>
            </a>
          ))}
        </nav>
      </header>
      <main className="dashboard-workspace">
        <header className="dashboard-heading">
          <h1 ref={heading} tabIndex={-1}>{title}</h1>
          <div className="auth-user">
            <span>{auth.username}</span>
            <button type="button" className="secondary" onClick={auth.logout}>
              Abmelden
            </button>
          </div>
        </header>
        <Suspense fallback={<p role="status">{title} wird geladen …</p>}>
          <DebugContext.Provider value={debugData}>
            <View />
          </DebugContext.Provider>
        </Suspense>
      </main>
    </div>
  );
}
createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <ThemeProvider>
      <AuthGate>
        <Shell />
      </AuthGate>
      <ThemeToggle />
    </ThemeProvider>
  </React.StrictMode>,
);
