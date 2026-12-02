import { useEffect, useState } from "react";
import { ago, EnvSummary, fetchEnvironments } from "../api";
import StatusPill from "./StatusPill";

export default function EnvList() {
  const [envs, setEnvs] = useState<EnvSummary[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    const load = () =>
      fetchEnvironments()
        .then((e) => alive && (setEnvs(e), setError(null)))
        .catch((e) => alive && setError(String(e.message ?? e)));
    load();
    const t = setInterval(load, 3000);
    return () => {
      alive = false;
      clearInterval(t);
    };
  }, []);

  if (error) return <div className="banner error">Cannot load environments: {error}</div>;
  if (!envs) return <div className="loading">Loading…</div>;

  const user = envs.filter((e) => !e.system);
  const system = envs.filter((e) => e.system);
  return (
    <div className="page">
      <h1>Environments</h1>
      {user.length === 0 && (
        <div className="empty">
          No environments yet. Start one from a blueprint:
          <pre>envforge init web-app && cd web-app && envforge up</pre>
        </div>
      )}
      <div className="cards">{user.map((e) => <EnvCard key={e.name} e={e} />)}</div>
      {system.length > 0 && (
        <>
          <h2>Platform and host agents</h2>
          <div className="cards">{system.map((e) => <EnvCard key={e.name} e={e} />)}</div>
        </>
      )}
    </div>
  );
}

function EnvCard({ e }: { e: EnvSummary }) {
  const local = e.nodes - e.remoteNodes;
  return (
    <a className="card" href={`#/env/${encodeURIComponent(e.name)}`}>
      <div className="card-head">
        <strong>{e.name}</strong>
        <StatusPill status={e.status} />
      </div>
      <div className="card-body">
        <span>{e.running}/{local} running</span>
        {e.remoteNodes > 0 && <span className="tag">+{e.remoteNodes} on {e.remote?.join(", ")}</span>}
        {e.alerts > 0 && <span className="tag alert">{e.alerts} alert{e.alerts > 1 ? "s" : ""}</span>}
      </div>
      <div className="card-foot">changed {ago(e.updated)}</div>
    </a>
  );
}
