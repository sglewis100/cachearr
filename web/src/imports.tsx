import { useEffect, useState } from "react";
import { api, useApi, type LibrarySettings } from "./api";
import { anyManaged, findManaged, has, type Managed } from "./filter";
import { gb, Quality } from "./movies";
import { amounts } from "./shows";
import { Choice, Confirm, Dialog, follow, Input, moment, Problem, useAction } from "./ui";

type Source = { id: string; name: string; type: string; shows: boolean };
type Item = { id: number; sourceId: string; source: string; outsideId: number; show: boolean; title: string; year: number; status: "waiting" | "working" | "done" | "skipped" | "failed"; note: string; titleId: string; endedAt: number };
type State = { paused: boolean; perHour: number; sources: Source[]; items: Item[]; held: string; nextAt: number };

const page = 50;
const plural = (n: number, what: string) => `${n.toLocaleString()} ${what}${n === 1 ? "" : "s"}`;
const named = (x: { title: string; year: number }) => x.title + (x.year ? ` (${x.year})` : "");

export function Import({ go }: { go: (p: string) => void }) {
  const { data, error, reload } = useApi<State>("/api/imports", "imports integrations");
  const [id, setID] = useState("");
  const source = data?.sources.find((s) => s.id === id) ?? data?.sources[0];
  const services = "/settings/services/import";
  return (
    <>
      <section>
        <h2>Import from Sonarr and Radarr</h2>
        <p className="muted">Choose titles to bring over. Cachearr finds a release for each one with its own scoring, a few at a time. Only the list of titles comes over: your files and links stay where they are, and nothing changes in Sonarr or Radarr.</p>
        {error && <Problem>{error}</Problem>}
        {data && !data.sources.length && <div className="empty"><p>Connect Sonarr or Radarr first. You can remove them again when you've finished importing.</p><button className="primary" onClick={() => go(services)}>Connect Sonarr or Radarr</button></div>}
      </section>
      {data && data.items.length > 0 && <Queue state={data} go={go} reload={reload} />}
      {data && source && <Titles key={source.id} source={source} sources={data.sources} onSource={setID} items={data.items} go={go} reload={reload} />}
    </>
  );
}

const speeds = [{ value: "10", label: "Slow: up to 10 an hour" }, { value: "30", label: "Normal: up to 30 an hour" }, { value: "60", label: "Fast: up to 60 an hour" }, { value: "0", label: "No limit" }];

// How the import is going. The whole list is in a pop-up, since it can be long.
function Queue({ state, go, reload }: { state: State; go: (p: string) => void; reload: () => Promise<unknown> }) {
  const [open, setOpen] = useState(false);
  const act = useAction();
  const of = (s: Item["status"]) => state.items.filter((i) => i.status === s);
  const waiting = of("waiting"), now = of("working")[0], failed = of("failed"), over = of("done").length + of("skipped").length;
  const save = (x: Partial<{ paused: boolean; perHour: number }>) => act.run(async () => { await api("PUT", "/api/imports/settings", { paused: state.paused, perHour: state.perHour, ...x }); await reload(); });
  const left = waiting.length + (now ? 1 : 0), later = waiting[0]?.note;
  return (
    <section>
      <h2>Import Progress</h2>
      <div className="import-now" role="status">
        <progress value={over + failed.length} max={state.items.length} aria-label="Titles imported" />
        <p><strong>{left ? `${over.toLocaleString()} of ${plural(state.items.length, "title")} imported` : `Finished: ${plural(over, "title")} imported`}</strong>{failed.length > 0 && `, ${failed.length} failed`}</p>
        {now && <p><span className="spinner" aria-hidden="true" />Finding a release for {now.titleId ? <a href={`/${now.show ? "shows" : "movies"}/${now.titleId}`} onClick={follow(`/${now.show ? "shows" : "movies"}/${now.titleId}`, go)}>{named(now)}</a> : named(now)}.</p>}
        {left > 0 && (state.paused ? <p>Paused. {now ? "This title is finished first." : "Nothing more is added until you continue."}</p>
          : state.held ? <p>Waiting: {state.held}</p>
          : !now && state.nextAt > 0 ? <p>This hour's share is used up. The next title goes at {moment(state.nextAt)}.</p>
          : !now && later ? <p>{later}</p>
          : state.perHour > 0 && waiting.length > state.perHour && <p className="muted">The rest takes about {plural(Math.ceil(waiting.length / state.perHour), "hour")} at this speed.</p>)}
      </div>
      <div className="import-tools">
        {left > 0 && <Choice label="Speed" value={String(state.perHour)} onChange={(v) => void save({ perHour: Number(v) })} options={speeds} />}
        <div className="buttons">
          {left > 0 && <button disabled={act.busy} onClick={() => save({ paused: !state.paused })}>{state.paused ? "Continue" : "Pause"}</button>}
          <button aria-haspopup="dialog" onClick={() => setOpen(true)}>Show all {state.items.length.toLocaleString()}</button>
        </div>
      </div>
      {act.error && <Problem>{act.error}</Problem>}
      {open && <QueueList items={state.items} go={go} reload={reload} onClose={() => setOpen(false)} />}
    </section>
  );
}

const states: Record<Item["status"], string> = { working: "Being imported", waiting: "Waiting", failed: "Failed", done: "Imported", skipped: "Already in Cachearr" };

function QueueList({ items, go, reload, onClose }: { items: Item[]; go: (p: string) => void; reload: () => Promise<unknown>; onClose: () => void }) {
  const [text, setText] = useState(""), [status, setStatus] = useState(""), [shown, setShown] = useState(page);
  const [clearing, setClearing] = useState(false);
  const act = useAction();
  const found = items.filter((i) => (!status || i.status === status) && has(named(i), text));
  const ids = (s: Item["status"][]) => items.filter((i) => s.includes(i.status)).map((i) => i.id);
  const send = (what: "remove" | "retry", list: number[]) => act.run(async () => { await api("POST", "/api/imports/" + what, { ids: list }); await reload(); });
  const count = (s: Item["status"]) => ids([s]).length;
  return (
    <Dialog title="Imported and Waiting Titles" wide onClose={onClose}>
      <div className="import-dialog"><div className="filters">
        <Input label="Search titles" type="search" value={text} onChange={setText} />
        <Choice label="Status" value={status} onChange={setStatus} options={[{ value: "", label: "All" }, ...Object.entries(states).filter(([s]) => count(s as Item["status"])).map(([value, label]) => ({ value, label: `${label} (${count(value as Item["status"])})` }))]} />
      </div>
      <div className="buttons">
        {count("failed") > 0 && <button disabled={act.busy} onClick={() => send("retry", ids(["failed"]))}>Try failed ones again</button>}
        {count("waiting") > 0 && <button disabled={act.busy} onClick={() => setClearing(true)}>Remove all waiting</button>}
        {count("done") + count("skipped") > 0 && <button disabled={act.busy} onClick={() => send("remove", ids(["done", "skipped"]))}>Clear finished ones</button>}
      </div>
      {act.error && <Problem>{act.error}</Problem>}
      {!found.length && <p className="muted">No titles match.</p>}
      <ul className="rows">{found.slice(0, shown).map((i) => {
        const to = `/${i.show ? "shows" : "movies"}/${i.titleId}`;
        return (
          <li key={i.id}>
            <div>{i.titleId ? <a href={to} onClick={follow(to, go)}>{named(i)}</a> : <strong>{named(i)}</strong>}<p className="muted">{states[i.status]}{i.note && `. ${i.note}`}</p></div>
            <div className="buttons">
              {i.status === "failed" && <button disabled={act.busy} aria-label={`Try ${i.title} again`} onClick={() => send("retry", [i.id])}>Try again</button>}
              {(i.status === "waiting" || i.status === "failed") && <button disabled={act.busy} aria-label={`Remove ${i.title} from the list`} onClick={() => send("remove", [i.id])}>Remove</button>}
            </div>
          </li>
        );
      })}</ul>
      {found.length > shown && <button onClick={() => setShown(shown + page)}>Show more</button>}
      <div className="buttons"><button onClick={onClose}>Close</button></div></div>
      {clearing && <Confirm title="Remove all waiting titles?" text={`${plural(count("waiting"), "title")} won't be imported. Those already imported stay in Cachearr.`} action="Remove them" onConfirm={() => api("POST", "/api/imports/remove", { ids: ids(["waiting"]) }).then(reload)} onClose={() => setClearing(false)} />}
    </Dialog>
  );
}

function Titles({ source, sources, onSource, items, go, reload }: { source: Source; sources: Source[]; onSource: (id: string) => void; items: Item[]; go: (p: string) => void; reload: () => Promise<unknown> }) {
  const list = useApi<Omit<Managed, "state">[]>(`/api/imports/titles/${source.id}`);
  const [f, setF] = useState(anyManaged);
  const [picked, setPicked] = useState<ReadonlySet<number>>(new Set());
  const [shown, setShown] = useState(page);
  const [asking, setAsking] = useState(false);
  const [told, setTold] = useState("");
  const [again, setAgain] = useState(false);
  const what = source.shows ? "show" : "movie";
  const queued = new Map(items.filter((i) => i.sourceId === source.id).map((i) => [i.outsideId, i]));
  const all: Managed[] = (list.data ?? []).map((t) => {
    const q = queued.get(t.id), id = t.inLibrary || (q && (q.status === "done" || q.status === "skipped") ? q.titleId : "");
    return { ...t, inLibrary: id, state: id ? "here" : q?.status === "waiting" || q?.status === "working" ? "queued" : t.unknown ? "unknown" : "new" };
  });
  const found = findManaged(all, f), able = found.filter((t) => t.state === "new"), chosen = able.filter((t) => picked.has(t.id));
  const every = able.length > 0 && chosen.length === able.length;
  const set = (x: Partial<typeof anyManaged>) => { setF({ ...f, ...x }); setShown(page); };
  const pick = (id: number, on: boolean) => { const next = new Set(picked); if (on) next.add(id); else next.delete(id); setPicked(next); setTold(""); };
  const names = (get: (t: Managed) => string[]) => [...new Set(all.flatMap(get).filter(Boolean))].sort((a, b) => a.localeCompare(b));
  const choice = (label: string, key: keyof typeof anyManaged, options: [string, string][], any = "Any") => <Choice label={label} value={f[key]} onChange={(v) => set({ [key]: v })} options={[{ value: "", label: any }, ...options.map(([value, l]) => ({ value, label: l }))]} />;
  const same = (l: string[]) => l.map((x): [string, string] => [x, x]);
  const count = (s: Managed["state"]) => all.filter((t) => t.state === s).length;
  const genres = names((t) => t.genres), tags = names((t) => t.tags), qualities = names((t) => [t.quality]);
  // Another tab's import, or one that ends, changes what can still be chosen; the list itself is read once.
  useEffect(() => { if (picked.size && !chosen.length && !found.some((t) => picked.has(t.id))) setPicked(new Set()); }, [items]);
  return (
    <section>
      <h2>Choose {source.shows ? "Shows" : "Movies"}</h2>
      {sources.length > 1 && <div className="import-from"><Choice label="Import from" value={source.id} onChange={onSource} options={sources.map((s) => ({ value: s.id, label: s.name }))} /></div>}
      {list.error && <Problem>{list.error}</Problem>}
      {!list.data && !list.error && <p role="status"><span className="spinner" aria-hidden="true" />Reading the list from {source.name}.</p>}
      {list.data && !all.length && <p className="muted">{source.name} has no {what}s.</p>}
      {all.length > 0 && <>
        <div className="browse">
          <div className="browse-more">
            <Input label="Search by title" type="search" value={f.text} onChange={(text) => set({ text })} />
            {choice("Titles", "state", [["new", `Can be imported (${count("new")})`], ["here", `Already in Cachearr (${count("here")})`], ["queued", `Waiting (${count("queued")})`], ...(count("unknown") ? [["unknown", `Can't be matched (${count("unknown")})`] as [string, string]] : [])], `Everything (${all.length})`)}
            {choice("Monitored", "monitored", [["yes", "Monitored"], ["no", "Not monitored"]], "Either way")}
            {choice(source.shows ? "Episodes" : "File", "files", source.shows ? [["all", "Has them all"], ["some", "Has some"], ["none", "Has none"]] : [["all", "Has a file"], ["none", "Has no file"]])}
            {!source.shows && choice("File quality", "resolution", [["4k", "4K"], ["1080p", "1080p"], ["lower", "Below 1080p"]])}
            {qualities.length > 1 && choice(`${source.name} profile`, "quality", same(qualities))}
            {genres.length > 0 && choice("Genre", "genre", same(genres))}
            {tags.length > 0 && choice("Tag", "tag", same(tags))}
            <Input label="From year" type="number" value={f.from} onChange={(from) => set({ from })} />
            <Input label="To year" type="number" value={f.to} onChange={(to) => set({ to })} />
            {choice("Sort by", "sort", [["added", "Recently added"], ["newest", "Newest first"], ["oldest", "Oldest first"], ["size", "Largest first"]], "Title")}
          </div>
          <div className="browse-count">
            <button disabled={!able.length} onClick={() => { setPicked(every ? new Set() : new Set(able.map((t) => t.id))); setTold(""); }}>{every ? "Deselect all" : `Select all${able.length ? ` ${able.length.toLocaleString()}` : ""}`}</button>
            <button className="primary" aria-haspopup="dialog" disabled={!chosen.length} onClick={() => setAsking(true)}>Import{chosen.length ? ` ${plural(chosen.length, what)}` : ""}</button>
            <button disabled={again} onClick={async () => { setAgain(true); await list.reload(); setAgain(false); }}>Reload list</button>
            <button onClick={() => { setF(anyManaged); setShown(page); }}>Reset filters</button>
            <p role="status" className="muted">{again ? <><span className="spinner" aria-hidden="true" />Reading the list from {source.name}.</> : told || (chosen.length ? `${chosen.length.toLocaleString()} selected` : found.length ? `${found.length.toLocaleString()} of ${plural(all.length, what)}` : `No ${what}s match.`)}</p>
          </div>
        </div>
        <ul className="rows inbox">{found.slice(0, shown).map((t) => (
          <li key={t.id}>
            <input type="checkbox" disabled={t.state !== "new"} checked={t.state === "new" && picked.has(t.id)} aria-label={`Select ${named(t)}`} onChange={(e) => pick(t.id, e.target.checked)} />
            <div>
              {t.inLibrary ? <a href={`/${what}s/${t.inLibrary}`} onClick={follow(`/${what}s/${t.inLibrary}`, go)}>{named(t)}</a> : <strong>{named(t)}</strong>}
              <p className="muted">{[t.monitored ? "Monitored" : "Not monitored", source.shows ? `${t.files} of ${plural(t.episodes, "episode")}` : t.files ? (t.resolution ? `${t.resolution}p file` : "Has a file") : "No file", t.size > 0 && gb(t.size), t.quality, ...t.tags].filter(Boolean).join(" · ")}</p>
            </div>
            <span className="muted">{{ new: queued.get(t.id)?.status === "failed" ? "Failed before" : "", here: "In Cachearr", queued: "Waiting", unknown: source.shows ? "No TMDB or TheTVDB number" : "No TMDB number" }[t.state]}</span>
          </li>
        ))}</ul>
        {found.length > shown && <button onClick={() => setShown(shown + page)}>Show more</button>}
      </>}
      {asking && <Ask source={source} titles={chosen} onClose={() => setAsking(false)} onDone={async (n) => { setAsking(false); setPicked(new Set()); setTold(`${plural(n, what)} added to the import. Progress is shown above.`); await reload(); }} />}
    </section>
  );
}

function Ask({ source, titles, onClose, onDone }: { source: Source; titles: Managed[]; onClose: () => void; onDone: (n: number) => Promise<void> }) {
  const library = useApi<LibrarySettings>("/api/settings/library");
  const [quality, setQuality] = useState(""), [get, setGet] = useState("same");
  const act = useAction();
  const what = source.shows ? "show" : "movie", profile = quality || library.data?.profile || "";
  const off = titles.filter((t) => !t.monitored).length;
  return (
    <Dialog title={`Import ${plural(titles.length, what)}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => { const r = await api<{ count: number }>("POST", "/api/imports", { source: source.id, ids: titles.map((t) => t.id), profile, get: source.shows ? get : "" }); await onDone(r.count); })}>
        <ul className="plain">{titles.slice(0, 8).map((t) => <li key={t.id}>{named(t)}</li>)}{titles.length > 8 && <li className="muted">and {(titles.length - 8).toLocaleString()} more</li>}</ul>
        {library.data && <Quality value={profile} onChange={setQuality} error={act.fields.profile} />}
        {source.shows && <Choice label="Which episodes to get" value={get} onChange={setGet} error={act.fields.get} options={[{ value: "same", label: `Those ${source.name} monitors or has` }, ...amounts]} />}
        {off > 0 && <p className="muted">{off === titles.length ? (off === 1 ? "It isn't" : "None of these are") : `${off} of these ${off === 1 ? "isn't" : "aren't"}`} monitored in {source.name}. {source.shows ? "Cachearr only gets the episodes you choose above." : "Cachearr looks for them all the same."}</p>}
        <p className="muted">Once a title is here, stop {source.name} from managing it. If {source.name} replaces or deletes a release that Cachearr also uses, Cachearr has to repair its link.</p>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy || !profile}>Import {plural(titles.length, what)}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
