import { useEffect, useState } from "react";
import { api, message, useApi } from "./api";
import { Check, Dialog, follow, Input, Problem, useAction } from "./ui";
import { PartOf } from "./find";
import { clash, sharing, twiceText } from "./match";
import { WrongBackups } from "./wrong";

type Found = { path: string; new: string; size: number; link: boolean; state: "plays" | "broken" | ""; season: number; episodes: number[]; part?: number; quality: string; score: number; service: string; has: { path: string; same: boolean; quality: string; score: number } | null };
type Gone = { path: string; season: number; episodes: number[]; title: string; real: boolean };
type Findings = { folder: string; trouble: string; known: number; found: Found[]; gone: Gone[] };
type Season = { number: number; episodes: { number: number; title: string }[] };
type Kind = "movies" | "shows";

const two = (n: number) => String(n).padStart(2, "0");
const code = (season: number, list: number[]) => (list.length ? `S${two(season)}E${two(list[0]!)}${list.length > 1 ? `-E${two(list[list.length - 1]!)}` : ""}` : "");
const gb = (n: number) => `${(n / 1e9).toFixed(1)} GB`;
const files = (n: number) => `${n} ${n === 1 ? "file" : "files"}`;

// Compares a title's folder with what Cachearr has on record. Nothing changes until it's confirmed.
export function CheckFolder({ kind, id, title, seasons, disabled, reload }: { kind: Kind; id: string; title: string; seasons?: Season[]; disabled?: boolean; reload: () => Promise<unknown> }) {
  const [data, setData] = useState<Findings>();
  const [list, setList] = useState<Season[]>([]);
  const [from, setFrom] = useState(""); // a folder in a mount
  const [picking, setPicking] = useState(false);
  const act = useAction();
  const look = (at: string) => act.run(async () => {
    const [found, show] = await Promise.all([api<Findings>("GET", `/api/${kind}/${id}/folder${at && `?from=${encodeURIComponent(at)}`}`), kind === "shows" && !seasons ? api<{ seasons: Season[] }>("GET", `/api/shows/${id}`) : undefined]);
    setList(seasons ?? show?.seasons ?? []); setFrom(at); setPicking(false); setData(found);
  });
  const close = () => { setData(undefined); setPicking(false); void reload(); };
  return (
    <>
      <button aria-haspopup="dialog" aria-label={`Check the folder of ${title}`} disabled={disabled || act.busy} onClick={() => look("")}>{act.busy && !data ? "Checking…" : "Check folder"}</button>
      {act.error && !data && <Problem>{act.error}</Problem>}
      {data && (picking
        ? <Dialog key="pick" title={`Find files for ${title}`} onClose={close} wide><PickMount title={title} busy={act.busy} error={act.error} onPick={look} onBack={() => setPicking(false)} /></Dialog>
        : <Dialog key="results" title={from ? `Files for ${title}` : `Folder of ${title}`} onClose={close} wide><Results key={from} {...{ data, kind, id, from }} seasons={list} onClose={close} onPick={() => setPicking(true)} /></Dialog>)}
    </>
  );
}

type InMounts = { total: number; list: { path: string; name: string; mount: string }[]; trouble: string[] };

// Finds a release's folder in the mounts by its name.
function PickMount({ title, busy, error, onPick, onBack }: { title: string; busy: boolean; error: string; onPick: (path: string) => void; onBack: () => void }) {
  const [text, setText] = useState(title);
  const [query, setQuery] = useState(title);
  const [chosen, setChosen] = useState("");
  useEffect(() => { const t = setTimeout(() => setQuery(text.trim()), 300); return () => clearTimeout(t); }, [text]);
  const { data, error: trouble } = useApi<InMounts>(query && `/api/mounts/folders?q=${encodeURIComponent(query)}`);
  const list = query ? data?.list ?? [] : [];
  return (
    <>
      <p>Everything in your debrid accounts is in your mounts. Find the folder that has the files, and Cachearr shows what's in it. Nothing changes until you confirm.</p>
      <Input label="Words in the folder's name" type="search" most={250} value={text} onChange={setText} autoFocus />
      {(trouble || error) && <Problem>{trouble || error}</Problem>}
      {data?.trouble.map((t) => <Problem key={t}>{t}</Problem>)}
      <p role="status" className="muted">{busy ? <><span className="spinner" aria-hidden="true" />Reading a little of each file. This can take a moment.</> : !query ? "Type a word or two." : !data ? "Looking…" : !data.total ? "No folder has these words. Try fewer of them." : data.total > list.length ? `Showing ${list.length} of ${data.total} folders. Add a word to narrow it down.` : `${data.total} ${data.total === 1 ? "folder" : "folders"}`}</p>
      {list.length > 0 && <ul className="rows">{list.map((f) => <li key={f.path}><span className="release"><strong>{f.name}</strong><br /><span className="muted">{f.mount}</span></span><button disabled={busy} aria-label={`Look in ${f.name}`} onClick={() => { setChosen(f.path); onPick(f.path); }}>{busy && chosen === f.path ? "Looking…" : "Look inside"}</button></li>)}</ul>}
      <div className="buttons"><button disabled={busy} onClick={onBack}>Back</button></div>
    </>
  );
}

type Differs = { kind: Kind; id: string; title: string; year: number; found: number; gone: number };
type Everything = { checked: number; titles: Differs[]; strays: { kind: Kind; name: string; files: number }[]; trouble: string[] };
const most = 25;

// What a folder that belongs to no title is likely called.
export const guess = (name: string) => name.replace(/[[{(][^\])}]*[\])}]/g, " ").replace(/\s+/g, " ").trim() || name;

// Does the same for every title at once, by looking only at names.
export function CheckAll({ go }: { go: (p: string) => void }) {
  const [data, setData] = useState<Everything>();
  const [shown, setShown] = useState(most);
  const act = useAction();
  const look = () => act.run(async () => setData(await api<Everything>("GET", "/api/files/folders")));
  const clean = data && !data.titles.length && !data.strays.length && !data.trouble.length;
  return (
    <section>
      <h2>Library Folders</h2>
      <p className="muted">Finds files that were added, renamed or removed outside Cachearr, in every title's folder. Nothing changes until you confirm it for each title.</p>
      <div className="search-line"><button disabled={act.busy} onClick={look}>{act.busy ? "Checking…" : data ? "Check all folders again" : "Check all folders"}</button>
        <p role="status" className={clean ? "status ok" : undefined}>{act.busy ? <><span className="spinner" aria-hidden="true" />Comparing every folder with what's on record.</> : data && (clean ? `All ${data.checked.toLocaleString()} folders are as they should be.` : `${data.titles.length} of ${data.checked.toLocaleString()} folders differ.`)}</p></div>
      {act.error && <Problem>{act.error}</Problem>}
      {data?.trouble.map((t) => <Problem key={t}>{t}</Problem>)}
      {!!data?.titles.length && <ul className="rows">{data.titles.slice(0, shown).map((t) => { const to = `/${t.kind}/${t.id}`; return (
        <li key={t.id}><span><a href={to} onClick={follow(to, go)}>{t.title}</a> <span className="muted">{t.year || ""}</span><br /><span className="muted">{[t.found && `${files(t.found)} Cachearr doesn't know`, t.gone && `${files(t.gone)} missing from the folder`].filter(Boolean).join(", ")}</span></span><div className="buttons"><CheckFolder kind={t.kind} id={t.id} title={t.title} reload={look} /></div></li>); })}</ul>}
      {!!data && data.titles.length > shown && <button className="after" onClick={() => setShown(shown + most)}>Show more</button>}
      {!!data?.strays.length && <details className="after"><summary>{data.strays.length} {data.strays.length === 1 ? "place has" : "places have"} videos that belong to no title</summary>
        <p className="muted">Add the title, and once it has a folder, choose Check folder on its page. Cachearr never deletes these.</p>
        <ul className="rows">{data.strays.map((x) => { const to = `/${x.kind}?add=${encodeURIComponent(guess(x.name))}`; return <li key={x.kind + x.name}><span><strong className="release">{x.name || `Loose in the ${x.kind} folder`}</strong><br /><span className="muted">{files(x.files)}</span></span>{x.name && <button aria-label={`Add ${guess(x.name)}`} onClick={() => go(to)}>Add the title</button>}</li>; })}</ul></details>}
    </section>
  );
}

type Plan = { take: boolean; rename: boolean; season: number; episodes: number[]; part: number };
type Applied = { done: number; bad: { name: string; reason: string }[]; wrong: number[] };
const atOnce = 10; // files in one request, so the progress moves and nothing waits too long

function Results({ data, kind, id, from, seasons, onClose, onPick }: { data: Findings; kind: Kind; id: string; from: string; seasons: Season[]; onClose: () => void; onPick: () => void }) {
  // A file is added by default only if it plays, it's clear what it is, and nothing is there yet. If several fit one place, a person picks.
  const spot = (f: Found) => (kind === "movies" ? "movie" : code(f.season, f.episodes) + (f.part ? `/${f.part}` : ""));
  const alone = (f: Found) => data.found.filter((x) => spot(x) === spot(f)).length === 1;
  const [plans, setPlans] = useState<Plan[]>(() => {
    const first = data.found.map((f) => ({ take: f.state === "plays" && !f.has && !!f.episodes.length === (kind === "shows") && alone(f), rename: true, season: f.season, episodes: f.episodes, part: f.part ?? 0 }));
    const bad = clash(first.filter((p) => p.take)); // half an episode isn't added by itself
    return bad ? first.map((p) => (p.part ? { ...p, take: false } : p)) : first;
  });
  const [doing, setDoing] = useState<string[]>(() => data.gone.map(() => ""));
  const [run, setRun] = useState<{ at: number; of: number; ok: number; bad: { name: string; why: string }[]; wrong: number[]; done: boolean }>();
  const [groups] = useState(() => sort(data.found, plans)); // stays as it was, so nothing jumps to another part while it's being chosen
  const [opened, setOpened] = useState<string[]>([]);
  const [preview, setPreview] = useState(false);
  const change = (n: number, x: Partial<Plan>) => setPlans(plans.map((p, i) => (i === n ? { ...p, ...x } : p)));
  const adding = data.found.flatMap((f, n) => (plans[n]!.take ? [{ f, p: plans[n]! }] : []));
  // What a ticked file takes the place of needs no answer of its own.
  const taken = (g: Gone) => (kind === "movies" ? adding.length > 0 : g.episodes.every((e) => adding.some(({ p }) => p.season === g.season && p.episodes.includes(e))));
  const settling = data.gone.flatMap((g, n) => (doing[n] && !taken(g) ? [{ g, how: doing[n]! }] : []));
  const shared = kind === "shows" ? sharing(adding.map((x) => x.p)) : new Map<string, Plan[]>();
  const twice = kind === "shows" ? clash(adding.map((x) => x.p)) : "", both = kind === "movies" && adding.length > 1, open = kind === "shows" && adding.some(({ p }) => !p.episodes.length);
  const total = adding.length + settling.length;
  const start = async () => {
    // The parts of an episode go together, as the first one with the rest behind it.
    const whole = adding.filter(({ p }) => !shared.has(code(p.season, p.episodes))).map((x) => [x]);
    for (const l of shared.values()) whole.push(adding.filter(({ p }) => l.includes(p)).sort((a, b) => a.p.part - b.p.part));
    const add = whole.map((l) => ({ files: l.length, body: { path: l[0]!.f.path, more: l.slice(1).map((x) => x.f.path), season: l[0]!.p.season, episodes: l[0]!.p.episodes, rename: l[0]!.p.rename, replace: true } }));
    const gone = settling.map(({ g, how }) => ({ season: g.season, episodes: g.episodes, do: how }));
    const rounds: { add: typeof add; gone: typeof gone }[] = [];
    for (let n = 0; n < gone.length; n += atOnce) rounds.push({ add: [], gone: gone.slice(n, n + atOnce) });
    for (let n = 0; n < add.length; n += atOnce) rounds.push({ add: add.slice(n, n + atOnce), gone: [] });
    const now = { at: 0, of: total, ok: 0, bad: [] as { name: string; why: string }[], wrong: [] as number[], done: false };
    for (const [n, r] of rounds.entries()) {
      setRun({ ...now });
      const size = r.gone.length + r.add.reduce((k, a) => k + a.files, 0);
      try {
        const x = await api<Applied>("POST", `/api/${kind}/${id}/folder/apply`, { from, add: r.add.map((a) => a.body), gone: r.gone, last: n === rounds.length - 1 });
        const failed = r.add.filter((a) => x.bad.some((b) => b.name === a.body.path)).reduce((k, a) => k + a.files, 0);
        now.ok += size - failed - (r.gone.length ? x.bad.length : 0); now.bad.push(...x.bad.map((b) => ({ name: b.name, why: b.reason }))); now.wrong.push(...x.wrong);
      } catch (e) { now.bad.push({ name: `${files(size)} in this round`, why: message(e) }); }
      now.at += size;
    }
    setRun({ ...now, wrong: [...new Set(now.wrong)], done: true });
  };
  const elsewhere = <button onClick={onPick}>{from ? "Look in another folder" : "Find files in a mount"}</button>;
  if (data.trouble) return <><Problem>{data.trouble}</Problem><div className="buttons">{elsewhere}<button onClick={onClose}>Close</button></div></>;
  if (run) return (
    <>
      <div role="status" className="naming-run">
        {run.done ? <p><strong className={`status ${run.bad.length ? "warning" : "ok"}`}>{run.bad.length ? "Done, except for some files." : "Done."}</strong> {files(run.ok)} settled.</p>
          : <><p><span className="spinner" aria-hidden="true" />{run.at} of {files(run.of)} done. They're handled {atOnce} at a time.</p><progress max={run.of} value={run.at} aria-label="Progress" /></>}
      </div>
      {run.bad.length > 0 && <ul className="rows">{run.bad.map((b) => <li key={b.name}><strong>{b.name}</strong><span className="problem">{b.why}</span></li>)}</ul>}
      {run.done && run.wrong.length > 0 && <WrongBackups show={id} ids={run.wrong} />}
      <div className="buttons"><button disabled={!run.done} onClick={onClose}>Close</button></div>
    </>
  );
  const titles = new Map(seasons.flatMap((x) => x.episodes.map((e) => [code(x.number, [e.number]), e.title])));
  const named = (season: number, list: number[], path: string) => { const c = kind === "shows" ? code(season, list) : "", t = list.length === 1 && titles.get(c); return c ? `${c}${t ? ` ${t}` : ""}` : path.split("/").pop()!; };
  const flip = (k: string) => setOpened(opened.includes(k) ? opened.filter((x) => x !== k) : [...opened, k]);
  const moved = (n: number) => { const f = data.found[n]!, p = plans[n]!; return p.season !== f.season || p.episodes.join() !== f.episodes.join() || p.part !== (f.part ?? 0); };
  const together = (p: Plan) => (p.take && p.episodes.length === 1 ? shared.get(code(p.season, p.episodes)) : undefined);
  const renames = from ? [] : adding.filter(({ p }) => p.rename || together(p)), known = renames.filter(({ f }) => f.new && !moved(data.found.indexOf(f)) && f.new !== f.path), later = renames.filter(({ f }) => moved(data.found.indexOf(f))).length;
  const can = data.found.flatMap((f, n) => (f.state !== "broken" ? [n] : []));
  const row = (n: number, ticks = true) => {
    const f = data.found[n]!, p = plans[n]!, group = together(p), show = opened.includes(f.path) || !!group, here = groups.choice.includes(n) && kind === "shows" && !f.episodes.length;
    const name = here ? f.path.split("/").pop()! : named(p.season, p.episodes, f.path) + (p.part ? `, part ${p.part}` : "");
    const say = !ticks ? f.has?.same && "The file you have already leads to the same one, so there's nothing to gain." : f.has && !moved(n) ? `Tick to replace the file you have: ${f.has.quality}, ${f.has.score} points. This one has ${f.score}.` : !p.take && !here && !alone(f) ? `Several files fit this ${kind === "movies" ? "movie" : "episode"}. Tick the one you want.` : f.state === "" && "Cachearr reads it when it's added, and leaves it out if it doesn't play.";
    return (
      <li key={f.path}>
        <div className={`one${ticks ? "" : " bare"}${here ? " picks" : ""}`}>
          {ticks && <input type="checkbox" checked={p.take} disabled={kind === "shows" && !p.episodes.length} aria-label={`${f.has && !moved(n) ? "Use this one instead" : "Add"}: ${name}`} onChange={() => change(n, { take: !p.take })} />}
          <button className="what" aria-expanded={show} onClick={() => flip(f.path)}><span>{name}</span></button>
          {here ? <EpisodePick seasons={seasons} plan={p} onChange={(x) => change(n, x)} /> : <span className="muted quality">{ticks && f.quality}</span>}
          <State state={f.has?.same ? "same" : f.state} />
          {say && <span className="say">{say}</span>}
        </div>
        {show && <div className="opened">
          <span className="mono muted">{f.path}</span>
          <span className="muted">{f.quality} · {f.size ? gb(f.size) : "size unknown"} · {from ? `on ${f.service}` : f.link ? `a link, on ${f.service}` : "a file"}</span>
          {f.state !== "broken" && <div className="found-choices">
            {kind === "shows" && !here && <label>Episode <EpisodePick seasons={seasons} plan={p} onChange={(x) => change(n, x)} /></label>}
            {group && <PartOf value={p.part} most={group.length} onChange={(part) => change(n, { part })} />}
            {!ticks && <Check label="Use this one anyway" checked={p.take} onChange={(take) => change(n, { take })} />}
            {!from && !group && <Check label="Rename file" checked={p.rename} onChange={(rename) => change(n, { rename })} />}
          </div>}
        </div>}
      </li>
    );
  };
  const { choice, ready, not } = groups, on = ready.filter((n) => plans[n]!.take), one = ready.every((n) => data.found[n]!.quality === data.found[ready[0]!]!.quality);
  const spots = ready.map((n) => code(data.found[n]!.season, data.found[n]!.episodes)), unfolded = opened.includes("ready");
  // Beside the first part that has files to add.
  const options = !from && data.found.some((f) => f.new && f.new !== f.path) && <div className="opts">
    <Check label="Rename files" checked={can.every((n) => plans[n]!.rename)} onChange={(rename) => setPlans(plans.map((p) => ({ ...p, rename })))} />
    {known.length + later > 0 && <button className="linklike" aria-haspopup="dialog" onClick={() => setPreview(true)}>Preview</button>}
  </div>;
  const waiting = data.gone.filter((g) => !taken(g)).length;
  return (
    <div className="folder">
      <p className="muted mono">{data.folder}</p>
      {from ? <p>{data.found.length ? "Tick the files you want, and Cachearr links them into the title's folder. The originals stay where they are." : "There are no videos in this folder."}</p> : <p>{data.known ? `${files(data.known)} ${data.known === 1 ? "is" : "are"} where ${data.known === 1 ? "it" : "they"} should be.` : "None of the files on record are here."} {!data.found.length && !data.gone.length ? "Nothing was added or removed outside Cachearr." : "Nothing changes until you confirm."}</p>}
      {choice.length > 0 && <section>
        <div className="top"><h3>Your Choice</h3>{!ready.length && options}</div>
        <ul>{choice.map((n) => row(n))}</ul>
      </section>}
      {ready.length > 0 && <section>
        <div className="top"><h3>Ready to Add</h3>{options}</div>
        {ready.length === 1 ? <ul>{row(ready[0]!)}</ul> : <>
          <div className="one all">
            <input type="checkbox" checked={on.length === ready.length} ref={(e) => { if (e) e.indeterminate = on.length > 0 && on.length < ready.length; }} aria-label="Add all of them" onChange={() => { const take = on.length < ready.length; setPlans(plans.map((p, n) => (ready.includes(n) ? { ...p, take } : p))); }} />
            <button className="what" aria-expanded={unfolded} onClick={() => flip("ready")}><span>{on.length === ready.length ? "" : `${on.length} of `}{files(ready.length)}, {spots[0]} to {spots[spots.length - 1]}</span></button>
            <span className="muted quality">{one && data.found[ready[0]!]!.quality}</span><State state="plays" />
          </div>
          {unfolded && <ul className="inner">{ready.map((n) => row(n))}</ul>}
        </>}
      </section>}
      {not.length > 0 && <section><div className="top"><h3>Can't Be Added</h3></div><ul>{not.map((n) => row(n, false))}</ul></section>}
      {data.gone.length > 0 && <section>
        <div className="top"><h3>Removed Files</h3>
          {waiting > 1 && <select aria-label="Do this with all of them" value="" onChange={(e) => { const v = e.target.value; setDoing(data.gone.map((g) => (v === "-" || v === "restore" && g.real ? "" : v))); }}><option value="">Do this with all…</option><option value="-">Nothing for now</option>{ways(kind, false).map((w) => <option key={w.value} value={w.value}>{w.label}</option>)}</select>}</div>
        <ul>{data.gone.map((g, n) => { const name = named(g.season, g.episodes, g.path), show = opened.includes(g.path); return (
          <li key={g.path}>
            <div className="one bare picks">
              <button className="what" aria-expanded={show} onClick={() => flip(g.path)}><span>{name}</span></button>
              {taken(g) ? <span className="muted">The new file takes its place.</span> : <select aria-label={`What should happen to ${name}`} value={doing[n]!} onChange={(e) => setDoing(doing.map((d, i) => (i === n ? e.target.value : d)))}><option value="">Nothing for now</option>{ways(kind, g.real).map((w) => <option key={w.value} value={w.value}>{w.label}</option>)}</select>}
            </div>
            {show && <div className="opened"><span className="mono muted">{g.path}</span></div>}
          </li>); })}</ul>
        {kind === "movies" && <p className="help">If you don't want this movie any more, close this and choose Remove.</p>}
      </section>}
      <div className="foot">
        {both && <Problem>Two of the files you ticked are for the same movie. Keep one.</Problem>}
        {twice && <Problem>{twiceText(twice)}</Problem>}
        {open && <Problem>Choose the episode for every file you ticked.</Problem>}
        <div className="buttons">
          {(data.found.length > 0 || data.gone.length > 0) && <button className="primary" disabled={!total || both || !!twice || open} onClick={() => void start()}>{total ? `Apply to ${files(total)}` : "Apply"}</button>}
          {elsewhere}
          <button onClick={onClose}>{total ? "Cancel" : "Close"}</button>
        </div>
      </div>
      {preview && <Renames list={known.map(({ f, p }) => ({ old: f.path, new: f.new, season: kind === "shows" ? p.season : undefined }))} later={later} onClose={() => setPreview(false)} />}
    </div>
  );
}

// Which part of the window each file starts in: a person decides, it's clear, or there's nothing to add.
export function sort(found: Kindof[], plans: { take: boolean }[]) {
  const out = { choice: [] as number[], ready: [] as number[], not: [] as number[] };
  found.forEach((f, n) => out[f.state === "broken" || f.has?.same ? "not" : plans[n]!.take ? "ready" : "choice"].push(n));
  const by = (a: number, b: number) => found[a]!.season - found[b]!.season || (found[a]!.episodes[0] ?? 0) - (found[b]!.episodes[0] ?? 0) || (found[a]!.part ?? 0) - (found[b]!.part ?? 0) || a - b;
  for (const l of Object.values(out)) l.sort(by);
  return out;
}
type Kindof = Pick<Found, "state" | "has" | "season" | "episodes" | "part">;

const states: Record<string, [string, string, string?]> = { plays: ["ok", "Plays", "M3 8.5 6.5 12 13 4.5"], broken: ["error", "Can't be played"], same: ["unknown", "Already there"], "": ["unknown", "Not read yet"] };
const State = ({ state }: { state: string }) => { const [tone, text, path] = states[state]!; return <span className={`status ${tone}`}>{path && <svg viewBox="0 0 16 16" aria-hidden="true"><path d={path} /></svg>}{text}</span>; };

// Every new name at once, by season.
function Renames({ list, later, onClose }: { list: { old: string; new: string; season?: number }[]; later: number; onClose: () => void }) {
  const dir = (p: string) => p.slice(0, p.lastIndexOf("/") + 1);
  return (
    <Dialog title={`Rename ${files(list.length + later)}`} onClose={onClose} wide>
      <div className="folder renames">
        <p className="muted">Nothing is renamed until you choose Apply.</p>
        {[...new Set(list.map((x) => x.season))].sort((a, b) => (a ?? 0) - (b ?? 0)).map((s) => (
          <section key={s ?? "movie"}>{s !== undefined && <h3>{s ? `Season ${two(s)}` : "Specials"}</h3>}
            <ul>{list.filter((x) => x.season === s).map((x) => { const cut = dir(x.old) === dir(x.new) ? dir(x.old).length : 0; return <li key={x.old}><span className="muted">Old</span><span className="mono">{x.old.slice(cut)}</span><span className="muted">New</span><span className="mono">{x.new.slice(cut)}</span></li>; })}</ul></section>
        ))}
        {later > 0 && <p className="muted">{later === 1 ? "1 file gets" : `${later} files get`} a name from the episode you chose for it.</p>}
        <div className="foot"><div className="buttons"><button onClick={onClose}>Back</button></div></div>
      </div>
    </Dialog>
  );
}

const ways = (kind: Kind, real: boolean) => [
  ...(real ? [] : [{ value: "restore", label: "Put it back" }]), { value: "search", label: "Look for another release" },
  ...(kind === "shows" ? [{ value: "stop", label: "Stop wanting it" }] : []),
];

function EpisodePick({ seasons, plan, onChange }: { seasons: Season[]; plan: Plan; onChange: (p: Partial<Plan>) => void }) {
  const now = plan.episodes.length ? `${plan.season}/${plan.episodes.join("+")}` : "";
  return (
    <select aria-label="Episode" value={now} onChange={(e) => { const v = e.target.value, [s, l] = v.split("/"); onChange(v ? { season: Number(s), episodes: l!.split("+").map(Number), take: true } : { episodes: [], take: false }); }}>
      <option value="">Choose the episode</option>
      {plan.episodes.length > 1 && <option value={now}>{code(plan.season, plan.episodes)}</option>}
      {seasons.flatMap((s) => s.episodes.map((e) => <option key={`${s.number}/${e.number}`} value={`${s.number}/${e.number}`}>{code(s.number, [e.number])}{e.title && ` ${e.title}`}</option>))}
    </select>
  );
}
