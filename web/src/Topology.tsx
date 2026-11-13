import { authFetch } from "./authFetch";
import { useEffect, useRef, useState } from "react";

type Status = "allowed" | "partial" | "blocked" | "unknown" | "empty";
type Decision = { status: Status; reasons: string[] };
type Pair = {
  source: string;
  target: string;
  status: Status;
  egress: Decision;
  ingress: Decision;
};
type Connection = {
  source: string;
  target: string;
  status: Status;
  allowed: number;
  blocked: number;
  unknown: number;
  pairs: Pair[];
};
type Namespace = { name: string; podCount: number; errors: string[] };
type Snapshot = {
  observedAt: string;
  protocol: string;
  port: number;
  namespaces: Namespace[];
  connections: Connection[];
};
const names: Record<Status, string> = {
  allowed: "Erlaubt",
  partial: "Teilweise erlaubt",
  blocked: "Blockiert",
  unknown: "Unbekannt",
  empty: "Keine Pods",
};

export function Topology() {
  const [data, setData] = useState<Snapshot>();
  const [protocol, setProtocol] = useState("TCP"),
    [port, setPort] = useState(443);
  const [direction, setDirection] = useState<"outgoing" | "incoming">(
    "outgoing",
  );
  const [namespace, setNamespace] = useState("");
  const [peer, setPeer] = useState("");
  const incoming = direction === "incoming";
  function chooseNamespace(value: string) {
    setNamespace(value);
    setPeer("");
  }
  const [loading, setLoading] = useState(false),
    [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);
  async function load(protocol: string, port: number) {
    pending.current?.abort();
    const controller = new AbortController();
    pending.current = controller;
    setLoading(true);
    setError("");
    try {
      const response = await authFetch(
        `/api/network-policy-topology?protocol=${encodeURIComponent(protocol)}&port=${port}`,
        { signal: controller.signal },
      );
      const result = await response.json();
      if (!response.ok) throw new Error(result.error || response.statusText);
      if (!controller.signal.aborted) {
        setData(result);
        setPeer("");
        setNamespace((old) =>
          result.namespaces.some((n: Namespace) => n.name === old)
            ? old
            : result.namespaces[0]?.name || "",
        );
      }
    } catch (e) {
      if (!controller.signal.aborted) setError(String(e));
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }
  useEffect(() => {
    void load("TCP", 443);
    return () => pending.current?.abort();
  }, []);
  const edges =
    data?.connections.filter((c) =>
      incoming ? c.target === namespace : c.source === namespace,
    ) || [];
  const selected =
    edges.find((c) => (incoming ? c.source : c.target) === peer) || edges[0];
  const peers = data?.namespaces.filter((n) => n.name !== namespace) || [];
  const focalNode = data?.namespaces.find((n) => n.name === namespace);
  const height = Math.max(320, peers.length * 94 + 40);
  const focalX = incoming ? 565 : 8;
  const focalCenter = incoming ? 685 : 123;
  const peerX = incoming ? 8 : 565;
  const peerCenter = incoming ? 123 : 685;
  const keyAction = (event: React.KeyboardEvent, action: () => void) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      action();
    }
  };
  return (
    <main className="topology-page">
      <section className="card topology-toolbar">
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void load(protocol, port);
          }}
        >
          <label>
            Protokoll
            <select
              aria-label="Protokoll"
              value={protocol}
              onChange={(e) => setProtocol(e.target.value)}
            >
              <option>TCP</option>
              <option>UDP</option>
              <option>SCTP</option>
            </select>
          </label>
          <label>
            Zielport
            <input
              type="number"
              aria-label="Zielport"
              required
              min={1}
              max={65535}
              value={port}
              onChange={(e) => setPort(Number(e.target.value))}
            />
          </label>
          <button className="primary" disabled={loading}>
            {loading ? "Wird ausgewertet …" : "Anwenden / aktualisieren"}
          </button>
        </form>
        {data && (
          <p className="muted">
            Angezeigter Snapshot: {data.protocol} {data.port} ·{" "}
            {new Date(data.observedAt).toLocaleString()} · nach Auswahl der
            Filter aktualisieren
          </p>
        )}
        {loading && (
          <p role="status">
            Namespace-Labels, Pods und NetworkPolicies werden geladen …
          </p>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
            {data &&
              " Die angezeigten Ergebnisse stammen weiterhin vom letzten erfolgreichen Snapshot."}
          </p>
        )}
      </section>
      {data && (
        <>
          {data.namespaces.some((n) => n.errors.length > 0) && (
            <section role="alert" className="error">
              <strong>
                Snapshot unvollständig: betroffene Verbindungen bleiben
                unbekannt.
              </strong>
              {data.namespaces
                .filter((n) => n.errors.length > 0)
                .map((n) => (
                  <div key={n.name}>
                    <strong>{n.name}</strong>
                    <ul>
                      {n.errors.map((e) => (
                        <li key={e}>{e}</li>
                      ))}
                    </ul>
                  </div>
                ))}
            </section>
          )}
          <div className="topology-layout">
            <section className="card graph-panel">
              <h2>Kommunikationsgraph</h2>
              <div
                className="segmented topology-direction"
                role="group"
                aria-label="Verbindungsrichtung"
              >
                {(
                  [
                    ["outgoing", "Ausgehend"],
                    ["incoming", "Eingehend"],
                  ] as const
                ).map(([value, label]) => (
                  <button
                    type="button"
                    key={value}
                    aria-pressed={direction === value}
                    onClick={() => {
                      setDirection(value);
                      setPeer("");
                    }}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <label>
                {incoming ? "Ziel-Namespace" : "Quell-Namespace"}
                <select
                  aria-label={incoming ? "Ziel-Namespace" : "Quell-Namespace"}
                  value={namespace}
                  onChange={(e) => chooseNamespace(e.target.value)}
                >
                  {data.namespaces.map((n) => (
                    <option key={n.name}>{n.name}</option>
                  ))}
                </select>
              </label>
              <p className="muted">
                {incoming
                  ? "Welche Namespaces dürfen auf diesen Namespace zugreifen?"
                  : "Auf welche Namespaces darf dieser Namespace zugreifen?"}{" "}
                Pfeil anklicken: Verbindung auswählen. Namespace anklicken: als{" "}
                {incoming ? "neues Ziel" : "neue Quelle"} wählen. Bewertet
                werden Egress der Quelle und Ingress des Ziels für den
                angezeigten Zielport.
              </p>
              <div className="graph-legend">
                {(Object.keys(names) as Status[]).map((status) => (
                  <span key={status} className={`policy-state ${status}`}>
                    {names[status]}
                  </span>
                ))}
              </div>
              {data.namespaces.length < 2 ? (
                <p className="empty">
                  Mindestens zwei konfigurierte Namespaces sind für eine
                  Verbindung nötig.
                </p>
              ) : (
                <div className="graph-scroll">
                  <svg
                    className="policy-graph"
                    viewBox={`0 0 820 ${height}`}
                    role="group"
                    aria-label={`NetworkPolicy-Freigaben ${incoming ? "nach" : "von"} ${namespace} für ${data.protocol} ${data.port}`}
                  >
                    <defs>
                      {(Object.keys(names) as Status[]).map((status) => (
                        <marker
                          key={status}
                          id={`arrow-${status}`}
                          viewBox="0 0 10 10"
                          refX="9"
                          refY="5"
                          markerWidth="7"
                          markerHeight="7"
                          orient="auto-start-reverse"
                        >
                          <path
                            className={`arrow-fill ${status}`}
                            d="M 0 0 L 10 5 L 0 10 z"
                          />
                        </marker>
                      ))}
                    </defs>
                    {peers.map((n, index) => {
                      const edge = edges.find(
                        (c) => (incoming ? c.source : c.target) === n.name,
                      );
                      if (!edge) return null;
                      const y = 65 + index * 94;
                      const path = incoming
                        ? `M 238 ${y} C 390 ${y}, 390 ${height / 2}, 565 ${height / 2}`
                        : `M 238 ${height / 2} C 390 ${height / 2}, 390 ${y}, 565 ${y}`;
                      return (
                        <g key={n.name}>
                          <g
                            className={`graph-edge ${edge.status} ${selected === edge ? "selected" : ""}`}
                            role="button"
                            tabIndex={0}
                            aria-label={`${edge.source} nach ${edge.target}: ${names[edge.status]}`}
                            aria-pressed={selected === edge}
                            onClick={() => setPeer(n.name)}
                            onKeyDown={(e) =>
                              keyAction(e, () => setPeer(n.name))
                            }
                          >
                            <title>{`${edge.source} → ${edge.target}: ${names[edge.status]}`}</title>
                            <path className="edge-hit" d={path} />
                            <path
                              className="edge-line"
                              d={path}
                              markerEnd={`url(#arrow-${edge.status})`}
                            />
                            <text x={414} y={y - 12} textAnchor="middle">
                              {names[edge.status]}
                            </text>
                          </g>
                          <g
                            className="graph-node"
                            role="button"
                            tabIndex={0}
                            aria-label={`${n.name} als ${incoming ? "Ziel" : "Quelle"} wählen, ${n.podCount} Pods`}
                            onClick={() => chooseNamespace(n.name)}
                            onKeyDown={(e) =>
                              keyAction(e, () => chooseNamespace(n.name))
                            }
                          >
                            <title>{n.name}</title>
                            <rect
                              x={peerX}
                              y={y - 30}
                              width={incoming ? 230 : 240}
                              height={60}
                              rx={10}
                            />
                            <text x={peerCenter} y={y - 2} textAnchor="middle">
                              {n.name.length > 29
                                ? n.name.slice(0, 27) + "…"
                                : n.name}
                            </text>
                            <text
                              className="node-count"
                              x={peerCenter}
                              y={y + 17}
                              textAnchor="middle"
                            >
                              {incoming ? "QUELLE" : "ZIEL"} · {n.podCount} Pods
                              {n.errors.length ? " · Lesefehler" : ""}
                            </text>
                          </g>
                        </g>
                      );
                    })}
                    <g className="graph-node focal-node">
                      <title>{namespace}</title>
                      <rect
                        x={focalX}
                        y={height / 2 - 34}
                        width={incoming ? 240 : 230}
                        height={68}
                        rx={10}
                      />
                      <text
                        x={focalCenter}
                        y={height / 2 - 5}
                        textAnchor="middle"
                      >
                        {namespace.length > 28
                          ? namespace.slice(0, 26) + "…"
                          : namespace}
                      </text>
                      <text
                        className="node-count"
                        x={focalCenter}
                        y={height / 2 + 16}
                        textAnchor="middle"
                      >
                        {incoming ? "ZIEL" : "QUELLE"} · {focalNode?.podCount}{" "}
                        Pods
                        {focalNode?.errors.length ? " · Lesefehler" : ""}
                      </text>
                    </g>
                  </svg>
                </div>
              )}
            </section>
          </div>
        </>
      )}
    </main>
  );
}
