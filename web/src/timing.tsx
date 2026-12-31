import { useEffect, useState } from "react";
import { api, useApi } from "./api";
import { Check, Confirm, Input, Problem, useAction } from "./ui";
import { same, SaveLine, useUnsaved } from "./unsaved";

type Value = { id: string; group: string; name: string; help: string; unit: string; min: number; max: number; usual: number };
type Form = Record<string, string>;

const one = (n: number, unit: string) => `${n} ${n === 1 ? unit.replace(/s$/, "") : unit}`;

// How long Cachearr waits for things, each within a range.
export function TimingSettings() {
  const { data, error } = useApi<{ values: Value[]; now: Record<string, number> }>("/api/settings/timing");
  const [v, setV] = useState<Form>();
  const [kept, setKept] = useState<Form>();
  const [saved, setSaved] = useState(false);
  const [asking, setAsking] = useState(false);
  const act = useAction();
  useEffect(() => { if (data && !v) { const x = Object.fromEntries(data.values.map((t) => [t.id, String(data.now[t.id])])); setV(x); setKept(x); } }, [data]);
  const dirty = !!v && !same(v, kept);
  const put = (x: Form) => act.run(async () => { await api("PUT", "/api/settings/timing", { now: Object.fromEntries(Object.entries(x).map(([k, n]) => [k, Math.trunc(Number(n || 0))])) }); setV(x); setKept(x); setSaved(true); });
  const save = () => put(v!);
  useUnsaved(dirty, save);
  useEffect(() => { document.querySelector<HTMLElement>(".timing [aria-invalid=true]")?.focus(); }, [act.fields]);
  if (error) return <Problem>{error}</Problem>;
  if (!data || !v) return null;
  const wrong = Object.keys(act.fields).length;
  const usual = Object.fromEntries(data.values.map((t) => [t.id, String(t.usual)]));
  return (
    <section>
      <h2>Timing</h2>
      <p className="muted">How long Cachearr waits before it does things. The defaults suit most people. Changes count from now on.</p>
      <form className="timing" noValidate onSubmit={(e) => { e.preventDefault(); void save(); }}>
        {[...new Set(data.values.map((t) => t.group))].map((g) => (
          <section key={g} aria-label={g}><h3>{g}</h3><div className="timing-group">{data.values.filter((t) => t.group === g).map((t) => t.unit === "switch" ? (
            <div key={t.id}><Check label={t.name} checked={v[t.id] === "1"} onChange={(on) => { setSaved(false); setV({ ...v, [t.id]: on ? "1" : "0" }); }} /><p className="help">{t.help} Default: {t.usual ? "on" : "off"}.</p></div>
          ) : (
            <Input key={t.id} label={t.name} type="number" value={v[t.id]!} onChange={(n) => { setSaved(false); setV({ ...v, [t.id]: n }); }} error={act.fields[t.id]} help={`${t.help ? `${t.help} ` : ""}${t.min} to ${one(t.max, t.unit)}. Default: ${one(t.usual, t.unit)}.`} />
          ))}</div></section>
        ))}
        {wrong > 0 && <Problem>{wrong === 1 ? "One value" : `${wrong} values`} can't be used, so nothing was saved. The reason is below each.</Problem>}
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
      {!same(v, usual) && <button className="after" disabled={act.busy} onClick={() => setAsking(true)}>Use all defaults</button>}
      {asking && <Confirm title="Use all defaults?" text="Every value on this page goes back to its default." action="Use all defaults" plain onConfirm={async () => { await put(usual); }} onClose={() => setAsking(false)} />}
    </section>
  );
}
