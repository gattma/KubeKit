import { createContext } from "react";
import { authFetch } from "./authFetch";

type Image = { id: string; displayName: string; description?: string; image: string };
type Config = { enabled: boolean; images?: Image[]; maxLifetimeSeconds?: number };
export type Pod = { id: string; namespace: string; pod?: string; image: string; imageId: string; state: string; message?: string; terminal: boolean; expiresAt?: string };
type Inventory = { items: Pod[]; errors: Record<string, string> };
type ActionArea = "launch" | "inventory";
type State = {
  config?: Config;
  inventory: Inventory;
  namespaces: string[];
  namespace: string;
  imageId: string;
  updated?: string;
  busy: boolean;
  error?: string;
  actionError?: { area: ActionArea; text: string };
};

export const path = (pod: Pod) => `/api/debug-pods/${encodeURIComponent(pod.namespace)}/${encodeURIComponent(pod.id)}`;
export const DebugContext = createContext<DebugData | null>(null);

async function api<T>(url: string, init: RequestInit): Promise<T> {
  const response = await authFetch(url, init);
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || "Anfrage fehlgeschlagen.");
  return data;
}

async function load(signal: AbortSignal) {
  const configRequest = api<Config>("/api/debug-pods/config", { signal });
  // Observe rejection immediately even if config is slow or disables the page.
  const choices = api<{ namespaces: string[] }>("/api/namespaces", { signal })
    .catch((error: unknown) => ({ error }));
  const config = await configRequest;
  if (!config.enabled) return { config, namespaces: [], inventory: { items: [], errors: {} } };
  signal.throwIfAborted();
  const [ns, inventory] = await Promise.all([choices, api<Inventory>("/api/debug-pods", { signal })]);
  if ("error" in ns) throw ns.error;
  return { config, namespaces: ns.namespaces, inventory };
}

// One instance per authenticated Shell. Only the active page subscribes.
export class DebugData {
  private state: State = {
    inventory: { items: [], errors: {} }, namespaces: [], namespace: "", imageId: "", busy: false,
  };
  private listeners = new Set<() => void>();
  private current?: AbortController;
  snapshot = () => this.state;
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };

  private update(patch: Partial<State>) {
    this.state = { ...this.state, ...patch };
    this.listeners.forEach(listener => listener());
  }

  select(choice: Pick<State, "namespace"> | Pick<State, "imageId">) {
    this.update(choice);
  }

  dispose() {
    this.current?.abort();
  }

  ensureLoaded() {
    if (!this.state.config && !this.state.error && !this.state.busy) return this.refresh();
  }

  async refresh() {
    if (this.state.busy) return;
    await this.run();
  }

  async action(area: ActionArea, mutate: (signal: AbortSignal) => Promise<void>) {
    if (this.state.busy || this.state.error) return;
    await this.run({ area, mutate });
  }

  launch() {
    const { namespace, imageId } = this.state;
    if (!namespace || !imageId) return;
    return this.action("launch", signal => api<void>("/api/debug-pods", {
      method: "POST", signal, headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ namespace, imageId }),
    }));
  }

  private async run(action?: { area: ActionArea; mutate: (signal: AbortSignal) => Promise<void> }) {
    const controller = new AbortController();
    this.current = controller;
    const { signal } = controller;
    this.update({ busy: true, actionError: undefined });
    let area = action?.area;
    try {
      if (action) {
        await action.mutate(signal);
        if (signal.aborted) return;
        area = undefined;
      }
      const data = await load(signal);
      if (signal.aborted) return;
      const { namespace, imageId } = this.state;
      const images = data.config.images ?? [];
      this.update({
        ...data,
        namespace: data.namespaces.includes(namespace) ? namespace : data.namespaces[0] ?? "",
        imageId: images.some(image => image.id === imageId) ? imageId : images[0]?.id ?? "",
        updated: new Date().toLocaleString(), error: undefined,
      });
    } catch (error) {
      if (signal.aborted) return;
      const text = error instanceof Error ? error.message : "Anfrage fehlgeschlagen.";
      this.update(area ? { actionError: { area, text } } : { error: text });
    } finally {
      if (!signal.aborted) {
        controller.abort(); // Cancel unused requests, e.g. when disabled.
        this.current = undefined;
        this.update({ busy: false });
      }
    }
  }
}
