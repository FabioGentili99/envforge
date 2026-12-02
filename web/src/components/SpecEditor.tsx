import { useEffect, useRef, useState } from "react";
import { checkSpec, CheckResult, fetchSpec, saveSpec, SpecFile } from "../api";

/**
 * Edits the environment's spec file. Every change is validated by the server as
 * `envforge validate` would (catalog expansion and host placement included);
 * only a valid spec can be saved.
 */
export default function SpecEditor({ env, running, busy, onSaved, onDirty }: {
  env: string;
  running: boolean;
  busy: boolean;
  onSaved: (restart: boolean) => void;
  onDirty: (dirty: boolean) => void;
}) {
  const [file, setFile] = useState<SpecFile | null>(null);
  const [text, setText] = useState("");
  const [check, setCheck] = useState<CheckResult | null>(null);
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState<string | null>(null);
  const gutter = useRef<HTMLDivElement>(null);
  const area = useRef<HTMLTextAreaElement>(null);

  const load = () =>
    fetchSpec(env)
      .then((f) => {
        setFile(f);
        setText(f.content);
        setError(null);
      })
      .catch((e) => setError(String(e.message ?? e)));
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => void load(), [env]);

  const dirty = file !== null && text !== file.content;
  useEffect(() => onDirty(dirty), [dirty, onDirty]);

  // Validate after the user stops typing for a moment.
  useEffect(() => {
    if (!file) return;
    setChecking(true);
    const t = setTimeout(() => {
      checkSpec(env, text)
        .then(setCheck)
        .catch((e) => setCheck({ ok: false, error: String(e.message ?? e) }))
        .finally(() => setChecking(false));
    }, 500);
    return () => clearTimeout(t);
  }, [env, text, file]);

  const save = async (restart: boolean) => {
    try {
      const r = await saveSpec(env, text);
      if (!r.saved) {
        setCheck(r);
        return;
      }
      setFile({ ...file!, content: text });
      setSaved(new Date().toLocaleTimeString());
      onSaved(restart);
    } catch (e: any) {
      setError(String(e.message ?? e));
    }
  };

  // Tab inserts two spaces instead of leaving the editor (YAML has no tabs).
  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Tab") {
      e.preventDefault();
      const el = e.currentTarget;
      const { selectionStart: a, selectionEnd: b } = el;
      const next = text.slice(0, a) + "  " + text.slice(b);
      setText(next);
      requestAnimationFrame(() => el.setSelectionRange(a + 2, a + 2));
    }
    if ((e.ctrlKey || e.metaKey) && e.key === "s") {
      e.preventDefault();
      if (dirty && check?.ok) save(false);
    }
  };

  if (error && !file) return <div className="banner error">{error}</div>;
  if (!file) return <div className="loading">Loading the spec…</div>;
  const lines = text.split("\n").length;
  const errLine = check?.error?.match(/\[(\d+):\d+\]/)?.[1] ?? check?.error?.match(/line (\d+)/)?.[1];

  return (
    <section className="panel editor-panel">
      <div className="panel-head">
        <h3>Spec</h3>
        <span className="mono small muted">{file.path}</span>
        <span className="spacer" />
        {saved && !dirty && <span className="muted small">saved at {saved}</span>}
        <button disabled={!dirty} onClick={() => setText(file.content)}>Revert</button>
        <button className="primary" disabled={!dirty || !check?.ok || checking} onClick={() => save(false)} title="Ctrl+S">Save</button>
        {running && (
          <button className="primary" disabled={!dirty || !check?.ok || checking || busy} onClick={() => save(true)}
            title="up refuses an environment that exists: apply the change with down, then up">
            Save &amp; restart
          </button>
        )}
      </div>
      <div className="editor">
        <div className="gutter" ref={gutter} aria-hidden>
          {Array.from({ length: lines }, (_, i) => (
            <div key={i} className={String(i + 1) === errLine ? "err" : undefined}>{i + 1}</div>
          ))}
        </div>
        <textarea
          ref={area}
          value={text}
          spellCheck={false}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={onKeyDown}
          onScroll={(e) => gutter.current && (gutter.current.scrollTop = e.currentTarget.scrollTop)}
          aria-label="envforge.yaml"
        />
      </div>
      <div className={`check ${checking ? "pending" : check?.ok ? "ok" : "bad"}`}>
        {checking ? "checking…" : check?.ok ? (
          <>✓ valid: environment <strong>{check.info?.name}</strong>, {check.info?.nodes} nodes{dirty ? " (unsaved)" : ""}</>
        ) : (
          <pre>{check?.error}</pre>
        )}
      </div>
      {error && <div className="banner error">{error}</div>}
    </section>
  );
}
