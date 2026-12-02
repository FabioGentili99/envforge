import { useEffect, useState } from "react";
import { ago, bytes, EnvDetail, watchEnvironment } from "../api";
import Logs from "./Logs";
import StatusPill from "./StatusPill";
import Topology from "./Topology";

export default function EnvPage({ env }: { env: string }) {
  const [d, setD] = useState<EnvDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<string | null>(null);

  useEffect(() => {
    setD(null);
    setSelected(null);
    return watchEnvironment(env, (x) => (setD(x), setError(null)), setError);
  }, [env]);

  if (!d) return error ? <div className="banner error">{error}</div> : <div className="loading">Loading {env}…</div>;
  const node = d.nodes.find((n) => n.node === selected) ?? null;
  const running = d.nodes.filter((n) => n.state === "running").length;
  const remote = (d.hosts ?? []).filter((h) => h !== "local");

  return (
    <div className="page env">
      <div className="env-head">
        <h1>{d.name}</h1>
        <StatusPill status={d.status} />
        <span className="muted">
          {running}/{d.nodes.length} nodes running{remote.length > 0 && ` · on local + ${remote.join(", ")}`}
        </span>
        <span className="spacer" />
        {d.links.map((l) => (
          <a key={l.url} className="button" href={l.url} target="_blank" rel="noreferrer">{l.title} ↗</a>
        ))}
      </div>
      {error && <div className="banner warn">{error}</div>}
      {d.errors?.map((e) => <div key={e} className="banner warn">{e}</div>)}
      {!d.platform && <div className="banner info">Metrics, alerts and log history need the platform: <code>envforge platform up</code></div>}

      <div className="env-grid">
        <section className="panel topo-panel">
          <div className="panel-head"><h3>Topology</h3><span className="muted">click a node for details and its logs</span></div>
          {d.nodes.length > 0 ? (
            <Topology nodes={d.nodes} selected={selected} onSelect={setSelected} />
          ) : (
            <div className="empty">Not running. Start it with <code>envforge up</code>{d.record?.specPath ? <> (<code>{d.record.specPath}</code>)</> : null}.</div>
          )}
        </section>

        <aside className="side">
          {node ? (
            <section className="panel">
              <div className="panel-head"><h3>{node.node}</h3><StatusPill status={node.health || node.state} /></div>
              <dl className="facts">
                <dt>host</dt><dd>{node.host}</dd>
                <dt>image</dt><dd className="mono">{node.image}</dd>
                <dt>status</dt><dd>{node.status}</dd>
                <dt>ports</dt><dd className="mono">{node.ports || "-"}</dd>
                <dt>depends on</dt><dd>{node.dependsOn?.join(", ") || "-"}</dd>
                {node.fault && (<><dt>chaos</dt><dd className="fault">⚡ {node.fault}</dd></>)}
              </dl>
              <p className="muted small">Shell: <code>envforge exec --env {d.name} {node.node}</code></p>
            </section>
          ) : null}

          <section className="panel">
            <div className="panel-head"><h3>Alerts</h3><span className="count">{d.alerts.length}</span></div>
            {d.alerts.length === 0 ? <div className="muted small">{d.platform ? "No alerts firing." : "Platform not running."}</div> : (
              <ul className="list">
                {d.alerts.map((a) => (
                  <li key={a.name + a.node} className={`sev ${a.severity}`} title={a.description}>
                    <strong>{a.name}</strong>{a.node && <> · {a.node}</>} <span className="muted">{ago(a.since)}</span>
                    <div className="small">{a.summary}</div>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section className="panel">
            <div className="panel-head"><h3>Chaos</h3><span className="count">{d.faults.filter((f) => f.running).length}</span></div>
            {d.faults.length === 0 ? <div className="muted small">No faults. Try <code>envforge chaos --help</code>.</div> : (
              <ul className="list">
                {d.faults.map((f) => (
                  <li key={f.kind + f.target} className={f.running ? "fault" : "muted"}>
                    {f.running ? "⚡" : "✓"} {f.kind} {f.spec} on <strong>{f.target}</strong>
                    <span className="muted"> {f.running ? (f.until && !f.until.startsWith("0001") ? `until ${new Date(f.until).toLocaleTimeString()}` : "until healed") : "reverted"}</span>
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section className="panel">
            <div className="panel-head"><h3>Snapshots</h3><span className="count">{d.snapshots.length}</span></div>
            {d.snapshots.length === 0 ? <div className="muted small">None. <code>envforge snapshot save --env {d.name} &lt;name&gt;</code></div> : (
              <ul className="list">
                {d.snapshots.map((s) => (
                  <li key={s.name}><strong>{s.name}</strong> <span className="muted">{ago(s.created)} · {bytes(s.size)} · {s.paused ? "live" : "clean"}</span></li>
                ))}
              </ul>
            )}
          </section>

          <section className="panel">
            <div className="panel-head"><h3>History</h3></div>
            <ul className="list small">
              {d.history.slice(0, 8).map((h, i) => (
                <li key={i}><span className="muted">{ago(h.at)}</span> {h.kind}{h.detail && <> · {h.detail}</>}</li>
              ))}
            </ul>
          </section>
        </aside>
      </div>

      <Logs env={d.name} node={selected} />
    </div>
  );
}
