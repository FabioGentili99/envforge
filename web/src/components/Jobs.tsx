import { useEffect, useRef, useState } from "react";
import { ago, cancelJob, Job, streamJob } from "../api";

/** The output of one job, live while it runs. */
function JobConsole({ job, onClose }: { job: Job; onClose: () => void }) {
  const [out, setOut] = useState("");
  const [done, setDone] = useState<Job | null>(job.running ? null : job);
  const box = useRef<HTMLPreElement>(null);

  useEffect(() => {
    setOut("");
    setDone(job.running ? null : job);
    return streamJob(job.id, (c) => setOut((o) => o + c), setDone);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [job.id]);

  useEffect(() => {
    if (box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [out]);

  const state = !done ? "running" : done.error ? "failed" : "done";
  return (
    <section className={`panel job ${state}`}>
      <div className="panel-head">
        <h3>
          {state === "running" ? <span className="spinner" aria-hidden /> : state === "done" ? "✓" : "✗"} {job.title}
        </h3>
        <span className="muted small">{job.commands.join("  &&  ")}</span>
        <span className="spacer" />
        {state === "running" && (
          <button onClick={() => cancelJob(job.id).catch(() => {})} title="Like Ctrl+C on the command">
            cancel
          </button>
        )}
        <button onClick={onClose} aria-label="close">✕</button>
      </div>
      <pre className="job-output" ref={box}>{out || (state === "running" ? "starting…" : "(no output)")}</pre>
      {done?.error && <div className="banner error">{done.error}</div>}
    </section>
  );
}

/** The job being watched, plus the recent ones. */
export default function Jobs({ jobs, watching, setWatching }: { jobs: Job[]; watching: string | null; setWatching: (id: string | null) => void }) {
  const job = jobs.find((j) => j.id === watching);
  const others = jobs.filter((j) => j.id !== watching).slice(0, 5);
  if (!job && others.length === 0) return null;
  return (
    <div className="jobs">
      {job && <JobConsole job={job} onClose={() => setWatching(null)} />}
      {others.length > 0 && (
        <div className="job-list">
          <span className="muted small">Recent actions:</span>
          {others.map((j) => (
            <button key={j.id} className={`chip ${j.running ? "running" : j.error ? "failed" : "done"}`} onClick={() => setWatching(j.id)}>
              {j.running ? "…" : j.error ? "✗" : "✓"} {j.title} <span className="muted">{ago(j.started)}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
