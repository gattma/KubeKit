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
};
type ConnectionDetail = Connection & { observedAt: string; pairs: Pair[] };
type Direction = "outgoing" | "incoming";
type GatewayRoute = {
  destination: string;
  excludedCIDRs: string[];
  egressCIDRs?: string[];
  azAffinity?: string;
  gateways: { egressIP?: string; interface?: string; maxGatewayNodes?: number }[];
  podCount: number;
  ambiguous: boolean;
};
type GatewayTopology = {
  state: "available" | "absent" | "unavailable" | "partial";
  routes: GatewayRoute[];
};
type Namespace = { name: string; podCount: number; errors: string[] };
type Snapshot = {
  observedAt: string;
  protocol: string;
  port: number;
  namespace: string;
  direction: Direction;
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

function ConnectionDetails({ connection }: { connection: ConnectionDetail }) {
  return (
    <section className="policy-details">
      <h2>Verbindungsdetails</h2>
      <p>{connection.source} → {connection.target}</p>
      <p className="muted">Stand: {new Date(connection.observedAt).toLocaleString()}</p>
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

async function getTopology<T>(path: string, signal: AbortSignal): Promise<T> {
  const response = await authFetch(`/api/network-policy-topology${path}`, { signal, cache: "no-store" });
  const result = await response.json();
  if (!response.ok) throw new Error(result.error || response.statusText);
  return result;
}

function GatewayDetails({ route, namespace }: { route: GatewayRoute; namespace: string }) {
  return (
    <section className="policy-details">
      <h2>Isovalent-Egress-Gateway</h2>
      <p>{namespace} → {route.destination}</p>
      <p>Konfigurierte Route für {route.podCount} {route.podCount === 1 ? "Pod" : "Pods"}.</p>
      {route.ambiguous && (
        <p role="status">Für dieselben Pods überschneiden sich Zielbereiche mehrerer Gateway-Policies. Die Gateway-Auswahl ist mehrdeutig.</p>
      )}
      {route.excludedCIDRs.length > 0 && <p>Ausgenommene Zielnetze: {route.excludedCIDRs.join(", ")}</p>}
      {route.egressCIDRs?.length ? <p>Pool für Egress-IP-Adressen: {route.egressCIDRs.join(", ")}</p> : null}
      {route.azAffinity && <p>Zonenaffinität: {route.azAffinity}</p>}
      <h3>Gateway-Gruppen</h3>
      <ol>
        {route.gateways.map((gateway, index) => (
          <li key={index}>
            {gateway.egressIP && <div>Egress-IP: {gateway.egressIP}</div>}
            {gateway.interface && <div>Netzwerkschnittstelle: {gateway.interface}</div>}
            {!gateway.egressIP && !gateway.interface && <div>Egress-IP automatisch ausgewählt</div>}
            {gateway.maxGatewayNodes !== undefined && <div>Maximale Anzahl Gateway-Nodes: {gateway.maxGatewayNodes}</div>}
          </li>
        ))}
      </ol>
    </section>
  );
}

export function Topology() {
  const [data, setData] = useState<Snapshot>();
  const [protocol, setProtocol] = useState("TCP"),
    [port, setPort] = useState(443);
  const [peer, setPeer] = useState("");
  const [detail, setDetail] = useState<ConnectionDetail>();
  const [detailError, setDetailError] = useState("");
  const [gateways, setGateways] = useState<GatewayTopology>();
  const [gatewayLoading, setGatewayLoading] = useState(false);
  const [gatewaySelection, setGatewaySelection] = useState<number>();
  const [showOtherConnections, setShowOtherConnections] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const pending = useRef<AbortController | null>(null);
  const pendingDetail = useRef<AbortController | null>(null);
  const direction = data?.direction ?? "outgoing";
  const namespace = data?.namespace ?? "";
  const incoming = direction === "incoming";

  function clearDetail() {
    pendingDetail.current?.abort();
    setPeer("");
    setDetail(undefined);
    setDetailError("");
  }

  async function loadGateways(namespace: string, signal: AbortSignal) {
    setGatewayLoading(true);
    try {
      const query = new URLSearchParams({ namespace });
      const result = await getTopology<GatewayTopology>(`/gateways?${query}`, signal);
      if (!signal.aborted) setGateways(result);
    } catch {
      if (!signal.aborted) setGateways({ state: "unavailable", routes: [] });
    } finally {
      if (!signal.aborted) setGatewayLoading(false);
    }
  }

  async function load(protocol: string, port: number, namespace = "", direction: Direction = "outgoing") {
    pending.current?.abort();
    clearDetail();
    setGateways(undefined);
    setGatewayLoading(false);
    setGatewaySelection(undefined);
    const controller = new AbortController();
    pending.current = controller;
    setLoading(true);
    setError("");
    try {
      const query = new URLSearchParams({ view: "summary", protocol, port: String(port), namespace, direction });
      const result = await getTopology<Snapshot>(`?${query}`, controller.signal);
      if (!controller.signal.aborted) {
        setData(result);
        if (result.direction === "outgoing" && result.namespace) {
          void loadGateways(result.namespace, controller.signal);
        }
      }
    } catch (e) {
      if (!controller.signal.aborted) setError(String(e));
    } finally {
      if (!controller.signal.aborted) setLoading(false);
    }
  }

  async function chooseConnection(edge: Connection) {
    if (!data || loading) return;
    clearDetail();
    setGatewaySelection(undefined);
    setPeer(incoming ? edge.source : edge.target);
    const controller = new AbortController();
    pendingDetail.current = controller;
    const query = new URLSearchParams({
      source: edge.source, target: edge.target, protocol: data.protocol, port: String(data.port),
    });
    try {
      const result = await getTopology<ConnectionDetail>(`/details?${query}`, controller.signal);
      if (!controller.signal.aborted) setDetail(result);
    } catch (e) {
      if (!controller.signal.aborted) setDetailError(String(e));
    }
  }

  function chooseNamespace(value: string) {
    if (data) void load(data.protocol, data.port, value, direction);
  }

  useEffect(() => {
    void load("TCP", 443);
    return () => {
      pending.current?.abort();
      pendingDetail.current?.abort();
    };
  }, []);
  const edges = data?.connections.filter((edge) => showOtherConnections || edge.status === "allowed") ?? [];
  const edgeByPeer = new Map(edges.map((edge) => [incoming ? edge.source : edge.target, edge]));
  const peers = data?.namespaces.filter((n) => edgeByPeer.has(n.name)) ?? [];
  const selected = edgeByPeer.get(peer);
  const routes = gateways?.routes ?? [];
  const selectedRoute = gatewaySelection === undefined ? undefined : routes[gatewaySelection];
  const statuses = (Object.keys(names) as Status[]).filter((status) => showOtherConnections || status === "allowed");
  const focalNode = data?.namespaces.find((n) => n.name === namespace);
  const nodeWidth = 192;
  const nodeHeight = 44;
  const leftX = 24;
  const rightX = 544;
  const graphWidth = rightX + nodeWidth + leftX;
  const rowGap = 64;
  const rowCount = peers.length + routes.length;
  const height = Math.max(128, rowCount * rowGap + 24);
  const focalY = height / 2;
  const firstPeerY = focalY - ((rowCount - 1) * rowGap) / 2;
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
            void load(protocol, port, namespace, direction);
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
                    onClick={() => void load(data.protocol, data.port, namespace, value)}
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
              <label className="checkbox">
                <input
                  type="checkbox"
                  checked={showOtherConnections}
                  onChange={(e) => {
                    setShowOtherConnections(e.target.checked);
                    if (!e.target.checked && selected?.status !== "allowed") clearDetail();
                  }}
                />
                Weitere Verbindungen anzeigen
              </label>
              <div className="graph-legend">
                {statuses.map((status) => (
                  <span key={status} className={`policy-state ${status}`}>
                    {names[status]}
                  </span>
                ))}
                {routes.length > 0 && (
                  <span className="policy-state gateway-route">Isovalent-Gateway-Route</span>
                )}
              </div>
              {gatewayLoading && <p role="status">Gateway-Routen werden geladen …</p>}
              {gateways?.state === "unavailable" && <p role="status">Isovalent-Gateway-Daten sind nicht verfügbar.</p>}
              {gateways?.state === "partial" && <p role="status">Einige Isovalent-Gateway-Routen sind nicht eindeutig auswertbar.</p>}
              {!peers.length && (
                <p className="empty">
                  {showOtherConnections ? "Keine Namespace-Verbindungen." : "Keine erlaubten Namespace-Verbindungen."}
                </p>
              )}
              {rowCount > 0 && (
                <div className="graph-scroll">
                  <svg
                    className="policy-graph"
                    viewBox={`0 0 ${graphWidth} ${height}`}
                    role="group"
                    aria-label={`Kommunikationsgraph ${incoming ? "nach" : "von"} ${namespace} für ${data.protocol} ${data.port}`}
                  >
                    <defs>
                      {statuses.map((status) => (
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
                      {routes.length > 0 && (
                        <marker id="arrow-gateway-route" viewBox="0 0 10 10" refX="9" refY="5"
                          markerWidth="9" markerHeight="9" markerUnits="userSpaceOnUse" orient="auto">
                          <path className="arrow-tip gateway-route" d="M2 1l7 4-7 4" />
                        </marker>
                      )}
                    </defs>
                    {peers.map((n, index) => {
                      const edge = edgeByPeer.get(n.name);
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
                            tabIndex={loading ? -1 : 0}
                            aria-disabled={loading}
                            aria-label={`${edge.source} nach ${edge.target}: ${names[edge.status]}`}
                            aria-pressed={selected === edge}
                            onClick={() => void chooseConnection(edge)}
                            onKeyDown={(e) => keyAction(e, () => void chooseConnection(edge))}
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
                    {routes.map((route, index) => {
                      const y = firstPeerY + (peers.length + index) * rowGap;
                      const midX = graphWidth / 2;
                      const path = `M ${leftX + nodeWidth} ${focalY} C ${midX} ${focalY}, ${midX} ${y}, ${rightX - 3} ${y}`;
                      const chooseRoute = () => {
                        clearDetail();
                        setGatewaySelection(index);
                      };
                      return (
                        <g key={index}>
                          <g
                            className={`graph-edge gateway-route${selectedRoute === route ? " selected" : ""}`}
                            role="button"
                            tabIndex={0}
                            aria-pressed={selectedRoute === route}
                            aria-label={`Isovalent-Gateway-Route ${index + 1} nach ${route.destination}${route.ambiguous ? ", mehrdeutig" : ""}`}
                            onClick={chooseRoute}
                            onKeyDown={(event) => keyAction(event, chooseRoute)}
                          >
                            <path className="edge-hit" d={path} />
                            <path className="edge-line" d={path} markerEnd="url(#arrow-gateway-route)" />
                            <text x={midX} y={(focalY + y) / 2 - 8} textAnchor="middle">
                              {route.ambiguous ? "Gateway · mehrdeutig" : "Gateway"}
                            </text>
                          </g>
                          <g className="graph-node gateway-destination">
                            <rect x={rightX} y={y - nodeHeight / 2} width={nodeWidth} height={nodeHeight} rx={6} />
                            <text x={rightX + nodeWidth / 2} y={y - 3} textAnchor="middle">{route.destination}</text>
                            <text className="node-count" x={rightX + nodeWidth / 2} y={y + 12} textAnchor="middle">
                              ZIELNETZ · {route.podCount} {route.podCount === 1 ? "Pod" : "Pods"}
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
            {selectedRoute && <GatewayDetails route={selectedRoute} namespace={namespace} />}
            {selected && (detail ? (
              <ConnectionDetails connection={detail} />
            ) : (
              <section className="policy-details">
                <h2>Verbindungsdetails</h2>
                <p>{selected.source} → {selected.target}</p>
                {detailError ? (
                  <p role="alert" className="error">{detailError}</p>
                ) : (
                  <p role="status">Verbindungsdetails werden geladen …</p>
                )}
              </section>
            ))}
          </div>
        </>
      )}
    </div>
  );
}
