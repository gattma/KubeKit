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

function ConnectionDetails({ connection }: { connection: Connection }) {
  return (
    <section className="policy-details">
      <h2>Verbindungsdetails</h2>
      <p>{connection.source} → {connection.target}</p>
      <span className={`policy-state ${connection.status}`}>
        {names[connection.status]}
      </span>
      <div className="pair-counts">
        <span>{connection.allowed} erlaubt</span>
        <span>{connection.blocked} blockiert</span>
        <span>{connection.unknown} unbekannt</span>
      </div>
      {connection.pairs?.length ? (
        <div className="pod-pairs">
          {connection.pairs.map((pair) => (
            <details key={`${pair.source}/${pair.target}`}>
              <summary>
                {pair.source} → {pair.target} · {names[pair.status]}
              </summary>
              {([["Egress", pair.egress], ["Ingress", pair.ingress]] as const).map(([label, decision]) => (
                <div key={label}>
                  <h3>{label} · {names[decision.status]}</h3>
                  <ul>
                    {decision.reasons?.map((reason) => <li key={reason}>{reason}</li>)}
                  </ul>
                </div>
              ))}
            </details>
          ))}
        </div>
      ) : (
        <p className="muted">Keine Pod-Paare für diese Verbindung.</p>
      )}
    </section>
  );
}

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
  const nodeWidth = 192;
  const nodeHeight = 44;
  const leftX = 24;
  const rightX = 544;
  const graphWidth = rightX + nodeWidth + leftX;
  const rowGap = 64;
  const height = Math.max(128, peers.length * rowGap + 24);
  const focalY = height / 2;
  const firstPeerY = focalY - ((peers.length - 1) * rowGap) / 2;
  const focalX = incoming ? rightX : leftX;
  const peerX = incoming ? leftX : rightX;
  const keyAction = (event: React.KeyboardEvent, action: () => void) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      action();
    }
  };
  return (
    <div className="topology-page">
      <section className="topology-toolbar form-layout">
        <form
          className="form-row"
          onSubmit={(e) => {
            e.preventDefault();
            void load(protocol, port);
          }}
        >
          <label>
            <span>Protokoll</span>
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
            <span>Zielport</span>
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
            <section className="graph-panel">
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
                    viewBox={`0 0 ${graphWidth} ${height}`}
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
                          markerWidth="9"
                          markerHeight="9"
                          markerUnits="userSpaceOnUse"
                          orient="auto"
                        >
                          <path
                            className={`arrow-tip ${status}`}
                            d="M2 1l7 4-7 4"
                          />
                        </marker>
                      ))}
                    </defs>
                    {peers.map((n, index) => {
                      const edge = edges.find(
                        (c) => (incoming ? c.source : c.target) === n.name,
                      );
                      if (!edge) return null;
                      const y = firstPeerY + index * rowGap;
                      const fromY = incoming ? y : focalY;
                      const toY = incoming ? focalY : y;
                      const midX = graphWidth / 2;
                      const path = `M ${leftX + nodeWidth} ${fromY} C ${midX} ${fromY}, ${midX} ${toY}, ${rightX - 3} ${toY}`;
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
                            <text x={midX} y={(fromY + toY) / 2 - 8} textAnchor="middle">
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
                              y={y - nodeHeight / 2}
                              width={nodeWidth}
                              height={nodeHeight}
                              rx={6}
                            />
                            <text x={peerX + nodeWidth / 2} y={y - 3} textAnchor="middle">
                              {n.name.length > 24
                                ? n.name.slice(0, 23) + "…"
                                : n.name}
                            </text>
                            <text
                              className="node-count"
                              x={peerX + nodeWidth / 2}
                              y={y + 12}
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
                        y={focalY - nodeHeight / 2}
                        width={nodeWidth}
                        height={nodeHeight}
                        rx={6}
                      />
                      <text
                        x={focalX + nodeWidth / 2}
                        y={focalY - 3}
                        textAnchor="middle"
                      >
                        {namespace.length > 24
                          ? namespace.slice(0, 23) + "…"
                          : namespace}
                      </text>
                      <text
                        className="node-count"
                        x={focalX + nodeWidth / 2}
                        y={focalY + 12}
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
            {selected && <ConnectionDetails connection={selected} />}
          </div>
        </>
      )}
    </div>
  );
}
