import { createContext, use, useEffect, useId, useRef, useState, type CSSProperties, type FormEvent, type ReactNode, type MouseEvent } from "react";
import { api, ApiError, message, type Field, type Health } from "./api";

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

// The same, small enough for a menu.
export const Mark = ({ state }: { state: "error" | "warning" }) => <span className={`status ${state}`}><svg viewBox="0 0 16 16" aria-hidden="true"><path d={marks[state][1]} /></svg><span className="hidden">, {marks[state][0].toLowerCase()}</span></span>;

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

// With a name and no value, the browser keeps what's typed and the form reads it when it's sent. Passwords and codes
// work this way, because password managers fill several boxes at once, and redrawing one would empty the others.
type InputProps = { most?: number; label: string; name?: string; value?: string; start?: string; onChange?: (v: string) => void; type?: string; error?: string; help?: ReactNode; autoComplete?: string; placeholder?: string; autoFocus?: boolean };
export function Input({ label, name, value, start, onChange, type = "text", error, help, autoComplete = "off", placeholder, autoFocus, most = type === "search" ? 100 : undefined }: InputProps) {
  const own = useId(), id = name ?? own;
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input id={id} name={name} type={type} value={value} defaultValue={start} onChange={onChange && ((e) => onChange(e.target.value))} autoComplete={autoComplete} placeholder={placeholder} autoFocus={autoFocus} maxLength={most}
        aria-invalid={!!error} aria-describedby={error || help ? id + "d" : undefined} spellCheck={false} />
      {(error || help) && <div id={id + "d"}>{error && <p className="problem">{error}</p>}{help && <p className="help">{help}</p>}</div>}
    </div>
  );
}

export function Choice({ label, value, onChange, options, error, help }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[]; error?: string; help?: string }) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <select id={id} value={value} onChange={(e) => onChange(e.target.value)} aria-invalid={!!error}>
        {options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
      </select>
      {help && <p className="help">{help}</p>}
      {error && <p className="problem">{error}</p>}
    </div>
  );
}

export function Check({ label, checked, onChange, disabled }: { label: string; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return <label className="check"><input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />{label}</label>;
}

// A folder as the Cachearr container sees it, with suggestions while typing.
export function PathInput({ label, value, onChange, error, help }: { label: string; value: string; onChange: (v: string) => void; error?: string; help?: ReactNode }) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const [list, setList] = useState<string[]>([]);
  const [at, setAt] = useState(-1);
  useEffect(() => {
    if (!open) return;
    let late = false;
    const t = setTimeout(async () => {
      const found = await api<string[]>("GET", `/api/folders?path=${encodeURIComponent(value)}`).catch(() => []);
      if (!late) { setList(found.filter((f) => f !== value)); setAt(-1); }
    }, 120);
    return () => { late = true; clearTimeout(t); };
  }, [value, open]);
  const shown = open && list.length > 0;
  const choose = (v: string) => { onChange(v); setOpen(false); setList([]); };
  return (
    <div className="field path">
      <label htmlFor={id}>{label}</label>
      <div>
        <input id={id} type="text" value={value} spellCheck={false} autoComplete="off" autoCapitalize="none" role="combobox" aria-autocomplete="list" aria-expanded={shown} aria-controls={id + "l"} aria-activedescendant={shown && at >= 0 ? `${id}o${at}` : undefined}
          aria-invalid={!!error} aria-describedby={error || help ? id + "d" : undefined}
          onChange={(e) => { onChange(e.target.value); setOpen(true); }} onClick={() => { if (!value) setOpen(true); }} onBlur={() => setOpen(false)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); if (!shown) setOpen(true); else setAt((at + (e.key === "ArrowDown" ? 1 : at < 0 ? list.length : list.length - 1)) % list.length); }
            else if (e.key === "Enter" && shown && at >= 0) { e.preventDefault(); choose(list[at]!); }
            else if (e.key === "Escape" && shown) { e.preventDefault(); e.stopPropagation(); setOpen(false); }
          }} />
        <ul id={id + "l"} role="listbox" aria-label="Folders" hidden={!shown}>{list.map((f, n) => <li key={f} id={`${id}o${n}`} role="option" aria-selected={n === at} ref={n === at ? (el) => el?.scrollIntoView({ block: "nearest" }) : undefined} onMouseDown={(e) => e.preventDefault()} onClick={() => choose(f)}>{f}</li>)}</ul>
      </div>
      {(error || help) && <div id={id + "d"}>{error && <p className="problem">{error}</p>}{help && <p className="help">{help}</p>}</div>}
    </div>
  );
}

// Opens a page of the app without loading it all again. Opening it in a new tab still works.
export const follow = (path: string, go: (p: string) => void) => (e: MouseEvent) => { if (e.metaKey || e.ctrlKey || e.shiftKey || e.button) return; e.preventDefault(); go(path); };

// Scrolls a row of links sideways, so that the current one shows on a narrow screen.
export function reveal(row: HTMLElement | null) {
  const a = row?.querySelector<HTMLElement>("[aria-current]");
  if (row && a) row.scrollLeft += a.getBoundingClientRect().left - row.getBoundingClientRect().left - (row.clientWidth - a.clientWidth) / 2;
}

// Whether a page is shown as a part of another, under tabs that already name the whole.
export const Within = createContext(false);

// The top of a page: its name, a line about it, and its main buttons.
export function Head({ title, about, children }: { title: string; about?: ReactNode; children?: ReactNode }) {
  const part = use(Within);
  return <header className={part ? "head part" : "head"}><div>{part ? <h2>{title}</h2> : <h1>{title}</h1>}{about && <p>{about}</p>}</div>{children}</header>;
}

// count is how much is new there, and what to call it.
export type Tab = { path: string; name: string; state?: Health["state"]; count?: [number, string] };

export const Badge = ({ count: [n, what] }: { count: [number, string] }) => n > 0 && <span className="badge"><span aria-hidden="true">{n > 99 ? "99+" : n}</span><span className="hidden">, {n} {what}</span></span>;

// The parts of a long page, each at an address of its own.
export function Tabs({ label, tabs, now, go, inner }: { inner?: boolean; label: string; tabs: Tab[]; now: string; go: (p: string) => void }) {
  const row = useRef<HTMLUListElement>(null);
  useEffect(() => reveal(row.current), [now]);
  return (
    <div role="navigation" aria-label={label} className={inner ? "tabs inner" : "tabs"}><ul ref={row}>{tabs.map((t) => (
      <li key={t.path}><a href={t.path} aria-current={t.path === now ? "page" : undefined} onClick={follow(t.path, go)}>{t.name}{t.count && <Badge count={t.count} />}
        {(t.state === "error" || t.state === "warning") && <Mark state={t.state} />}</a></li>
    ))}</ul></div>
  );
}

// Builds the right input from an adapter's own description of a setting.
export function AdapterField({ field, value, saved, onChange, error }: { field: Field; value: string | undefined; saved: boolean; onChange: (v: string) => void; error?: string }) {
  const v = value ?? field.default ?? "";
  if (field.type === "bool") return <div><Check label={field.label} checked={v === "true"} onChange={(c) => onChange(String(c))} />{field.help && <p className="help">{field.help}</p>}</div>;
  if (field.type === "select") return <Choice label={field.label} value={v} onChange={onChange} options={field.options ?? []} error={error} />;
  const help = <>{saved && value === undefined ? "Saved. Leave blank to keep it. " : ""}{field.help}{field.link && <> <a href={field.link} target="_blank" rel="noreferrer">Open the page</a></>}</>;
  if (field.type === "folder") return <PathInput label={field.label} value={v} onChange={onChange} error={error} help={help} />;
  return <Input label={field.label} type={field.type === "secret" ? "password" : field.type === "number" ? "number" : "text"} value={v} onChange={onChange} error={error} help={help}
    autoComplete={field.type === "secret" ? "new-password" : "off"} placeholder={saved && value === undefined ? "••••••••••••" : undefined} />;
}

// Wide ones that are there to read get a Close button that stays in reach.
export function Dialog({ title, onClose, wide, read, style, children }: { style?: CSSProperties; title: string; onClose: () => void; wide?: boolean; read?: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const since = useRef(0);
  useEffect(() => { const d = ref.current!; if (!d.open) d.showModal(); since.current = performance.now(); return () => d.close(); }, []);
  return (
    // Browsers may force a dialog shut on a second Escape. Reopen it and let onClose decide,
    // so unsaved recovery keys can't vanish.
    // The second click of a double-click on the button that opened it would select a word in it.
    <dialog ref={ref} style={style} onMouseDown={(e) => { if (e.detail > 1 && performance.now() - since.current < 600) e.preventDefault(); }} className={read ? "wide read" : wide ? "wide" : undefined} aria-labelledby={id} onCancel={(e) => { e.preventDefault(); onClose(); }}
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
  return { busy, error, fields, run, submit: (f: (d: FormData) => Promise<unknown>) => (e: FormEvent<HTMLFormElement>) => { e.preventDefault(); const d = new FormData(e.currentTarget); void run(() => f(d)); } };
}

export function Confirm({ title, text, children, action, plain, onConfirm, onClose }: { title: string; text: string; children?: ReactNode; action: string; plain?: boolean; onConfirm: (anyway: boolean) => Promise<unknown>; onClose: () => void }) {
  const a = useAction(), [playing, setPlaying] = useState(false);
  useEffect(() => { if (a.fields.playing) setPlaying(true); }, [a.fields]);
  return (
    <Dialog title={title} onClose={onClose}>
      <p>{text}</p>
      {children}
      {a.fields.playing && <Problem>{a.fields.playing}</Problem>}
      {a.error && <Problem>{a.error}</Problem>}
      <div className="buttons"><button className={plain ? "primary" : "danger"} disabled={a.busy} onClick={async () => { if (await a.run(() => onConfirm(playing))) onClose(); }}>{playing ? "Replace it anyway" : action}</button><button onClick={onClose}>Cancel</button></div>
    </Dialog>
  );
}
