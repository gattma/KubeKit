import { useEffect, useRef, useState } from "react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
import { authFetch } from "./authFetch";
import { useTheme } from "./Theme";

type Image = { id: string; displayName: string; description?: string; image: string };
type Config = { enabled: boolean; images?: Image[]; maxLifetimeSeconds?: number };
type Pod = { id: string; namespace: string; pod?: string; image: string; imageId: string; state: string; message?: string; terminal: boolean; expiresAt?: string };
type Inventory = { items: Pod[]; errors: Record<string, string> };
type ActionArea = "launch" | "inventory";
const states: Record<string, string> = { waiting: "Startet", running: "Läuft", completed: "Beendet", failed: "Fehlgeschlagen", expired: "Abgelaufen", terminating: "Wird gelöscht" };
const stateTones: Record<string, string> = {
  waiting: "warning",
  running: "positive",
  failed: "negative",
};
const path = (pod: Pod) => `/api/debug-pods/${encodeURIComponent(pod.namespace)}/${encodeURIComponent(pod.id)}`;
async function api<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await authFetch(url, init);
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || "Anfrage fehlgeschlagen.");
  return data;
}
function remaining(expiry?: string) {
  if (!expiry) return "Wartet auf Start";
  const s = Math.max(0, Math.ceil((Date.parse(expiry) - Date.now()) / 1000));
  return `${Math.floor(s / 3600).toString().padStart(2, "0")}:${Math.floor(s / 60 % 60).toString().padStart(2, "0")}:${(s % 60).toString().padStart(2, "0")}`;
}

// xterm creates styles through its document service. Attach the same per-document
// nonce as CodeMirror without relaxing style-src or changing the global document.
function terminalDocument(): Document {
  const nonce = document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content;
  return new Proxy(document, {
    get(target, key) {
      if (key === "createElement") return (tag: string, options?: ElementCreationOptions) => {
        const element = target.createElement(tag, options);
        if (tag.toLowerCase() === "style" && nonce) element.setAttribute("nonce", nonce);
        // xterm 6's viewport uses window.document instead of documentOverride
        // for its stylesheet. Cover insertion into terminal-owned nodes too,
        // before CSP evaluates the style; never patch global DOM methods.
        if (nonce) {
          const append = element.appendChild.bind(element);
          element.appendChild = <T extends Node>(child: T): T => {
            if (child instanceof HTMLStyleElement) child.nonce = nonce;
            return append(child);
          };
        }
        return element;
      };
      const value = Reflect.get(target, key, target);
      return typeof value === "function" ? value.bind(target) : value;
    },
  });
}

function terminalColors(host: HTMLElement) {
  const colors = getComputedStyle(host);
  return {
    background: colors.getPropertyValue("--terminal-background").trim(),
    foreground: colors.getPropertyValue("--terminal-text").trim(),
    cursor: colors.getPropertyValue("--terminal-focus").trim(),
    selectionBackground: colors.getPropertyValue("--terminal-selection").trim(),
  };
}

function DebugTerminal({ pod, close }: { pod: Pod; close: () => void }) {
  const { theme } = useTheme();
  const host = useRef<HTMLDivElement>(null);
  const terminal = useRef<Terminal | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [status, setStatus] = useState("Verbindung wird aufgebaut …");
  const [connected, setConnected] = useState(false);
  useEffect(() => {
    let active = true;
    setStatus("Verbindung wird aufgebaut …"); setConnected(false);
    const term = new Terminal({
      documentOverride: terminalDocument(),
      cursorBlink: true,
      fontSize: 14,
      scrollback: 2000,
      screenReaderMode: true,
      minimumContrastRatio: 4.5,
      theme: terminalColors(host.current!),
    });
    terminal.current = term;
    const fit = new FitAddon(); term.loadAddon(fit); term.open(host.current!);
    host.current!.scrollIntoView({ block: "center" });
    const url = new URL(`${path(pod)}/terminal`, window.location.href); url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
    const socket = new WebSocket(url);
    const send = (data: object) => { if (socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(data)); };
    const size = () => { fit.fit(); send({ type: "resize", cols: Math.min(term.cols, 1000), rows: Math.min(term.rows, 500) }); };
    const input = term.onData(data => {
      // Chunk large pasted input below the server's UTF-8 frame bound.
      for (let i = 0; i < data.length;) {
        let end = Math.min(i + 2048, data.length);
        if (end < data.length && /[\uD800-\uDBFF]/.test(data[end - 1])) end--;
        send({ type: "input", data: data.slice(i, end) }); i = end;
      }
    });
    const decoder = new TextDecoder();
    socket.onopen = () => { if (!active) return; setConnected(true); setStatus("Verbunden"); size(); term.focus(); };
    socket.onmessage = event => {
      if (!active) return;
      try {
        const frame = JSON.parse(String(event.data));
        if (frame.type === "output") term.write(decoder.decode(Uint8Array.from(atob(frame.data), c => c.charCodeAt(0)), { stream: true }));
        if (frame.type === "error") { setStatus(String(frame.data)); term.writeln(`\r\n${String(frame.data)}`); }
        if (frame.type === "exit") { setConnected(false); setStatus("Shell beendet. Erneut verbinden öffnet eine neue Shell."); }
      } catch { socket.close(); }
    };
    socket.onerror = () => { if (active) setStatus("Terminalverbindung fehlgeschlagen. Status und Zugriffsrechte prüfen."); };
    socket.onclose = () => {
      if (!active) return;
      setConnected(false); setStatus(previous => previous === "Verbunden" ? "Verbindung beendet. Erneut verbinden öffnet eine neue Shell." : previous);
      void authFetch("/api/auth/session").catch(() => {});
    };
    const observer = new ResizeObserver(() => { if (active) size(); }); observer.observe(host.current!);
    return () => {
      active = false;
      terminal.current = null;
      observer.disconnect();
      input.dispose();
      socket.close();
      term.dispose();
    };
  }, [pod.id, pod.namespace, attempt]);
  useEffect(() => {
    if (terminal.current && host.current) terminal.current.options.theme = terminalColors(host.current);
  }, [theme]);
  return <section className="debug-terminal-panel" aria-label="Debug-Terminal">
    <div className="debug-section-heading"><h2>Terminal · {pod.namespace} / {pod.pod || pod.id}</h2><button className="secondary" onClick={close}>Schließen</button></div>
    <p role="status">{status}</p>
    <div ref={host} className="debug-terminal-host" />
    {!connected && <button className="secondary" onClick={() => setAttempt(v => v + 1)}>Erneut verbinden</button>}
    <p className="muted">Ctrl+C unterbricht einen Befehl. „exit“ oder Schließen beendet die Shell. Der Debug-Pod läuft bis zum Löschen oder Laufzeitende weiter.</p>
  </section>;
}

export function DebugPods() {
  const [config, setConfig] = useState<Config | null>(null);
  const [namespaces, setNamespaces] = useState<string[]>([]);
  const [namespace, setNamespace] = useState("");
  const [imageId, setImageId] = useState("");
  const [inventory, setInventory] = useState<Inventory>({ items: [], errors: {} });
  const [selected, setSelected] = useState<Pod | null>(null);
  const [error, setError] = useState("");
  const [actionError, setActionError] = useState<{ area: ActionArea; text: string }>();
  const [busy, setBusy] = useState(false);
  const [updated, setUpdated] = useState("");
  const [reload, setReload] = useState(0);
  const operations = useRef(new Set<AbortController>());
  useEffect(() => () => { operations.current.forEach(c => c.abort()); }, []);
  useEffect(() => {
    const controller = new AbortController(); let loading = false;
    const load = async () => {
      if (loading) return; loading = true;
      try {
        const cfg = await api<Config>("/api/debug-pods/config", { signal: controller.signal });
        if (controller.signal.aborted) return;
        setConfig(cfg);
        if (!cfg.enabled) { setSelected(null); setInventory({ items: [], errors: {} }); setError(""); return; }
        const [ns, inv] = await Promise.all([
          api<{ namespaces: string[] }>("/api/namespaces", { signal: controller.signal }),
          api<Inventory>("/api/debug-pods", { signal: controller.signal }),
        ]);
        if (controller.signal.aborted) return;
        setNamespaces(ns.namespaces); setNamespace(previous => ns.namespaces.includes(previous) ? previous : ns.namespaces[0] || "");
        setImageId(previous => cfg.images?.some(i => i.id === previous) ? previous : cfg.images?.[0]?.id || "");
        setInventory(inv); setUpdated(new Date().toLocaleTimeString()); setError("");
        setSelected(previous => previous ? inv.items.find(p => p.namespace === previous.namespace && p.id === previous.id && p.terminal) || null : null);
      } catch (e) { if (!controller.signal.aborted) { setError(e instanceof Error ? e.message : "Laden fehlgeschlagen."); setSelected(null); } }
      finally { loading = false; }
    };
    void load(); const timer = window.setInterval(() => void load(), 5000);
    return () => { controller.abort(); clearInterval(timer); };
  }, [reload]);
  // Update the countdown between Kubernetes inventory refreshes.
  const [, tick] = useState(0);
  useEffect(() => { const timer = setInterval(() => tick(v => v + 1), 1000); return () => clearInterval(timer); }, []);
  async function action(area: ActionArea, run: (signal: AbortSignal) => Promise<void>) {
    const controller = new AbortController();
    operations.current.add(controller);
    setBusy(true);
    setActionError(undefined);
    try {
      await run(controller.signal);
      if (!controller.signal.aborted) setReload(v => v + 1);
    } catch (e) {
      if (!controller.signal.aborted)
        setActionError({ area, text: e instanceof Error ? e.message : "Aktion fehlgeschlagen." });
    } finally {
      operations.current.delete(controller);
      if (!controller.signal.aborted) setBusy(false);
    }
  }
  return <div className="debug-page">
    {error && <p className="error" role="alert">{error} {updated && `Angezeigte Daten sind vom letzten erfolgreichen Abruf um ${updated}.`}</p>}
    {!config && !error && <p role="status">Konfiguration wird geladen …</p>}
    {config && !config.enabled && <p>Debug-Pods sind deaktiviert. Die Funktion kann über das Helm Chart aktiviert werden.</p>}
    {config?.enabled && <>
      <section className="debug-launch form-layout" aria-label="Debug-Pod starten"><h2>Verfügbare Images</h2>
        {!config.images?.length && <p>Es sind keine Debug-Images im Helm Chart konfiguriert.</p>}
        <div className="debug-images">{config.images?.map(image => <label key={image.id} className={`debug-image ${imageId === image.id ? "selected" : ""}`}>
          <input type="radio" name="debug-image" value={image.id} checked={imageId === image.id} onChange={() => setImageId(image.id)} />
          <span><strong>{image.displayName}</strong>{image.description && <span>{image.description}</span>}<code>{image.image}</code></span>
        </label>)}</div>
        <form className="form-row" onSubmit={event => {
          event.preventDefault();
          void action("launch", async signal => {
            await api("/api/debug-pods", {
              method: "POST",
              signal,
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ namespace, imageId }),
            });
          });
        }}>
          <label>
            <span>Namespace</span>
            <select value={namespace} onChange={event => setNamespace(event.target.value)} disabled={busy || !namespaces.length}>
              {namespaces.map(ns => <option key={ns}>{ns}</option>)}
            </select>
          </label>
          <button className="primary" disabled={busy || !!error || !namespace || !imageId}>Debug-Pod starten</button>
        </form>
        {actionError?.area === "launch" && <p className="error" role="alert">{actionError.text}</p>}
        <p className="muted">Maximale Laufzeit: {Math.round((config.maxLifetimeSeconds || 0) / 60)} Minuten</p>
        {!namespaces.length && <p>Keine konfigurierten Namespaces sind für deinen Zugang verfügbar.</p>}
      </section>
      <section className="debug-inventory" aria-label="Meine Debug-Pods"><div className="debug-section-heading"><h2>Meine Debug-Pods</h2><button className="secondary" onClick={() => setReload(v => v + 1)}>Aktualisieren</button></div>
        {updated && <p className="muted">Zuletzt geladen: {updated} · automatische Aktualisierung alle 5 Sekunden</p>}
        {Object.entries(inventory.errors).map(([ns, message]) => <p key={ns} role="alert" className="error">{ns}: {message} Die Übersicht ist unvollständig.</p>)}
        {!inventory.items.length && <p>Keine eigenen Debug-Pods gefunden.</p>}
        {!!inventory.items.length && <div className="debug-table-scroll"><table className="debug-table"><thead><tr><th>Namespace / Pod</th><th>Image</th><th>Status</th><th>Restlaufzeit</th><th>Aktionen</th></tr></thead><tbody>
          {inventory.items.map(pod => <tr key={`${pod.namespace}/${pod.id}`}><td><strong>{pod.namespace}</strong><code>{pod.pod || pod.id}</code></td><td><strong>{pod.imageId}</strong><code>{pod.image}</code></td><td><span className={`status ${stateTones[pod.state] || "neutral"}`}>{states[pod.state] || pod.state}</span>{pod.message && <small>{pod.message}</small>}</td><td>{["completed", "failed", "expired"].includes(pod.state) ? "Beendet" : remaining(pod.expiresAt)}</td><td><div className="debug-actions">
            <button className="secondary" disabled={!!error || !pod.terminal || (!!pod.expiresAt && Date.parse(pod.expiresAt) <= Date.now())} onClick={() => setSelected(pod)}>Terminal</button>
            <button className="secondary" disabled={busy || !!error || pod.state === "terminating"} onClick={() => void action("inventory", async signal => {
              const response = await authFetch(path(pod), { method: "DELETE", signal });
              if (!response.ok && response.status !== 404) throw new Error("Debug-Pod konnte nicht gelöscht werden.");
              if (!signal.aborted) setSelected(current => current?.id === pod.id && current.namespace === pod.namespace ? null : current);
            })}>Beenden / Löschen</button>
          </div></td></tr>)}
        </tbody></table></div>}
        {actionError?.area === "inventory" && <p className="error" role="alert">{actionError.text}</p>}
      </section>
      {selected && <DebugTerminal key={`${selected.namespace}/${selected.id}`} pod={selected} close={() => setSelected(null)} />}
    </>}
  </div>;
}
