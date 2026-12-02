const tone: Record<string, string> = {
  running: "ok",
  healthy: "ok",
  up: "ok",
  degraded: "warn",
  starting: "warn",
  paused: "muted",
  created: "muted",
  down: "muted",
  missing: "bad",
  failed: "bad",
  exited: "bad",
  unhealthy: "bad",
};

export default function StatusPill({ status }: { status: string }) {
  return <span className={`pill ${tone[status] ?? "muted"}`}>{status || "-"}</span>;
}
