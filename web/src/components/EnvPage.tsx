import { useCallback, useEffect, useState } from "react";
import { ActionRequest, ago, bytes, EnvDetail, fetchSpec, Job, runAction, SpecFile, watchEnvironment } from "../api";
import ChaosForm, { chaosCommand } from "./ChaosForm";
import Confirm, { ConfirmRequest } from "./Confirm";
import Jobs from "./Jobs";
import Logs from "./Logs";
import SpecEditor from "./SpecEditor";
import StatusPill from "./StatusPill";
import Topology from "./Topology";

export default function EnvPage({ env }: { env: string }) {
  const [d, setD] = useState<EnvDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [tab, setTab] = useState<"overview" | "spec">("overview");
  const [confirm, setConfirm] = useState<ConfirmRequest | null>(null);
  const [watching, setWatching] = useState<string | null>(null);
  const [started, setStarted] = useState<Job | null>(null); // until the live update lists it
  const [actionError, setActionError] = useState<string | null>(null);
  const [spec, setSpec] = useState<SpecFile | null>(null);
  const [dirty, setDirty] = useState(false);

  useEffect(() => {
    setD(null);
    setSelected(null);
    setTab("overview");
    setWatching(null);
    return watchEnvironment(env, (x) => (setD(x), setError(null)), setError);
  }, [env]);

  const actionable = !!d?.actionable;
  useEffect(() => {
    if (actionable) fetchSpec(env).then(setSpec).catch(() => setSpec(null));
  }, [env, actionable]);

  // Warn before leaving with unsaved spec changes.
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);

  const act = useCallback(
    (req: ActionRequest) => {
      setActionError(null);
      runAction(env, req)
        .then((j) => {
          setStarted(j);
          setWatching(j.id);
        })
        .catch((e) => setActionError(String(e.message ?? e)));
    },
    [env],
  );
  const onDirty = useCallback((x: boolean) => setDirty(x), []);

  if (!d) return error ? <div className="banner error">{error}</div> : <div className="loading">Loading {env}…</div>;

  const jobs = started && !d.jobs.some((j) => j.id === started.id) ? [started, ...d.jobs] : d.jobs;
  const busy = jobs.some((j) => j.running);
  const node = d.nodes.find((n) => n.node === selected) ?? null;
  const running = d.nodes.filter((n) => n.state === "running").length;
  const remote = (d.hosts ?? []).filter((h) => h !== "local");
  const exists = d.nodes.length > 0;
  const activeFaults = d.faults.filter((f) => f.running);
  const specPath = d.record?.specPath ?? "envforge.yaml";

  const ask = (c: ConfirmRequest) => setConfirm(c);
  const up = () => act({ action: "up" });
  const down = () =>
    ask({
      title: `Stop ${d.name}?`,
      body: <>Every node is stopped gracefully and removed. Named volumes and their data are kept.</>,
      command: `envforge down --env ${d.name}`,
      confirm: "Down",
      onConfirm: () => act({ action: "down" }),
    });
  const downVolumes = () =>
    ask({
      title: `Stop ${d.name} and delete its data?`,
      body: <>Every node is removed <strong>and its named volumes are deleted</strong>. Take a snapshot first if the data matters.</>,
      command: `envforge down --env ${d.name} --volumes`,
      confirm: "Down and delete volumes",
      danger: true,
      typeToConfirm: d.name,
      onConfirm: () => act({ action: "down", volumes: true }),
    });
  const restart = () =>
    ask({
      title: `Restart ${d.name}?`,
      body: <>Runs down, then up with the spec on disk: the way to apply spec changes. Volumes are kept.</>,
      command: `envforge down --env ${d.name} && envforge up -f ${specPath}`,
      confirm: "Restart",
      onConfirm: () => act({ action: "restart" }),
    });
  const inject = (r: ActionRequest) =>
    ask({
      title: `Inject ${r.kind} on ${r.node}?`,
      body: r.duration === "0" ? <>The fault lasts until healed.</> : <>The fault reverts by itself{r.duration ? ` after ${r.duration}` : ""}; heal ends it sooner.</>,
      command: chaosCommand(d.name, r),
      confirm: "Inject",
      danger: true,
      onConfirm: () => act(r),
    });
  const heal = (n?: string) => act({ action: "heal", node: n });
  const experiment = (file: string, name: string) =>
    ask({
      title: `Run the experiment ${name}?`,
      body: <>Checks the steady state, injects its faults, then checks that the system recovers. It takes a few minutes and needs the platform.</>,
      command: `envforge experiment run --env ${d.name} ${file}`,
      confirm: "Run",
      onConfirm: () => act({ action: "experiment", file }),
    });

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

      {actionable && (
        <div className="toolbar">
          <div className="tabs" role="tablist">
            <button role="tab" aria-selected={tab === "overview"} className={tab === "overview" ? "active" : ""} onClick={() => setTab("overview")}>Overview</button>
            <button role="tab" aria-selected={tab === "spec"} className={tab === "spec" ? "active" : ""} onClick={() => setTab("spec")}>
              Spec{dirty ? " •" : ""}
            </button>
          </div>
          <span className="spacer" />
          {busy && <span className="muted small">an action is running…</span>}
          {!exists ? (
            <button className="primary" disabled={busy} onClick={up}>▶ Up</button>
          ) : (
            <>
              <button disabled={busy} onClick={restart}>↻ Restart</button>
              <button disabled={busy} onClick={down}>■ Down</button>
              <button disabled={busy} className="danger-outline" onClick={downVolumes} title="down --volumes">Down + delete data</button>
            </>
          )}
        </div>
      )}

      {error && <div className="banner warn">{error}</div>}
      {actionError && <div className="banner error">{actionError}</div>}
      {d.errors?.map((e) => <div key={e} className="banner warn">{e}</div>)}
      {!d.platform && <div className="banner info">Metrics, alerts and log history need the platform: <code>envforge platform up</code></div>}

      <Jobs jobs={jobs} watching={watching} setWatching={setWatching} />

      {actionable && (
        <div hidden={tab !== "spec"}>
          <SpecEditor env={d.name} running={exists} busy={busy} onDirty={onDirty}
            onSaved={(r) => {
              fetchSpec(env).then(setSpec).catch(() => {});
              if (r) act({ action: "restart" });
            }} />
        </div>
      )}

      <div hidden={tab !== "overview"}>
        <div className="env-grid">
          <section className="panel topo-panel">
            <div className="panel-head"><h3>Topology</h3><span className="muted">click a node for details{actionable ? ", chaos" : ""} and its logs</span></div>
            {exists ? (
              <Topology nodes={d.nodes} selected={selected} onSelect={setSelected} />
            ) : (
              <div className="empty">
                Not running.{" "}
                {actionable ? <>Press <strong>▶ Up</strong>, or run <code>envforge up -f {specPath}</code>.</> : <>Start it with <code>envforge up</code>.</>}
              </div>
            )}
          </section>

          <aside className="side">
            {node && (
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
                {actionable && (
                  <>
                    {node.fault && <button disabled={busy} onClick={() => heal(node.node)}>✚ Heal {node.node}</button>}
                    <details className="chaos-details">
                      <summary>Chaos on {node.node}</summary>
                      <ChaosForm key={node.node} node={node} nodes={d.nodes} busy={busy} onSubmit={inject} />
                    </details>
                  </>
                )}
              </section>
            )}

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
              <div className="panel-head">
                <h3>Chaos</h3><span className="count">{activeFaults.length}</span>
                {actionable && activeFaults.length > 0 && <button disabled={busy} onClick={() => heal()}>Heal all</button>}
              </div>
              {d.faults.length === 0 ? (
                <div className="muted small">No faults. {actionable && exists ? "Select a node to inject one." : <>Try <code>envforge chaos --help</code>.</>}</div>
              ) : (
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

            {actionable && spec && spec.experiments.length > 0 && (
              <section className="panel">
                <div className="panel-head"><h3>Experiments</h3><span className="count">{spec.experiments.length}</span></div>
                <ul className="list">
                  {spec.experiments.map((e) => (
                    <li key={e.file} className="experiment">
                      <div>
                        <strong>{e.name}</strong>
                        {e.description && <div className="small muted">{e.description}</div>}
                      </div>
                      <button disabled={busy || !exists || !d.platform} title={!d.platform ? "needs the platform" : !exists ? "start the environment first" : e.file}
                        onClick={() => experiment(e.file, e.name)}>Run</button>
                    </li>
                  ))}
                </ul>
              </section>
            )}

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

        {exists && <Logs env={d.name} node={selected} />}
      </div>

      <Confirm req={confirm} onClose={() => setConfirm(null)} />
    </div>
  );
}
