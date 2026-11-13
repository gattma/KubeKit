import { useAuth } from "./Auth";
import { authFetch } from "./authFetch";
import { useEffect, useRef, useState } from "react";
import {
  certificate,
  decryptManifest,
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

type Inventory = {
  enabled: boolean;
  items: SealedManifest[];
  errors: { namespace: string; error: string }[];
};
async function get<T>(path: string, signal: AbortSignal): Promise<T> {
  const r = await authFetch(`/api/sealed-secrets${path}`, {
    signal,
    cache: "no-store",
  });
  if (!r.ok)
    throw new Error(
      r.status === 502
        ? "Cluster-Zugriff fehlgeschlagen. Leserechte und Operator-Namespace prüfen."
        : `Anfrage fehlgeschlagen (HTTP ${r.status}).`,
    );
  return r.json();
}
const identity = (m: SealedManifest) =>
  `${m.metadata.namespace}/${m.metadata.name}`;
export function SealedSecrets() {
  const { canDecrypt } = useAuth();
  const [inventory, setInventory] = useState<Inventory>();
  const [selected, setSelected] = useState("");
  const [namespace, setNamespace] = useState("");
  const [certs, setCerts] = useState<Certificate[]>([]);
  const [chosenCert, setChosenCert] = useState("");
  const [draft, setDraft] = useState<string | null>(null);
  const [output, setOutput] = useState("");
  const [outputFilename, setOutputFilename] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const operation = useRef(0),
    pending = useRef<AbortController | null>(null);
  function clear() {
    operation.current++;
    pending.current?.abort();
    pending.current = null;
    setDraft(null);
    setOutput("");
    setError("");
    setNotice("");
    setBusy("");
  }
  useEffect(
    () => () => {
      operation.current++;
      pending.current?.abort();
    },
    [],
  );
  async function refresh() {
    clear();
    setCerts([]);
    setChosenCert("");
    setInventory(undefined);
    setSelected("");
    setBusy("SealedSecrets werden geladen …");
    const token = operation.current,
      controller = new AbortController();
    pending.current = controller;
    try {
      const result = await get<Inventory>("", controller.signal);
      if (token === operation.current) setInventory(result);
    } catch (e) {
      if (token === operation.current) setError(String(e));
    } finally {
      if (token === operation.current) setBusy("");
    }
  }
  useEffect(() => {
    void refresh();
  }, []);
  const items = (inventory?.items || []).filter(
    (m) => !namespace || m.metadata.namespace === namespace,
  );
  const current = items.find((m) => identity(m) === selected);
  const cert = certs.find((c) => c.name === chosenCert);
  const namespaces = [
    ...new Set(inventory?.items.map((m) => m.metadata.namespace) || []),
  ].sort();
  async function decrypt() {
    if (!current) return;
    clear();
    setBusy("Schlüssel laden und im Browser entschlüsseln …");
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
      const data = await get<{ keys: KeyMaterial[]; errors: string[] }>(
        "/keys",
        controller.signal,
      );
      material = data.keys;
      if (token !== operation.current) return;
      const imported = await importKeys(material);
      warnings.push(...data.errors, ...imported.errors);
      try {
        if (imported.keys.length === 0)
          throw new Error(
            "Keine verwendbaren privaten Controller-Schlüssel gefunden. Operator-Namespace, Leserechte und Schlüssel-Labels prüfen.",
          );
        const opened = await decryptManifest(current, imported.keys);
        if (token !== operation.current) {
          opened.forEach((f) => {
            f.value = "";
          });
          return;
        }
        setDraft(secretYAML(current, opened));
        opened.forEach((f) => {
          f.value = "";
        });
        setNotice(warnings.join("\n"));
      } finally {
        imported.keys.length = 0;
      }
    } catch (e) {
      if (token === operation.current) setError(String(e));
    } finally {
      material.forEach((k) => {
        k.privateKey = "";
      });
      material.length = 0;
      if (token === operation.current) setBusy("");
    }
  }
  function changeDraft(value: string) {
    setDraft(value);
    setOutput("");
    setError("");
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
    setError("");
    setBusy("Werte werden lokal neu verschlüsselt …");
    const token = operation.current;
    try {
      const result = await resealSecretYAML(draft, current, cert);
      if (token === operation.current) {
        setOutput(manifestYAML(result));
        setOutputFilename(
          `${result.metadata.namespace}-${result.metadata.name}.sealedsecret.yaml`,
        );
      }
    } catch (e) {
      if (token === operation.current) setError(String(e));
    } finally {
      if (token === operation.current) setBusy("");
    }
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(output);
      setNotice("Verschlüsseltes YAML wurde kopiert.");
    } catch {
      setError(
        "Kopieren nicht möglich. YAML manuell auswählen oder herunterladen.",
      );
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
  return (
    <main className="sealed-page">
      <section className="sealed-toolbar">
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
            Namespace
            <select
              aria-label="SealedSecrets Namespace"
              value={namespace}
              onChange={(e) => {
                clear();
                setNamespace(e.target.value);
                setSelected("");
              }}
            >
              <option value="">Alle konfigurierten Namespaces</option>
              {namespaces.map((n) => (
                <option key={n}>{n}</option>
              ))}
            </select>
          </label>
        )}
        {busy && <p role="status">{busy}</p>}
      </section>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {notice && (
        <p className="sealed-notice" role="status">
          {notice}
        </p>
      )}
      {inventory && !inventory.enabled && (
        <section className="card">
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
        <div className="sealed-layout">
          <section className="sealed-resources">
            <h2>
              SealedSecrets <span className="muted">({items.length})</span>
            </h2>
            {!items.length ? (
              <p className="muted">
                Keine SealedSecrets in den geladenen Namespaces gefunden.
              </p>
            ) : (
              <ul className="sealed-list">
                {items.map((m) => (
                  <li key={identity(m)}>
                    <button
                      className={selected === identity(m) ? "selected" : ""}
                      onClick={() => {
                        clear();
                        setSelected(identity(m));
                      }}
                    >
                      <strong>{m.metadata.name}</strong>
                      <span>{m.metadata.namespace}</span>
                      <small>
                        {Object.keys(m.spec?.encryptedData || {}).join(", ") ||
                          "Keine encryptedData-Felder"}
                      </small>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </section>
          <section className="sealed-editor">
            <h2>
              {current ? current.metadata.name : "SealedSecret auswählen"}
            </h2>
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
                      {!canDecrypt && (
                        <p className="muted">
                          Entschlüsseln ist dem lokalen Administrator vorbehalten.
                        </p>
                      )}
                      <button
                        type="button"
                        className="secondary"
                        onClick={clear}
                      >
                        Zurücksetzen
                      </button>
                    </div>
                    {draft !== null && (
                      <div className="sealed-encryption">
                        <label>
                          Verschlüsselungszertifikat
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
                        {cert && (
                          <p className="muted sealed-fingerprint">
                            SHA-256: {cert.fingerprint}
                          </p>
                        )}
                        <button
                          type="button"
                          className="primary"
                          disabled={!!busy || !cert || !!validation}
                          onClick={() => void encrypt()}
                        >
                          Neu verschlüsseln
                        </button>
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
                        Entschlüsseln, um das vollständige Secret als YAML zu
                        bearbeiten.
                      </div>
                    ) : (
                      <>
                        <YAMLEditor
                          key={selected}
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
                        <span className="muted">
                          Nur Export – keine Änderung im Cluster.
                        </span>
                      </div>
                    )}
                  </section>
                </div>
              </>
            )}
          </section>
        </div>
      )}
    </main>
  );
}
