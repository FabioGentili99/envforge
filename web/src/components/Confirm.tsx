import { ReactNode, useEffect, useState } from "react";

export interface ConfirmRequest {
  title: string;
  body: ReactNode;
  command?: string; // the equivalent command line, shown so the UI also teaches the CLI
  confirm: string; // button label
  danger?: boolean;
  typeToConfirm?: string; // the user must type this (e.g. the environment name)
  onConfirm: () => void;
}

/** A modal dialog asking to confirm an action. */
export default function Confirm({ req, onClose }: { req: ConfirmRequest | null; onClose: () => void }) {
  const [typed, setTyped] = useState("");
  useEffect(() => setTyped(""), [req]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  if (!req) return null;
  const blocked = !!req.typeToConfirm && typed !== req.typeToConfirm;
  return (
    <div className="modal-backdrop" onClick={onClose}>
      <div className="modal" role="dialog" aria-modal onClick={(e) => e.stopPropagation()}>
        <h3>{req.title}</h3>
        <div className="modal-body">{req.body}</div>
        {req.command && <pre className="command">$ {req.command}</pre>}
        {req.typeToConfirm && (
          <label className="type-confirm">
            <span>Type <strong>{req.typeToConfirm}</strong> to confirm</span>
            <input autoFocus value={typed} onChange={(e) => setTyped(e.target.value)} />
          </label>
        )}
        <div className="modal-actions">
          <button onClick={onClose}>Cancel</button>
          <button
            className={req.danger ? "danger" : "primary"}
            disabled={blocked}
            autoFocus={!req.typeToConfirm}
            onClick={() => {
              req.onConfirm();
              onClose();
            }}
          >
            {req.confirm}
          </button>
        </div>
      </div>
    </div>
  );
}
