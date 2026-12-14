import { useAuth } from "./Auth";
import { authFetch } from "./authFetch";
import { useEffect, useRef, useState } from "react";
import {
  certificate,
  decryptManifest,
  serverFields,
  editable,
  importKeys,
  manifestYAML,
  preferredCertificate,
  requireCrypto,
  scope,
  type Certificate,
  type KeyMaterial,
  type SealedManifest,
} from "./sealedCrypto";

import { YAMLEditor } from "./YAMLEditor";
import { secretYAML, parseSecretYAML, resealSecretYAML } from "./secretYAML";

type InventoryItem = { name: string; namespace: string };
type Inventory = {
  enabled: boolean;
  items: InventoryItem[];
  errors: { namespace: string; error: string }[];
};
type FeedbackArea = "inventory" | "decrypt" | "encrypt" | "export";
type Feedback = { area: FeedbackArea; text: string };
async function request(path: string, signal: AbortSignal, init?: RequestInit) {
  const r = await authFetch(`/api/sealed-secrets${path}`, {
    ...init,
    signal,
    cache: "no-store",
  });
  if (!r.ok && init?.method === "POST") {
    if (r.status === 409)
      throw new Error("Das SealedSecret hat sich geändert. Bitte erneut auswählen.");
    if (r.status === 404)
      throw new Error("Das SealedSecret ist nicht mehr verfügbar oder die Berechtigung fehlt.");
    if (r.status === 422)
      throw new Error("Das SealedSecret konnte nicht vollständig entschlüsselt werden.");
  }
  if (!r.ok)
    throw new Error(
      r.status === 502
        ? "Cluster-Zugriff fehlgeschlagen. Leserechte und Operator-Namespace prüfen."
        : `Anfrage fehlgeschlagen (HTTP ${r.status}).`,
    );
  return r;
}
async function get<T>(path: string, signal: AbortSignal): Promise<T> {
  return (await request(path, signal)).json();
}
const identity = (item: InventoryItem) => `${item.namespace}/${item.name}`;
export function SealedSecrets() {
  const { canDecrypt: localKeys } = useAuth();
  const [serverAllowed, setServerAllowed] = useState(false);
  const [revealed, setRevealed] = useState(false);
  const canDecrypt = localKeys || serverAllowed;
  const [inventory, setInventory] = useState<Inventory>();
  const [selected, setSelected] = useState<InventoryItem>();
  const [current, setCurrent] = useState<SealedManifest>();
  const [detailError, setDetailError] = useState("");
  const [namespace, setNamespace] = useState("");
  const [certs, setCerts] = useState<Certificate[]>([]);
  const [chosenCert, setChosenCert] = useState("");
  const [draft, setDraft] = useState<string | null>(null);
  const [output, setOutput] = useState("");
  const [outputFilename, setOutputFilename] = useState("");
  const [error, setError] = useState<Feedback>();
  const [notice, setNotice] = useState<Feedback>();
  const [busy, setBusy] = useState<Feedback>();
  const operation = useRef(0),
    pending = useRef<AbortController | null>(null);
  const pendingDetail = useRef<AbortController | null>(null);
  function clear() {
    operation.current++;
    pending.current?.abort();
    pending.current = null;
    setDraft(null);
    setRevealed(false);
    setOutput("");
    setError(undefined);
    setNotice(undefined);
    setBusy(undefined);
  }
  useEffect(
    () => () => {
      operation.current++;
      pending.current?.abort();
      pendingDetail.current?.abort();
    },
    [],
  );
  function clearSelection() {
    clear();
    pendingDetail.current?.abort();
    pendingDetail.current = null;
    setSelected(undefined);
    setCurrent(undefined);
    setServerAllowed(false);
    setDetailError("");
  }
  async function refresh() {
    clearSelection();
    setCerts([]);
    setChosenCert("");
    setInventory(undefined);
    setBusy({ area: "inventory", text: "SealedSecrets werden geladen …" });
    const token = operation.current,
      controller = new AbortController();
    pending.current = controller;
    try {
      const result = await get<Inventory>("?view=summary", controller.signal);
      if (token === operation.current) {
        setInventory(result);
        setNamespace((previous) =>
          result.items.some((item) => item.namespace === previous) ? previous : "",
        );
      }
    } catch (e) {
      if (token === operation.current) setError({ area: "inventory", text: String(e) });
    } finally {
      if (token === operation.current) setBusy(undefined);
    }
  }
  useEffect(() => {
    void refresh();
  }, []);
  const items = (inventory?.items || []).filter(
    (item) => !namespace || item.namespace === namespace,
  );
  const selectedID = selected && identity(selected);
  const cert = certs.find((c) => c.name === chosenCert);
  const namespaces = [
    ...new Set(inventory?.items.map((item) => item.namespace) || []),
  ].sort();
  async function select(item: InventoryItem) {
    clearSelection();
    setSelected(item);
    const controller = new AbortController();
    pendingDetail.current = controller;
    try {
      const path = `/${encodeURIComponent(item.namespace)}/${encodeURIComponent(item.name)}`;
      const response = await request(path, controller.signal);
      const manifest: SealedManifest = await response.json();
      if (!controller.signal.aborted) {
        setCurrent(manifest);
        setServerAllowed(response.headers.get("X-KubeKit-Can-Decrypt") === "true");
      }
    } catch (e) {
      if (!controller.signal.aborted) setDetailError(String(e));
    } finally {
      if (pendingDetail.current === controller) pendingDetail.current = null;
    }
  }
  async function decrypt() {
    if (!current || !selected || !canDecrypt) return;
    clear();
    setBusy({ area: "decrypt", text: "SealedSecret entschlüsseln …" });
    const token = operation.current,
      controller = new AbortController();
    pending.current = controller;
    let material: KeyMaterial[] = [];
    try {
      requireCrypto();
      const publicData = await get<{
        certificates: { name: string; pem: string }[];
        errors: string[];
      }>("/certificates", controller.signal);
      const valid: Certificate[] = [];
      const warnings = [...publicData.errors];
      for (const item of publicData.certificates) {
        try {
          valid.push(await certificate(item.name, item.pem));
        } catch {
          warnings.push(
            `${item.name}: Zertifikat kann nicht als RSA-Zertifikat gelesen werden.`,
          );
        }
      }
      if (token !== operation.current) return;
      setCerts(valid);
      setChosenCert(preferredCertificate(valid)?.name || "");
      let opened;
      if (localKeys) {
        const data = await get<{ keys: KeyMaterial[]; errors: string[] }>(
          "/keys", controller.signal,
        );
        material = data.keys;
        if (token !== operation.current) return;
        const imported = await importKeys(material);
        warnings.push(...data.errors, ...imported.errors);
        try {
          if (imported.keys.length === 0)
            throw new Error("Keine verwendbaren privaten Controller-Schlüssel gefunden. Operator-Namespace, Leserechte und Schlüssel-Labels prüfen.");
          opened = await decryptManifest(current, imported.keys);
        } finally {
          imported.keys.length = 0;
        }
      } else {
        const path = `/${encodeURIComponent(selected.namespace)}/${encodeURIComponent(selected.name)}/decrypt`;
        const response = await request(path, controller.signal, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ resourceVersion: current.metadata.resourceVersion }),
        });
        opened = await serverFields(current, await response.json());
      }
      try {
        if (token !== operation.current) return;
        setDraft(secretYAML(current, opened));
        setRevealed(localKeys);
        if (warnings.length) setNotice({ area: "decrypt", text: warnings.join("\n") });
      } finally {
        opened.forEach((f) => { f.value = ""; });
      }
    } catch (e) {
      if (token === operation.current) setError({ area: "decrypt", text: String(e) });
    } finally {
      material.forEach((k) => {
        k.privateKey = "";
      });
      material.length = 0;
      if (token === operation.current) setBusy(undefined);
    }
  }
  function changeDraft(value: string) {
    setDraft(value);
    setOutput("");
    setError(undefined);
    setNotice((previous) => previous?.area === "export" ? undefined : previous);
  }
  let validation = "";
  let target: { name: string; namespace: string } | undefined;
  if (draft !== null && current) {
    try {
      target = parseSecretYAML(draft).target;
    } catch (e) {
      validation = e instanceof Error ? e.message : String(e);
    }
  }
  async function encrypt() {
    if (!current || draft === null || !cert || !!validation) return;
    setOutput("");
    setError(undefined);
    setNotice((previous) => previous?.area === "export" ? undefined : previous);
    setBusy({ area: "encrypt", text: "Werte werden lokal neu verschlüsselt …" });
    const token = ++operation.current;
    try {
      const result = await resealSecretYAML(draft, current, cert);
      if (token === operation.current) {
        setOutput(manifestYAML(result));
        setOutputFilename(
          `${result.metadata.namespace}-${result.metadata.name}.sealedsecret.yaml`,
        );
      }
    } catch (e) {
      if (token === operation.current) setError({ area: "encrypt", text: String(e) });
    } finally {
      if (token === operation.current) setBusy(undefined);
    }
  }
  async function copy() {
    const token = operation.current;
    setError(undefined);
    try {
      await navigator.clipboard.writeText(output);
      if (token === operation.current)
        setNotice({ area: "export", text: "Verschlüsseltes YAML wurde kopiert." });
    } catch {
      if (token === operation.current) {
        setError({
          area: "export",
          text: "Kopieren nicht möglich. YAML manuell auswählen oder herunterladen.",
        });
      }
    }
  }
  function download() {
    if (!output) return;
    const url = URL.createObjectURL(
      new Blob([output], { type: "application/yaml" }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = outputFilename;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }
  function feedback(area: FeedbackArea) {
    return (
      <>
        {busy?.area === area && <p role="status">{busy.text}</p>}
        {error?.area === area && (
          <p role="alert" className="error">{error.text}</p>
        )}
        {notice?.area === area && (
          <p role="status" className="sealed-notice">{notice.text}</p>
        )}
      </>
    );
  }
  return (
    <div className="sealed-page">
      <div className="sealed-layout">
        <section className="sealed-resources form-layout">
          {inventory?.enabled && (
            <h2>
              Ressourcen <span className="muted">({items.length})</span>
            </h2>
          )}
          <div className="sealed-toolbar">
            <div className="form-row">
              <button
                type="button"
                className="secondary"
                onClick={() => void refresh()}
                disabled={!!busy}
              >
                Liste aktualisieren
              </button>
              {inventory?.enabled && (
                <label>
                  <span>Namespace</span>
                  <select
                    aria-label="SealedSecrets Namespace"
                    value={namespace}
                    onChange={(e) => {
                      clearSelection();
                      setNamespace(e.target.value);
                    }}
                  >
                    <option value="">Alle konfigurierten Namespaces</option>
                    {namespaces.map((n) => (
                      <option key={n}>{n}</option>
                    ))}
                  </select>
                </label>
              )}
            </div>
            {feedback("inventory")}
          </div>
          {inventory && !inventory.enabled && (
            <section>
              <h2>SealedSecrets ist deaktiviert</h2>
              <p>
                Im Helm Chart <code>sealedSecrets.enabled=true</code> und{" "}
                <code>sealedSecrets.operatorNamespace</code> konfigurieren. Das
                Chart vergibt dann die benötigten Leserechte.
              </p>
            </section>
          )}
          {!!inventory?.errors.length && (
            <section className="error" role="alert">
              <strong>
                Einige Namespaces konnten nicht gelesen werden. CRD und Leserechte
                prüfen.
              </strong>
              <ul>
                {inventory.errors.map((e) => (
                  <li key={e.namespace}>
                    {e.namespace}: {e.error}
                  </li>
                ))}
              </ul>
            </section>
          )}
          {inventory?.enabled && (
            !items.length ? (
              <p className="muted">
                Keine SealedSecrets in den geladenen Namespaces gefunden.
              </p>
            ) : (
              <ul className="sealed-list">
                {items.map((item) => (
                  <li key={identity(item)}>
                    <button
                      type="button"
                      className={selectedID === identity(item) ? "selected" : ""}
                      aria-pressed={selectedID === identity(item)}
                      onClick={() => void select(item)}
                    >
                      <strong>{item.name}</strong>
                      <span>{item.namespace}</span>
                    </button>
                  </li>
                ))}
              </ul>
            )
          )}
        </section>
        {inventory?.enabled && (
          <section className="sealed-editor form-layout">
            <h2>
              {selected?.name ?? "SealedSecret auswählen"}
            </h2>
            {selected && !current && !detailError && (
              <p role="status">Manifest wird geladen …</p>
            )}
            {detailError && (
              <p role="alert" className="error">{detailError}</p>
            )}
            {current && (
              <>
                <p className="muted">
                  Namespace: {current.metadata.namespace} · Scope:{" "}
                  {scope(current)}
                </p>
                {target &&
                  (target.name !== current.metadata.name ||
                    target.namespace !== current.metadata.namespace) && (
                    <p className="sealed-notice" aria-label="Exportziel">
                      Quelle: {current.metadata.namespace}/
                      {current.metadata.name} → Exportziel: {target.namespace}/
                      {target.name}. Nur YAML-Export; das Original im Cluster
                      bleibt unverändert.
                    </p>
                  )}
                {!editable(current) ? (
                  <p className="error">
                    Dieses Format wird nur angezeigt. Bearbeitung unterstützt
                    ausschließlich spec.encryptedData ohne das veraltete
                    spec.data.
                  </p>
                ) : (
                  <>
                    <div className="sealed-actions">
                      {canDecrypt && (
                        <button
                          type="button"
                          className="primary"
                          onClick={() => void decrypt()}
                          disabled={!!busy}
                        >
                          {draft !== null
                            ? "Original erneut entschlüsseln"
                            : "Entschlüsseln"}
                        </button>
                      )}
                      <button
                        type="button"
                        className="secondary"
                        onClick={clear}
                      >
                        Zurücksetzen
                      </button>
                    </div>
                    {!canDecrypt && (
                      <p className="muted">
                        Zum Entschlüsseln ist das Leserecht auf das gleichnamige Secret erforderlich.
                      </p>
                    )}
                    {feedback("decrypt")}
                    {draft !== null && (
                      <div className="sealed-encryption">
                        <div className="form-row">
                          <label>
                            <span>Verschlüsselungszertifikat</span>
                            <select
                              aria-label="Verschlüsselungszertifikat"
                              value={chosenCert}
                              disabled={!!busy}
                              onChange={(e) => {
                                setChosenCert(e.target.value);
                                setOutput("");
                              }}
                            >
                              <option value="">Gültiges Zertifikat wählen</option>
                              {certs.map((c) => (
                                <option key={c.name} value={c.name}>
                                  {c.name} ·{" "}
                                  {new Date(c.notBefore).toLocaleDateString()} –{" "}
                                  {new Date(c.notAfter).toLocaleDateString()}
                                </option>
                              ))}
                            </select>
                          </label>
                          <button
                            type="button"
                            className="primary"
                            disabled={!!busy || !cert || !!validation}
                            onClick={() => void encrypt()}
                          >
                            Neu verschlüsseln
                          </button>
                        </div>
                        {cert && (
                          <p className="muted sealed-fingerprint">
                            SHA-256: {cert.fingerprint}
                          </p>
                        )}
                        {feedback("encrypt")}
                      </div>
                    )}
                  </>
                )}
                <div className="sealed-workspace">
                  <section className="yaml-pane">
                    <div className="yaml-pane-heading">
                      <h3>Entschlüsseltes Secret</h3>
                      <span className="muted">Bearbeitbar · lokal</span>
                    </div>
                    {draft === null ? (
                      <div className="yaml-empty">
                        {canDecrypt && editable(current)
                          ? "Entschlüsseln, um das Secret als YAML zu bearbeiten."
                          : "Nur die verschlüsselte Ansicht ist verfügbar."}
                      </div>
                    ) : !revealed ? (
                      <button type="button" className="secondary" onClick={() => setRevealed(true)}>
                        Klartext anzeigen
                      </button>
                    ) : (
                      <>
                        <YAMLEditor
                          key={selectedID}
                          value={draft}
                          onChange={changeDraft}
                          readOnly={!!busy}
                          label="Entschlüsseltes Secret YAML"
                        />
                        {validation && (
                          <p className="error yaml-validation" role="alert">
                            {validation}
                          </p>
                        )}
                        <p className="muted">
                          Name und Namespace können für den Export geändert
                          werden. Neuverschlüsselung bindet die Werte gemäß dem
                          bestehenden Scope an das Exportziel.
                          Controller-Templates werden hier nicht ausgeführt.
                        </p>
                      </>
                    )}
                  </section>
                  <section className="yaml-pane">
                    <div className="yaml-pane-heading">
                      <h3>
                        {output
                          ? "Neu verschlüsseltes YAML"
                          : "Verschlüsseltes Original"}
                      </h3>
                      <span className="muted">Schreibgeschützt</span>
                    </div>
                    <YAMLEditor
                      value={output || manifestYAML(current)}
                      readOnly
                      label={
                        output
                          ? "Neu verschlüsseltes YAML"
                          : "Verschlüsseltes Originalmanifest"
                      }
                    />
                    {output && (
                      <div>
                        <div className="sealed-actions">
                          <button
                            type="button"
                            className="secondary"
                            onClick={() => void copy()}
                          >
                            YAML kopieren
                          </button>
                          <button
                            type="button"
                            className="secondary"
                            onClick={download}
                          >
                            YAML herunterladen
                          </button>
                        </div>
                        <p className="muted">Nur Export – keine Änderung im Cluster.</p>
                        {feedback("export")}
                      </div>
                    )}
                  </section>
                </div>
              </>
            )}
          </section>
        )}
      </div>
    </div>
  );
}
