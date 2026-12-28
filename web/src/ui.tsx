import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { ApiError, message, type Field, type Health } from "./api";

export const Logo = ({ small = false }: { small?: boolean }) =>
  small ? (
    <svg viewBox="0 0 128 128" className="logo" aria-hidden="true"><path d="M40 20H100A14 14 0 0 1 114 34V84" className="logo-back" strokeWidth="13" /><path fillRule="evenodd" className="logo-front" d="M24 40H80A16 16 0 0 1 96 56V98A16 16 0 0 1 80 114H24A16 16 0 0 1 8 98V56A16 16 0 0 1 24 40ZM38 55V99L74 77Z" /></svg>
  ) : (
    <svg viewBox="0 0 128 128" className="logo" aria-hidden="true"><path d="M46 15H108A13 13 0 0 1 121 28V80" className="logo-back" strokeOpacity=".4" strokeWidth="8" /><path d="M28 32H93A13 13 0 0 1 106 45V96" className="logo-back" strokeOpacity=".7" strokeWidth="8" /><path fillRule="evenodd" className="logo-front" d="M24 46H78A14 14 0 0 1 92 60V100A14 14 0 0 1 78 114H24A14 14 0 0 1 10 100V60A14 14 0 0 1 24 46ZM40 62V98L70 80Z" /></svg>
  );

const marks: Record<Health["state"], [string, string]> = {
  ok: ["Working", "M3 8.5 6.5 12 13 4.5"],
  warning: ["Warning", "M8 3v6M8 12.4v.2"],
  error: ["Problem", "M4 4l8 8M12 4l-8 8"],
  unknown: ["Not checked yet", "M4 8h8"],
};
export function StatusMark({ state, off = false }: { state: Health["state"]; off?: boolean }) {
  const [label, d] = off ? ["Turned off", marks.unknown[1]] : marks[state];
  return <span className={`status ${off ? "unknown" : state}`}><svg viewBox="0 0 16 16" aria-hidden="true"><path d={d} /></svg>{label}</span>;
}

export function HealthNote({ health }: { health: Health }) {
  if (health.state === "unknown") return null;
  return (
    <div className={`note ${health.state}`}>
      <strong>{health.message}</strong>
      {health.fix && <p>{health.fix}</p>}
      {(health.details || health.expiresAt) && (
        <dl>
          {health.details?.map((d) => <div key={d.label}><dt>{d.label}</dt><dd>{d.value}</dd></div>)}
          {!!health.expiresAt && <div><dt>{health.expiresAt * 1000 < Date.now() ? "Expired" : "Expires"}</dt><dd>{day(health.expiresAt)}</dd></div>}
        </dl>
      )}
    </div>
  );
}

export const day = (s: number) => new Date(s * 1000).toLocaleDateString(undefined, { year: "numeric", month: "long", day: "numeric" });
export const moment = (s: number) => new Date(s * 1000).toLocaleString(undefined, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });

export function Problem({ children }: { children: ReactNode }) {
  return <p className="problem" role="alert">{children}</p>;
}

type InputProps = { label: string; value: string; onChange: (v: string) => void; type?: string; error?: string; help?: ReactNode; autoComplete?: string; placeholder?: string; autoFocus?: boolean };
export function Input({ label, value, onChange, type = "text", error, help, autoComplete = "off", placeholder, autoFocus }: InputProps) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input id={id} type={type} value={value} onChange={(e) => onChange(e.target.value)} autoComplete={autoComplete} placeholder={placeholder} autoFocus={autoFocus}
        aria-invalid={!!error} aria-describedby={error || help ? id + "d" : undefined} spellCheck={false} />
      {(error || help) && <div id={id + "d"}>{error && <p className="problem">{error}</p>}{help && <p className="help">{help}</p>}</div>}
    </div>
  );
}

export function Choice({ label, value, onChange, options, error }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[]; error?: string }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <select id={id} value={value} onChange={(e) => onChange(e.target.value)} aria-invalid={!!error}>
        {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
      {error && <p className="problem">{error}</p>}
    </div>
  );
}

export function Check({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return <label className="check"><input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />{label}</label>;
}

// Builds the right input from an adapter's own description of a setting.
export function AdapterField({ field, value, saved, onChange, error }: { field: Field; value: string | undefined; saved: boolean; onChange: (v: string) => void; error?: string }) {
  const v = value ?? field.default ?? "";
  if (field.type === "bool") return <Check label={field.label} checked={v === "true"} onChange={(c) => onChange(String(c))} />;
  if (field.type === "select") return <Choice label={field.label} value={v} onChange={onChange} options={field.options ?? []} error={error} />;
  const help = <>{saved && value === undefined ? "Saved. Leave blank to keep it. " : ""}{field.help}{field.link && <> <a href={field.link} target="_blank" rel="noreferrer">Open the page</a></>}</>;
  return <Input label={field.label} type={field.type === "secret" ? "password" : field.type === "number" ? "number" : "text"} value={v} onChange={onChange} error={error} help={help}
    autoComplete={field.type === "secret" ? "new-password" : "off"} placeholder={saved && value === undefined ? "••••••••••••" : undefined} />;
}

// Wide ones that are there to read get a Close button that stays in reach.
export function Dialog({ title, onClose, wide, read, children }: { title: string; onClose: () => void; wide?: boolean; read?: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => { const d = ref.current!; if (!d.open) d.showModal(); return () => d.close(); }, []);
  return (
    // Browsers may force a dialog shut on a second Escape. Reopen it and let onClose decide,
    // so unsaved recovery keys can't vanish.
    <dialog ref={ref} className={read ? "wide read" : wide ? "wide" : undefined} aria-labelledby={id} onCancel={(e) => { e.preventDefault(); onClose(); }}
      onClose={() => { const d = ref.current; if (d?.isConnected && !d.open) { d.showModal(); onClose(); } }}>
      {read ? <header><h2 id={id}>{title}</h2><button onClick={onClose}>Close</button></header> : <h2 id={id}>{title}</h2>}
      {children}
    </dialog>
  );
}

// Runs a form's action, showing problems beside the right input.
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [fields, setFields] = useState<Record<string, string>>({});
  const alive = useRef(true);
  useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);
  const run = async (f: () => Promise<unknown>) => {
    setBusy(true); setError(""); setFields({});
    try { await f(); return true; } catch (e) {
      const bad = e instanceof ApiError ? e.fields : {};
      setFields(bad);
      setError(Object.keys(bad).length ? "" : message(e));
      return false;
    } finally { if (alive.current) setBusy(false); }
  };
  return { busy, error, fields, run, submit: (f: () => Promise<unknown>) => (e: FormEvent) => { e.preventDefault(); void run(f); } };
}

export function Confirm({ title, text, action, plain, onConfirm, onClose }: { title: string; text: string; action: string; plain?: boolean; onConfirm: () => Promise<unknown>; onClose: () => void }) {
  const a = useAction();
  return (
    <Dialog title={title} onClose={onClose}>
      <p>{text}</p>
      {a.error && <Problem>{a.error}</Problem>}
      <div className="buttons"><button className={plain ? "primary" : "danger"} disabled={a.busy} onClick={async () => { if (await a.run(onConfirm)) onClose(); }}>{action}</button><button onClick={onClose}>Cancel</button></div>
    </Dialog>
  );
}
