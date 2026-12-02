import { useEffect, useRef, useState } from "react";
import { streamLogs } from "../api";

const MAX_LINES = 2000;

export default function Logs({ env, node }: { env: string; node: string | null }) {
  const [lines, setLines] = useState<string[]>([]);
  const [failure, setFailure] = useState<string | null>(null);
  const [paused, setPaused] = useState(false);
  const [filter, setFilter] = useState("");
  const box = useRef<HTMLDivElement>(null);
  const pausedRef = useRef(paused);
  pausedRef.current = paused;

  useEffect(() => {
    setLines([]);
    setFailure(null);
    let pending: string[] = [];
    // Batch lines: a busy node can log hundreds of lines per second.
    const flush = setInterval(() => {
      if (pending.length === 0 || pausedRef.current) return;
      const batch = pending;
      pending = [];
      setLines((old) => [...old, ...batch].slice(-MAX_LINES));
    }, 250);
    const stop = streamLogs(env, node, (l) => pending.push(l), setFailure);
    return () => {
      stop();
      clearInterval(flush);
    };
  }, [env, node]);

  useEffect(() => {
    const el = box.current;
    if (el && !paused) el.scrollTop = el.scrollHeight;
  }, [lines, paused]);

  let shown = lines;
  if (filter) {
    try {
      const re = new RegExp(filter, "i");
      shown = lines.filter((l) => re.test(l));
    } catch {
      shown = lines.filter((l) => l.toLowerCase().includes(filter.toLowerCase()));
    }
  }

  return (
    <section className="panel logs">
      <div className="panel-head">
        <h3>Logs {node ? <span className="muted">· {node}</span> : <span className="muted">· all nodes</span>}</h3>
        <input className="filter" placeholder="filter (regex)" value={filter} onChange={(e) => setFilter(e.target.value)} />
        <button onClick={() => setPaused(!paused)}>{paused ? "▶ follow" : "❚❚ pause"}</button>
        <button onClick={() => setLines([])}>clear</button>
      </div>
      {failure && <div className="banner warn">{failure}</div>}
      <div className="log-lines" ref={box}>
        {shown.length === 0 && <div className="muted">{failure ? "" : "waiting for log lines…"}</div>}
        {shown.map((l, i) => (
          <div key={i} className={/error|exception|fatal|traceback/i.test(l) ? "log-line err" : "log-line"}>{l}</div>
        ))}
      </div>
    </section>
  );
}
