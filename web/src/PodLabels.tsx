import { useEffect, useState, useRef } from "react";
import { authFetch } from "./authFetch";

type Pod = {
  name: string;
  labels: Record<string, string>;
  excludedLabels: string[];
};
type Row = { id: string; key: string; value: string };
export function PodLabels({
  namespace,
  onChange,
}: {
  namespace: string;
  onChange: (labels: Record<string, string>, error: string) => void;
}) {
  const nextId = useRef(0);
  const [rows, setRows] = useState<Row[]>([]),
    [pods, setPods] = useState<Pod[]>([]),
    [selected, setSelected] = useState("");
  const [checked, setChecked] = useState<string[]>([]),
    [loading, setLoading] = useState(false),
    [error, setError] = useState("");
  const [opened, setOpened] = useState(false),
    [revision, setRevision] = useState(0);
  useEffect(() => {
    if (!opened || !namespace) return;
    const controller = new AbortController();
    setLoading(true);
    setError("");
    setPods([]);
    setSelected("");
    setChecked([]);
    void (async () => {
      try {
        const r = await authFetch(
          `/api/namespaces/${encodeURIComponent(namespace)}/pods`,
          { signal: controller.signal },
        );
        const data = await r.json();
        if (!r.ok) throw new Error(data.error || r.statusText);
        if (!controller.signal.aborted) setPods(data);
      } catch (e) {
        if (!controller.signal.aborted) setError(String(e));
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    })();
    return () => controller.abort();
  }, [namespace, opened, revision]);
  function commit(next: Row[]) {
    setRows(next);
    const labels: Record<string, string> = Object.create(null);
    let validationError = "";
    for (const row of next) {
      if (!row.key) {
        validationError =
          "Bitte einen Schlüssel für jedes Label eingeben oder die leere Zeile entfernen.";
        continue;
      }
      if (Object.hasOwn(labels, row.key))
        validationError = `Label „${row.key}“ ist mehrfach vorhanden.`;
      labels[row.key] = row.value;
    }
    onChange(labels, validationError);
  }
  function update(id: string, patch: Partial<Row>) {
    commit(rows.map((row) => (row.id === id ? { ...row, ...patch } : row)));
  }
  const pod = pods.find((p) => p.name === selected);
  function copy(keys: string[]) {
    if (!pod) return;
    const next = rows.map((row) => ({ ...row }));
    for (const key of keys) {
      const existing = next.find((row) => row.key === key);
      if (existing) existing.value = pod.labels[key];
      else
        next.push({
          id: String(++nextId.current),
          key,
          value: pod.labels[key],
        });
    }
    commit(next);
  }
  return (
    <details
      className="probe-labels form-layout"
      open={opened}
      onToggle={(e) => setOpened(e.currentTarget.open)}
    >
      <summary>
        Pod-Labels (optional){rows.length > 0 ? ` · ${rows.length}` : ""}
      </summary>
      <p className="muted">
        Eigene Labels hinzufügen oder Labels eines Pods in{" "}
        {namespace || "dem Quell-Namespace"} übernehmen. Bei gleichen Schlüsseln
        überschreibt die Übernahme den bisherigen Wert. Erlaubt sind nur Labels,
        die genau so an einem Pod im Quell-Namespace gesetzt sind, oder
        Schlüssel, die der Administrator freigegeben hat. Service-Mesh-Labels
        sind ohne Freigabe gesperrt.
      </p>
      <label>
        Labels von Pod übernehmen
        <select
          aria-label="Labels von Pod übernehmen"
          value={selected}
          disabled={loading || !namespace}
          onChange={(e) => {
            setSelected(e.target.value);
            setChecked([]);
          }}
        >
          <option value="">Pod auswählen</option>
          {pods.map((p) => (
            <option key={p.name} value={p.name}>
              {p.name} ({Object.keys(p.labels).length} Labels)
            </option>
          ))}
        </select>
      </label>
      <button
        type="button"
        className="secondary"
        disabled={loading || !namespace}
        onClick={() => setRevision((n) => n + 1)}
      >
        Pods aktualisieren
      </button>
      {loading && (
        <p role="status" className="muted">
          Pods werden geladen …
        </p>
      )}
      {error && (
        <p role="alert" className="error">
          Pod-Labels konnten nicht geladen werden: {error}. Manuelle Labels sind
          weiterhin möglich.
        </p>
      )}
      {!loading && !error && opened && pods.length === 0 && (
        <p className="muted">Keine Pods im Quell-Namespace gefunden.</p>
      )}
      {pod && (
        <div className="probe-label-copy">
          <div className="probe-label-options">
            {Object.entries(pod.labels)
              .sort(([a], [b]) => a.localeCompare(b))
              .map(([key, value]) => (
                <label className="checkbox" key={key}>
                  <input
                    type="checkbox"
                    aria-label={`Label ${key} auswählen`}
                    checked={checked.includes(key)}
                    onChange={(e) =>
                      setChecked((old) =>
                        e.target.checked
                          ? [...old, key]
                          : old.filter((k) => k !== key),
                      )
                    }
                  />
                  <code>
                    {key}={value}
                  </code>
                </label>
              ))}
          </div>
          {Object.keys(pod.labels).length === 0 && (
            <p className="muted">Dieser Pod hat keine übernehmbaren Labels.</p>
          )}
          {pod.excludedLabels.length > 0 && (
            <p className="muted">
              Automatische Job-/Tracking-Labels werden nicht übernommen:{" "}
              {pod.excludedLabels.join(", ")}.
            </p>
          )}
          <div className="probe-label-actions">
            <button
              type="button"
              className="secondary"
              disabled={!checked.length}
              onClick={() => copy(checked)}
            >
              Ausgewählte übernehmen
            </button>
            <button
              type="button"
              className="secondary"
              disabled={!Object.keys(pod.labels).length}
              onClick={() => copy(Object.keys(pod.labels))}
            >
              Alle Labels übernehmen
            </button>
          </div>
        </div>
      )}
      <div className="probe-label-rows">
        {rows.map((row, index) => (
          <div className="form-row" key={row.id}>
            <label>
              <span>Schlüssel</span>
              <input
                aria-label={`Label-Schlüssel ${index + 1}`}
                value={row.key}
                placeholder="app.kubernetes.io/name"
                autoComplete="off"
                spellCheck={false}
                onChange={(e) => update(row.id, { key: e.target.value })}
              />
            </label>
            <label>
              <span>Wert</span>
              <input
                aria-label={`Label-Wert ${index + 1}`}
                value={row.value}
                placeholder="my-app"
                autoComplete="off"
                spellCheck={false}
                onChange={(e) => update(row.id, { value: e.target.value })}
              />
            </label>
            <button
              type="button"
              className="secondary"
              aria-label={`Label ${index + 1} entfernen`}
              onClick={() => commit(rows.filter((r) => r.id !== row.id))}
            >
              Entfernen
            </button>
          </div>
        ))}
      </div>
      <div className="probe-label-actions">
        <button
          type="button"
          className="secondary"
          onClick={() =>
            commit([
              ...rows,
              { id: String(++nextId.current), key: "", value: "" },
            ])
          }
        >
          Label hinzufügen
        </button>
        {rows.length > 0 && (
          <button
            type="button"
            className="secondary"
            onClick={() => commit([])}
          >
            Alle Labels entfernen
          </button>
        )}
      </div>
      <p className="muted">
        Die interne Test-ID und Kubernetes-Job-Labels sind reserviert. Ohne
        eigene Vorgabe bleibt app.kubernetes.io/name=connection-master-probe
        gesetzt. Beim Wechsel des Quell-Namespace werden eigene Labels
        zurückgesetzt.
      </p>
    </details>
  );
}
