import { useEffect, useRef, useState, type CSSProperties } from "react";
import { api, message, useApi, type User } from "./api";
import { can } from "./movies";
import { Swatch } from "./pages";
import { colorNames, cssName, hard, isNight, readSkin, skins, tryOn, type Colors, type Custom } from "./skins";
import { Check, Confirm, Dialog, Input, Problem, StatusMark, useAction } from "./ui";

type Draft = { id?: string; name: string; day: Colors; night: Colors; shared: boolean };
type When = "day" | "night";

const pickOut = ({ name, day, night }: Draft) => ({ name, day, night });

function save(s: Draft) {
  const a = document.createElement("a"), url = URL.createObjectURL(new Blob([JSON.stringify(pickOut(s), null, 2) + "\n"], { type: "application/json" }));
  a.href = url;
  a.download = `${s.name.replace(/[^\p{L}\p{N}]+/gu, "-").replace(/^-|-$/g, "").toLowerCase() || "skin"}.json`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

// The skins a person can change, and the way to make one.
export function MySkins({ me, now, onUse }: { me: User; now: string; onUse: (id: string) => void }) {
  const { data, error, reload } = useApi<Custom[]>("/api/skins", "skins");
  const [draft, setDraft] = useState<Draft>();
  const [removing, setRemoving] = useState<Custom>();
  const [bad, setBad] = useState("");
  const [done, setDone] = useState("");
  const file = useRef<HTMLInputElement>(null);
  const admin = can(me, "system.manage"), list = data?.filter((s) => s.mine || admin) ?? [];
  const from = [...skins, ...(data ?? [])].find((s) => s.id === now) ?? skins[0]!;
  const open = (d: Draft) => { setBad(""); setDone(""); setDraft(d); };
  const load = async (f?: File) => {
    if (!f) return;
    try {
      if (f.size > 100_000) throw new Error("This isn't a skin file.");
      const x = readSkin(await f.text());
      open({ ...x, name: x.name || f.name.replace(/\.json$/i, "").slice(0, 40), shared: false });
    } catch (e) { setBad(message(e)); }
  };
  return (
    <div className="my-skins">
      <h3>Your Own Skins</h3>
      <p className="muted">Start from the skin you use now and change its colors, or open a skin file someone gave you.</p>
      {error && <Problem>{error}</Problem>}
      {list.length > 0 && <ul className="rows">{list.map((s) => (
        <li key={s.id}><span className="skin-name"><span className="swatches"><Swatch c={s.day} /><Swatch c={s.night} /></span><span><strong>{s.name}</strong><br /><span className="muted">{s.shared ? (s.mine ? "Shared with everyone" : `Shared by ${s.by || "someone who left"}`) : "Only you can use it"}</span></span></span>
          <div className="buttons"><button aria-label={`Edit ${s.name}`} onClick={() => open(s)}>Edit</button><button aria-label={`Save ${s.name} to a file`} onClick={() => save(s)}>Export</button><button aria-label={`Delete ${s.name}`} onClick={() => { setDone(""); setRemoving(s); }}>Delete</button></div></li>
      ))}</ul>}
      <div className="buttons"><button onClick={() => open({ name: "", day: from.day, night: from.night, shared: false })}>Make a skin</button><button onClick={() => file.current?.click()}>Import a skin file</button></div>
      <input ref={file} type="file" accept=".json,application/json" hidden onChange={(e) => { void load(e.target.files?.[0]); e.target.value = ""; }} />
      <p role="status" className="status ok">{done}</p>
      {bad && <Problem>{bad}</Problem>}
      {draft && <Editor start={draft} admin={admin} onClose={() => setDraft(undefined)} onSaved={async (id, name, fresh) => { await reload(); setDraft(undefined); setDone(`Saved ${name}.`); if (fresh) onUse(id); }} />}
      {removing && <Confirm title={`Delete the skin ${removing.name}?`} text={removing.shared ? "Everyone who uses it goes back to the default theme. Export it first if you may want it again." : "This can't be undone. Export it first if you may want it again."} action="Delete skin" onConfirm={async () => { await api("DELETE", `/api/skins/${removing.id}`); await reload(); setDone(`Deleted ${removing.name}.`); }} onClose={() => setRemoving(undefined)} />}
    </div>
  );
}

function Editor({ start, admin, onClose, onSaved }: { start: Draft; admin: boolean; onClose: () => void; onSaved: (id: string, name: string, fresh: boolean) => Promise<void> }) {
  const [d, setD] = useState(start);
  const [when, setWhen] = useState<When>(() => (isNight() ? "night" : "day"));
  const [leaving, setLeaving] = useState(false);
  const act = useAction();
  // The editor keeps the colors it opened with, so it stays readable whatever someone tries.
  const [own] = useState(() => { const now = getComputedStyle(document.documentElement); return { ...Object.fromEntries(colorNames.map(([k]) => [cssName(k), now.getPropertyValue(cssName(k))])), color: "var(--text)", colorScheme: isNight() ? "dark" : "light" } as CSSProperties; });
  const c = d[when], dirty = JSON.stringify(d) !== JSON.stringify(start), warnings = { day: hard(d.day), night: hard(d.night) };
  const other: When = when === "day" ? "night" : "day";
  const set = (k: keyof Colors, v: string) => setD({ ...d, [when]: { ...c, [k]: v } });
  useEffect(() => { tryOn({ day: d.day, night: d.night }); }, [d]); // the page behind it follows along
  useEffect(() => () => tryOn(), []);
  const close = () => (dirty ? setLeaving(true) : onClose());
  const keep = () => act.run(async () => {
    const body = { ...pickOut(d), shared: d.shared };
    const { id } = await api<{ id: string }>(d.id ? "PUT" : "POST", d.id ? `/api/skins/${d.id}` : "/api/skins", body);
    await onSaved(id, d.name, !d.id);
  });
  return (
    <Dialog title={start.id ? `Edit ${start.name}` : "Make a Skin"} wide style={own} onClose={close}>
      <form className="skin-editor" noValidate onSubmit={(e) => { e.preventDefault(); void keep(); }}>
        <Input label="Name" value={d.name} onChange={(name) => setD({ ...d, name })} error={act.fields.name} />
        <fieldset><legend>Version</legend><div className="segments">{(["day", "night"] as const).map((w) => <label key={w}><input type="radio" name="when" checked={when === w} onChange={() => setWhen(w)} /><span>{w === "day" ? "Day" : "Night"}{warnings[w].length > 0 && ` (${warnings[w].length})`}</span></label>)}</div>
          <p className="help">Every skin has both. The example and the page behind this window change right away.</p></fieldset>
        <div className="skin-both">
          <div className="colors">{colorNames.map(([k, name, about]) => <Color key={when + k} name={name} about={about} value={c[k]} was={start[when][k]} onChange={(v) => set(k, v)} />)}</div>
          <Sample c={c} night={when === "night"} />
        </div>
        <div role="status">{warnings[when].length > 0 ? <div className="note warning"><strong>Hard to read</strong><ul className="bullets">{warnings[when].map((w) => <li key={w}>{w}</li>)}</ul><p>You can still save it.</p></div>
          : <p className="status ok">Everything in the {when} version is easy to read.</p>}
          {warnings[other].length > 0 && <p className="muted">The {other} version has something that's hard to read too.</p>}</div>
        {admin && <Check label="Let everyone use it" checked={d.shared} onChange={(shared) => setD({ ...d, shared })} />}
        {(act.error || act.fields.colors || act.fields.shared) && <Problem>{act.error || act.fields.colors || act.fields.shared}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Saving…" : d.id ? "Save" : "Save and use it"}</button><button type="button" disabled={!dirty} onClick={() => setD({ ...start, name: d.name })}>Undo color changes</button><button type="button" onClick={close}>Cancel</button></div>
      </form>
      {leaving && <Confirm title="Leave without saving?" text="Your changes to this skin will be lost." action="Leave without saving" onConfirm={async () => onClose()} onClose={() => setLeaving(false)} />}
    </Dialog>
  );
}

// A color, chosen from the browser's own picker or typed.
function Color({ name, about, value, was, onChange }: { name: string; about: string; value: string; was: string; onChange: (v: string) => void }) {
  const [text, setText] = useState(value);
  useEffect(() => setText(value), [value]);
  const type = (v: string) => { setText(v); const x = v.trim().toLowerCase().replace(/^#?/, "#"); if (/^#[0-9a-f]{6}$/.test(x)) onChange(x); };
  return (
    <div className="color"><input type="color" aria-label={`${name}: choose a color`} value={value} onChange={(e) => onChange(e.target.value)} />
      <span><strong>{name}</strong>{value !== was && <button type="button" className="linklike" aria-label={`Undo ${name}`} onClick={() => onChange(was)}>Undo</button>}{about && <small className="muted">{about}</small>}</span>
      <input type="text" aria-label={`${name}: color code`} value={text} spellCheck={false} maxLength={7} onChange={(e) => type(e.target.value)} onBlur={() => setText(value)} /></div>
  );
}

// Real pieces of the app in the colors being edited.
function Sample({ c, night }: { c: Colors; night: boolean }) {
  const style = { ...Object.fromEntries(Object.entries(c).map(([k, v]) => [cssName(k), v])), colorScheme: night ? "dark" : "light" } as CSSProperties;
  return (
    <div className="skin-sample" style={style} aria-hidden="true" inert>
      <p className="sample-title">Big Buck Bunny</p>
      <p className="muted">2008 · 10 minutes</p>
      <p>A large rabbit deals with three bullies. <a href="/">More about it</a></p>
      <ul className="rows"><li><span>TorBox</span><StatusMark state="ok" /></li><li><span>Real-Debrid</span><StatusMark state="warning" /></li><li><span>The mount</span><StatusMark state="error" /></li></ul>
      <div className="sample-row">A highlighted row</div>
      <div className="buttons"><button type="button" className="primary">Search now</button><button type="button">Remove</button></div>
    </div>
  );
}
