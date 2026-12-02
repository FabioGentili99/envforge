// Types and calls of envforge's UI API (internal/ui/server.go).

export interface EnvSummary {
  name: string;
  status: string; // running, degraded, down, failed, starting, missing
  running: number;
  nodes: number;
  remote: string[] | null;
  remoteNodes: number; // nodes on remote hosts; `running` counts local ones
  alerts: number;
  spec?: string;
  updated: string;
  system: boolean; // the platform or a host agent
}

export interface NodeInfo {
  node: string;
  host: string;
  dependsOn: string[] | null;
  image: string;
  state: string; // running, exited, paused, created
  health: string; // healthy, unhealthy, starting, ""
  status: string; // "Up 2 minutes"
  ports: string;
  fault?: string; // active chaos fault
}

export interface Alert {
  name: string;
  severity: string;
  env: string;
  node: string;
  summary: string;
  description: string;
  since: string;
  suppressed: boolean;
}

export interface Fault {
  kind: string;
  env: string;
  target: string;
  spec: string;
  until: string;
  running: boolean;
}

export interface SnapshotInfo {
  name: string;
  created: string;
  size: number;
  volumes: number;
  paused: boolean;
}

export interface HistoryEvent {
  env: string;
  kind: string;
  at: string;
  durationNs: number;
  detail: string;
}

export interface EnvDetail {
  name: string;
  status: string;
  nodes: NodeInfo[];
  hosts: string[] | null;
  alerts: Alert[];
  faults: Fault[];
  snapshots: SnapshotInfo[];
  links: { title: string; url: string }[];
  platform: boolean;
  history: HistoryEvent[];
  errors?: string[];
  record?: { specPath: string };
  actionable: boolean; // the UI can change it (ADR-0045)
  jobs: Job[];
  error?: string;
}

export interface Job {
  id: string;
  env: string;
  title: string;
  commands: string[];
  started: string;
  ended?: string;
  running: boolean;
  error?: string;
}

/** A change to an environment; the server builds the envforge commands from it. */
export interface ActionRequest {
  action: "up" | "down" | "restart" | "chaos" | "heal" | "experiment";
  volumes?: boolean;
  kind?: string;
  node?: string;
  value?: string;
  duration?: string;
  jitter?: string;
  cpu?: number;
  memory?: string;
  neighbor?: boolean;
  others?: string[];
  file?: string;
}

export interface SpecFile {
  path: string;
  content: string;
  experiments: { file: string; name: string; description?: string }[];
}

export interface CheckResult {
  ok: boolean;
  info?: { name: string; nodes: number };
  error?: string;
}

// Every change carries this header: a page on another site can't add it (ADR-0045).
async function send<T>(method: string, url: string, body?: unknown): Promise<T> {
  const r = await fetch(url, {
    method,
    headers: { "Content-Type": "application/json", "X-Envforge": "1" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await r.text();
  let data: any;
  try {
    data = JSON.parse(text);
  } catch {
    data = { error: text.trim() || r.statusText };
  }
  if (!r.ok && !(r.status === 422 && "ok" in data)) throw new Error(data.error ?? r.statusText);
  return data as T;
}

const envURL = (env: string) => `/api/environments/${encodeURIComponent(env)}`;

export const runAction = (env: string, req: ActionRequest) => send<Job>("POST", `${envURL(env)}/actions`, req);
export const cancelJob = (id: string) => send<Job>("POST", `/api/jobs/${encodeURIComponent(id)}/cancel`);
export const checkSpec = (env: string, content: string) => send<CheckResult>("POST", `${envURL(env)}/spec/check`, { content });
export const saveSpec = (env: string, content: string) => send<CheckResult & { saved?: boolean }>("PUT", `${envURL(env)}/spec`, { content });

export async function fetchSpec(env: string): Promise<SpecFile> {
  const r = await fetch(`${envURL(env)}/spec`);
  if (!r.ok) throw new Error((await r.json()).error ?? r.statusText);
  return r.json();
}

/** Streams a job's output; onDone gets the finished job. Returns the unsubscribe function. */
export function streamJob(id: string, onChunk: (s: string) => void, onDone: (j: Job) => void): () => void {
  const es = new EventSource(`/api/jobs/${encodeURIComponent(id)}/output`);
  es.onmessage = (ev) => onChunk(JSON.parse(ev.data));
  es.addEventListener("done", (ev) => {
    onDone(JSON.parse((ev as MessageEvent).data));
    es.close();
  });
  return () => es.close();
}

export async function fetchEnvironments(): Promise<EnvSummary[]> {
  const r = await fetch("/api/environments");
  if (!r.ok) throw new Error((await r.json()).error ?? r.statusText);
  return r.json();
}

/** Subscribes to live updates of an environment; returns the unsubscribe function. */
export function watchEnvironment(env: string, onData: (d: EnvDetail) => void, onError: (e: string) => void): () => void {
  const es = new EventSource(`/api/environments/${encodeURIComponent(env)}/events`);
  es.onmessage = (ev) => {
    const d = JSON.parse(ev.data) as EnvDetail;
    if (d.error) return onError(d.error);
    // Go encodes empty slices as null: never let one reach the components.
    d.nodes ??= [];
    d.alerts ??= [];
    d.faults ??= [];
    d.snapshots ??= [];
    d.links ??= [];
    d.history ??= [];
    d.jobs ??= [];
    onData(d);
  };
  es.onerror = () => onError("connection to envforge ui lost, retrying…");
  return () => es.close();
}

/** Streams log lines (the last 200, then new ones); returns the unsubscribe function. */
export function streamLogs(env: string, node: string | null, onLine: (line: string) => void, onFailure: (e: string) => void): () => void {
  const q = node ? `?node=${encodeURIComponent(node)}` : "";
  const es = new EventSource(`/api/environments/${encodeURIComponent(env)}/logs${q}`);
  es.onmessage = (ev) => onLine(JSON.parse(ev.data));
  es.addEventListener("failure", (ev) => {
    onFailure(JSON.parse((ev as MessageEvent).data));
    es.close();
  });
  return () => es.close();
}

export function ago(iso: string): string {
  const t = new Date(iso).getTime();
  if (!t || t < 0) return "-";
  const s = Math.max(0, (Date.now() - t) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 172800) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function bytes(n: number): string {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)} GiB`;
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MiB`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(1)} KiB`;
  return `${n} B`;
}
