import { useState } from "react";
import { ActionRequest, NodeInfo } from "../api";

// The faults of `envforge chaos`, with what each needs (ADR-0034, ADR-0035).
const KINDS: Record<string, { label: string; help: string; timed: boolean }> = {
  latency: { label: "Latency", help: "Delay every TCP response of the node.", timed: true },
  loss: { label: "Packet loss", help: "Drop a share of the packets the node sends.", timed: true },
  partition: { label: "Partition", help: "Cut the node off from others (both directions).", timed: true },
  pause: { label: "Pause", help: "Freeze the node's processes (docker pause), like a long GC.", timed: true },
  kill: { label: "Kill", help: "SIGKILL, like a crash; started again after the duration.", timed: true },
  stress: { label: "Stress", help: "Burn CPU and/or memory inside the node's limits.", timed: true },
  restart: { label: "Restart", help: "Graceful restart (SIGTERM, then start).", timed: false },
};

/** Builds the equivalent command line, shown before confirming. */
export function chaosCommand(env: string, r: ActionRequest): string {
  const parts = ["envforge chaos", r.kind!, "--env", env];
  if (r.duration) parts.push("-d", r.duration);
  if (r.jitter) parts.push("--jitter", r.jitter);
  if (r.cpu) parts.push("--cpu", String(r.cpu));
  if (r.memory) parts.push("--memory", r.memory);
  if (r.neighbor) parts.push("--neighbor");
  parts.push(r.node!);
  if (r.value) parts.push(r.value);
  if (r.others?.length) parts.push(r.others.join(","));
  return parts.join(" ");
}

export default function ChaosForm({ node, nodes, busy, onSubmit }: { node: NodeInfo; nodes: NodeInfo[]; busy: boolean; onSubmit: (r: ActionRequest) => void }) {
  const [kind, setKind] = useState("latency");
  const [value, setValue] = useState("200ms");
  const [jitter, setJitter] = useState("");
  const [duration, setDuration] = useState("2m");
  const [cpu, setCpu] = useState(1);
  const [memory, setMemory] = useState("");
  const [others, setOthers] = useState<string[]>([]);
  const k = KINDS[kind];

  const pick = (next: string) => {
    setKind(next);
    if (next === "latency") setValue("200ms");
    if (next === "loss") setValue("20");
  };

  const submit = () => {
    const r: ActionRequest = { action: "chaos", kind, node: node.node };
    if (k.timed && duration) r.duration = duration;
    if (kind === "latency") Object.assign(r, { value, jitter: jitter || undefined });
    if (kind === "loss") r.value = value;
    if (kind === "stress") Object.assign(r, { cpu: cpu || undefined, memory: memory || undefined });
    if (kind === "partition" && others.length) r.others = others;
    onSubmit(r);
  };

  const invalid = (kind === "stress" && !cpu && !memory) || ((kind === "latency" || kind === "loss") && !value);
  return (
    <div className="chaos-form">
      <div className="field">
        <label>Fault</label>
        <select value={kind} onChange={(e) => pick(e.target.value)}>
          {Object.entries(KINDS).map(([id, x]) => <option key={id} value={id}>{x.label}</option>)}
        </select>
      </div>
      <p className="muted small">{k.help}</p>
      {kind === "latency" && (
        <div className="row">
          <div className="field"><label>Delay</label><input value={value} onChange={(e) => setValue(e.target.value)} placeholder="200ms" /></div>
          <div className="field"><label>Jitter</label><input value={jitter} onChange={(e) => setJitter(e.target.value)} placeholder="optional, 20ms" /></div>
        </div>
      )}
      {kind === "loss" && (
        <div className="field"><label>Packets dropped (%)</label><input type="number" min={1} max={100} value={value} onChange={(e) => setValue(e.target.value)} /></div>
      )}
      {kind === "stress" && (
        <div className="row">
          <div className="field"><label>CPU workers</label><input type="number" min={0} max={16} value={cpu} onChange={(e) => setCpu(Number(e.target.value))} /></div>
          <div className="field"><label>Memory</label><input value={memory} onChange={(e) => setMemory(e.target.value)} placeholder="optional, 128Mi" /></div>
        </div>
      )}
      {kind === "partition" && (
        <div className="field">
          <label>Cut off from (none selected: every other node)</label>
          <div className="checks">
            {nodes.filter((n) => n.node !== node.node).map((n) => (
              <label key={n.node} className="checkbox">
                <input type="checkbox" checked={others.includes(n.node)}
                  onChange={(e) => setOthers(e.target.checked ? [...others, n.node] : others.filter((o) => o !== n.node))} />
                {n.node}
              </label>
            ))}
          </div>
        </div>
      )}
      {k.timed && (
        <div className="field">
          <label>Duration</label>
          <input value={duration} onChange={(e) => setDuration(e.target.value)} placeholder="2m, or 0 until healed" />
        </div>
      )}
      <button className="danger" disabled={busy || invalid} onClick={submit}>⚡ Inject {k.label.toLowerCase()}</button>
    </div>
  );
}
