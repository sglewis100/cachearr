import { useState } from "react";
import { api, message } from "./api";
import { Check, Choice, Dialog, Problem, useAction } from "./ui";
import { Pair } from "./naming";

type Found = { path: string; new: string; size: number; link: boolean; state: "plays" | "broken" | ""; season: number; episodes: number[]; quality: string; score: number; service: string; has: { path: string; same: boolean; quality: string; score: number } | null };
type Gone = { path: string; season: number; episodes: number[]; title: string; real: boolean };
type Findings = { folder: string; trouble: string; known: number; found: Found[]; gone: Gone[] };
type Season = { number: number; episodes: { number: number; title: string }[] };
type Kind = "movies" | "shows";

const two = (n: number) => String(n).padStart(2, "0");
const code = (season: number, list: number[]) => (list.length ? `S${two(season)}E${two(list[0]!)}${list.length > 1 ? `-E${two(list[list.length - 1]!)}` : ""}` : "");
const gb = (n: number) => `${(n / 1e9).toFixed(1)} GB`;
const files = (n: number) => `${n} ${n === 1 ? "file" : "files"}`;

// Compares a title's folder with what Cachearr has on record. Nothing changes until it's confirmed.
export function CheckFolder({ kind, id, title, seasons = [], disabled, reload }: { kind: Kind; id: string; title: string; seasons?: Season[]; disabled: boolean; reload: () => Promise<unknown> }) {
  const [data, setData] = useState<Findings>();
  const act = useAction();
  return (
    <>
      <button aria-haspopup="dialog" disabled={disabled || act.busy} onClick={() => act.run(async () => setData(await api<Findings>("GET", `/api/${kind}/${id}/folder`)))}>{act.busy ? "Checking…" : "Check folder"}</button>
      {act.error && <Problem>{act.error}</Problem>}
      {data && <Dialog title={`Folder of ${title}`} onClose={() => { setData(undefined); void reload(); }} wide><Results {...{ data, kind, id, seasons }} onClose={() => { setData(undefined); void reload(); }} /></Dialog>}
    </>
  );
}

type Plan = { take: boolean; rename: boolean; season: number; episodes: number[] };

function Results({ data, kind, id, seasons, onClose }: { data: Findings; kind: Kind; id: string; seasons: Season[]; onClose: () => void }) {
  // A file is added by default only if it plays, it's clear what it is, and nothing is there yet. If several fit one place, a person picks.
  const spot = (f: Found) => (kind === "movies" ? "movie" : code(f.season, f.episodes));
  const alone = (f: Found) => data.found.filter((x) => spot(x) === spot(f)).length === 1;
  const [plans, setPlans] = useState<Plan[]>(() => data.found.map((f) => ({ take: f.state === "plays" && !f.has && !!spot(f) && alone(f), rename: true, season: f.season, episodes: f.episodes })));
  const [doing, setDoing] = useState<string[]>(() => data.gone.map(() => ""));
  const [run, setRun] = useState<{ at: number; of: number; ok: number; bad: { name: string; why: string }[]; done: boolean }>();
  const change = (n: number, x: Partial<Plan>) => setPlans(plans.map((p, i) => (i === n ? { ...p, ...x } : p)));
  const adding = data.found.flatMap((f, n) => (plans[n]!.take ? [{ f, p: plans[n]! }] : [])), settling = data.gone.flatMap((g, n) => (doing[n] ? [{ g, how: doing[n]! }] : []));
  const places = adding.map(({ p }) => (kind === "movies" ? "movie" : code(p.season, p.episodes)));
  const clash = new Set(places).size < places.length, open = kind === "shows" && adding.some(({ p }) => !p.episodes.length);
  const total = adding.length + settling.length;
  const start = async () => {
    const jobs = [
      ...settling.map(({ g, how }) => ({ name: g.path, send: (last: boolean) => api("POST", `/api/${kind}/${id}/folder/gone`, { season: g.season, episodes: g.episodes, do: how, last }) })),
      ...adding.map(({ f, p }) => ({ name: f.path, send: (last: boolean) => api("POST", `/api/${kind}/${id}/folder/add`, { path: f.path, season: p.season, episodes: p.episodes, rename: p.rename, replace: true, last }) })),
    ];
    const bad: { name: string; why: string }[] = [];
    let ok = 0;
    for (const [n, j] of jobs.entries()) {
      setRun({ at: n + 1, of: jobs.length, ok, bad: [...bad], done: false });
      try { await j.send(n === jobs.length - 1); ok++; } catch (e) { bad.push({ name: j.name, why: message(e) }); }
    }
    setRun({ at: jobs.length, of: jobs.length, ok, bad, done: true });
  };
  if (data.trouble) return <><Problem>{data.trouble}</Problem><div className="buttons"><button onClick={onClose}>Close</button></div></>;
  if (run) return (
    <>
      <div role="status" className="naming-run">
        {run.done ? <p><strong className={`status ${run.bad.length ? "warning" : "ok"}`}>{run.bad.length ? "Done, except for some files." : "Done."}</strong> {files(run.ok)} settled.</p>
          : <><p><span className="spinner" aria-hidden="true" />Working on {run.at} of {run.of}.</p><progress max={run.of} value={run.at - 1} aria-label="Progress" /></>}
      </div>
      {run.bad.length > 0 && <ul className="rows">{run.bad.map((b) => <li key={b.name}><strong>{b.name}</strong><span className="problem">{b.why}</span></li>)}</ul>}
      <div className="buttons"><button disabled={!run.done} onClick={onClose}>Close</button></div>
    </>
  );
  return (
    <>
      <p className="muted mono">{data.folder}</p>
      <p>{data.known ? `${files(data.known)} ${data.known === 1 ? "is" : "are"} where ${data.known === 1 ? "it" : "they"} should be.` : "None of the files on record are here."} {!data.found.length && !data.gone.length ? "Nothing was added or removed outside Cachearr." : "Nothing changes until you confirm."}</p>
      {data.found.length > 0 && <section>
        <h3>New Files</h3>
        <ul className="rows found">{data.found.map((f, n) => {
          const p = plans[n]!, moved = p.season !== f.season || p.episodes.join() !== f.episodes.join();
          return (
            <li key={f.path}>
              <div className="found-file">
                <strong>{f.path}</strong>
                <span className="muted">{f.quality} · {f.size ? gb(f.size) : "size unknown"} · {f.link ? `a link, on ${f.service}` : "a file"} · <span className={`status ${f.state === "plays" ? "ok" : f.state === "broken" ? "error" : "unknown"}`}>{f.state === "plays" ? "Plays" : f.state === "broken" ? "Can't be played" : "Read when it's added"}</span></span>
                {f.has && (f.has.same ? <span>It leads to the same file as the one that's there already, so there's nothing to gain from it.</span> : <span>There's a file already: {f.has.quality}, {f.has.score} points. This one: {f.quality}, {f.score} points.</span>)}
                {f.state !== "broken" && <><div className="found-choices">
                  {kind === "shows" && <Pick seasons={seasons} plan={p} onChange={(x) => change(n, x)} />}
                  <Check label={f.has && !moved ? "Use this one instead" : "Add it"} checked={p.take} onChange={(take) => change(n, { take })} />
                  {p.take && <Check label="Rename it to match your names" checked={p.rename} onChange={(rename) => change(n, { rename })} />}</div>
                  {p.take && p.rename && f.new && !moved && f.new !== f.path && <Pair old={f.path} new={f.new} />}
                </>}
              </div>
            </li>
          );
        })}</ul>
      </section>}
      {data.gone.length > 0 && <section>
        <h3>Removed Files</h3>
        {data.gone.length > 1 && <Choice label="Do this with all of them" value="" onChange={(v) => setDoing(data.gone.map((g) => (v === "restore" && g.real ? "" : v === "-" ? "" : v)))} options={[{ value: "", label: "Choose…" }, ...ways(kind, false), { value: "-", label: "Nothing for now" }]} />}
        <ul className="rows found">{data.gone.map((g, n) => <li key={g.path}><div className="found-file"><strong>{g.path}</strong>
          <Choice label="What should happen?" value={doing[n]!} onChange={(v) => setDoing(doing.map((d, i) => (i === n ? v : d)))} options={[{ value: "", label: "Nothing for now" }, ...ways(kind, g.real)]} /></div></li>)}</ul>
        {kind === "movies" && <p className="help">If you don't want this movie any more, close this and choose Remove.</p>}
      </section>}
      {clash && <Problem>Two of the files you ticked are for the same {kind === "movies" ? "movie" : "episode"}. Keep one.</Problem>}
      {open && <Problem>Choose the episode for every file you ticked.</Problem>}
      <div className="buttons">
        {(data.found.length > 0 || data.gone.length > 0) && <button className="primary" disabled={!total || clash || open} onClick={() => void start()}>{total ? `Apply to ${files(total)}` : "Apply"}</button>}
        <button onClick={onClose}>{total ? "Cancel" : "Close"}</button>
      </div>
    </>
  );
}

const ways = (kind: Kind, real: boolean) => [
  ...(real ? [] : [{ value: "restore", label: "Put it back" }]), { value: "search", label: "Look for another release" },
  ...(kind === "shows" ? [{ value: "stop", label: "Stop wanting it" }] : []),
];

function Pick({ seasons, plan, onChange }: { seasons: Season[]; plan: Plan; onChange: (p: Partial<Plan>) => void }) {
  const now = plan.episodes.length ? `${plan.season}/${plan.episodes.join("+")}` : "";
  const all = seasons.flatMap((s) => s.episodes.map((e) => ({ value: `${s.number}/${e.number}`, label: `${code(s.number, [e.number])}${e.title ? ` ${e.title}` : ""}` })));
  const several = plan.episodes.length > 1 ? [{ value: now, label: code(plan.season, plan.episodes) }] : [];
  return <Choice label="Episode" value={now} onChange={(v) => { const [s, e] = v.split("/"); onChange(v ? { season: Number(s), episodes: e!.split("+").map(Number), take: true } : { episodes: [], take: false }); }} options={[{ value: "", label: "Choose the episode" }, ...several, ...all]} />;
}
