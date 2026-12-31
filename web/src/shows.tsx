import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { api, useApi, type Activity, type LibrarySettings, type User } from "./api";
import { Browse } from "./browse";
import { inOrder, type Entry } from "./filter";
import { type Backup, BackupList, faults, FileState, Fix, type Coming, type Look, Looking, NextLook, OnItsWay, backupsFound } from "./health";
import { Preview } from "./preview";
import { CheckFolder } from "./folder";
import { Interactive } from "./find";
import { Retitle } from "./retitle";
import { useRefresh } from "./refresh";
import { Log, orders } from "./log";
import { Added, can, Copied, date, Face, gb, Name, Points, Poster, Quality, Releases, Scores, SetupNote, Shelf, tongue, type Result, type ScoresOf } from "./movies";
import { Ask } from "./requests";
import { SeenMark, useSeen } from "./seen";
import { Check, Choice, Confirm, Dialog, Input, moment, Problem, useAction } from "./ui";
import { listed, outcome, tally, upcoming, counts } from "./words";
import { Suspects, type Suspect } from "./wrong";

export type Info = { tmdbId: number; title: string; listedTitle?: string; originalTitle?: string; aliases?: string[]; year: number; first?: string; overview?: string; tagline?: string; runtime?: number; genres?: string[]; poster?: string; backdrop?: string; logo?: string; language?: string;
  rating?: string; score?: number; votes?: number; stage?: string; networks?: string[]; creators?: string[]; cast?: { name: string; role?: string; photo?: string }[]; keywords?: string[] };
type Found = Info & { id?: string };
type Show = { id: string; profile: string; kind: "standard" | "daily" | "anime"; follow: boolean; keep: number; createdAt: number; info: Info; order: string; apart?: string };
export type Next = { season: number; number: number; title: string; airAt: number; aired: string };
export type Listed = Show & { addedBy: string; ready: number; missing: number; specialsReady: number; specialsMissing: number; searching: number; specialsSearching: number; broken: number; better: number; unaired: number; working: boolean; next: Next | null; files: { service: string; resolution: number; score: number; count: number }[] };
type Episode = { season: number; number: number; title: string; overview: string; aired: string; airAt: number; runtime: number; wanted: boolean; note: string; searchedAt: number; nextAt: number; status: "ready" | "missing" | "unaired" | "skipped" | "old"; better?: boolean; older: boolean; kept: boolean; copy: Copied | null; coming?: Coming; backups?: Backup[] };
type Season = { number: number; note: string; progress: string; working: number; searchedAt: number; episodes: Episode[]; order?: { wrong: Mixup[]; doubt: Mixup[] } };
type Mixup = { number: number; is: string }; // is: what the file looks like, if that's known
type Details = Show & { suspects: Suspect[]; words: string; target: number; searching: boolean; seasons: Season[]; look: Look };
type Found1 = Result & { covers: string };

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;
export const code = (e: { season: number; number: number }) => `S${String(e.season).padStart(2, "0")}E${String(e.number).padStart(2, "0")}`;
// The address that opens an episode on its show's page. What names it may be a range, as in "S01E02-E03", or a whole season.
export const episodePath = (show: string, named: string) => { const m = /^S(\d+)(?:E(\d+))?/.exec(named); return `/shows/${show}${m ? `?episode=${Number(m[1])}x${Number(m[2] ?? 0)}` : ""}`; };
// What to start an interactive search with. Sites number specials differently, so those go by their names.
const wordsFor = (name: string, season: Season, number: number) => !season.number ? [name, season.episodes.find((e) => e.number === number)?.title].filter(Boolean).join(" ") : `${name} ${number ? code({ season: season.number, number }) : `S${String(season.number).padStart(2, "0")}`}`;
const seasonName = (n: number) => (n ? `Season ${n}` : "Specials");

export function Shows({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error } = useApi<Listed[]>("/api/shows", "shows");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations");
  const [adding, setAdding] = useState(() => new URLSearchParams(location.search).get("add") ?? undefined); // what to search for, "" to start with nothing
  useEffect(() => { if (adding) history.replaceState(null, "", location.pathname); }, []);
  const [shown, setShown] = useState<string[]>();
  const manage = can(me, "library.manage"), seen = new Set(useSeen()?.shows);
  const entries = useMemo(() => data?.map((s): Entry => ({ id: s.id, title: s.info.title, names: [s.info.originalTitle ?? "", ...(s.info.aliases ?? []), ...(s.info.networks ?? []), ...(s.info.creators ?? []), ...(s.info.cast ?? []).map((p) => p.name)], year: s.info.year, minutes: s.info.runtime ?? 0,
    genres: s.info.genres ?? [], rating: s.info.rating ?? "", votes: s.info.score ?? 0, status: s.missing ? "missing" : s.ready ? "ready" : s.unaired ? "unreleased" : "unwanted", added: s.createdAt, addedBy: s.addedBy, broken: s.broken > 0, better: s.better > 0, files: s.files,
    has: [s.ready && "ready", s.missing && "missing", s.unaired && "unreleased", !s.missing && !s.ready && !s.unaired && "unwanted"].filter((x) => !!x) as string[] })) ?? [], [data]);
  const byId = new Map(data?.map((s) => [s.id, s]));
  const ask = !manage && can(me, "requests.create");
  const add = <button className="primary" disabled={!set.data || set.data.missingShows.includes("TMDB")} onClick={() => setAdding("")}>{ask ? "Request a show" : "Add show"}</button>;
  return (
    <>
      <header className="head"><div><h1>TV Shows</h1></div>{(manage || ask) && !!data?.length && add}</header>
      {error && <Problem>{error}</Problem>}
      {manage && set.data?.missingShows && <SetupNote me={me} missing={set.data.missingShows} what="shows" go={go} />}
      {data?.length === 0 && <div className="empty"><h2>No shows yet</h2><p>{manage ? "Add one, and Cachearr will find the best cached copy of each episode, then pick up new ones after they air." : "They'll appear here once they've been added."}</p>{(manage || ask) && add}</div>}
      {entries.length > 0 && <Browse what="shows" entries={entries} onShown={setShown} manage={manage} verb={ask ? "request" : "add"} find={(manage || ask) && set.data && !set.data.missingShows.includes("TMDB") ? setAdding : undefined} />}
      <ul className="posters">
        {shown?.flatMap((id) => byId.get(id) ?? []).map((s) => (
          <li key={s.id}><a href={`/shows/${s.id}`} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey || e.button) return; e.preventDefault(); go(`/shows/${s.id}`); }}>
            <Poster info={s.info} size="w342" />{seen.has(s.id) && <SeenMark />}<strong>{s.info.title}</strong><span className="muted">{s.info.year || "Year unknown"}</span><span className="counts">{counts(s).map(([text, tone]) => <span key={text} className={`status ${tone}`}>{text}</span>)}</span>
          </a></li>
        ))}
      </ul>
      {adding !== undefined && (ask ? <Ask kind="show" find={adding} go={go} onClose={() => setAdding(undefined)} /> : <AddShow profile={set.data?.profile ?? "best4k"} find={adding} go={go} onClose={() => setAdding(undefined)} />)}
    </>
  );
}

export const amounts = [
  { value: "all", label: "All episodes, and new ones as they air" }, { value: "latest", label: "The latest season, and new ones as they air" },
  { value: "new", label: "Only new episodes as they air" }, { value: "first", label: "Only the first season" },
];
// For those who add shows, rather than ask for them.
export const allAmounts = [...amounts, { value: "none", label: "Nothing for now, I'll choose myself" }];

// For daily and weekly shows nobody goes back to: older episodes make way for new ones.
function Keep({ value, onChange, error }: { value: number; onChange: (n: number) => void; error?: string }) {
  return (
    <div>
      <Check label="Keep only the latest episodes" checked={value !== 0} onChange={(on) => onChange(on ? 10 : 0)} />
      {value !== 0 && <Input label="Episodes to keep" type="number" value={value > 0 ? String(value) : ""} onChange={(v) => onChange(v ? Math.trunc(Number(v)) : -1)} error={error} help="When a new episode is ready, the oldest one is removed from your library. Specials always stay." />}
    </div>
  );
}

// After a show is added, the search comes back for the next one.
export function AddShow({ profile: start, pick, find = "", go, onClose }: { profile: string; pick?: Info; find?: string; go: (p: string) => void; onClose: () => void }) {
  const [q, setQ] = useState(find);
  const [found, setFound] = useState<Found[]>();
  const [picked, setPicked] = useState(pick);
  const [profile, setProfile] = useState(start);
  const [get, setGet] = useState("all");
  const [keep, setKeep] = useState(0);
  const [added, setAdded] = useState<Found[]>([]);
  const act = useAction();
  const look = async () => { if (q.trim()) setFound(await api("GET", `/api/lookup/shows?q=${encodeURIComponent(q.trim())}`)); };
  useEffect(() => { if (find) void act.run(look); }, []);
  if (picked)
    return (
      <Dialog key="pick" title={`Add ${picked.title}?`} onClose={onClose}>
        <form onSubmit={act.submit(async () => { const s = await api<Show>("POST", "/api/shows", { tmdbId: picked.tmdbId, profile, get, keep }); if (pick) return onClose(); setAdded([{ ...picked, id: s.id }, ...added]); setQ(""); setFound(undefined); setPicked(undefined); })}>
          <div className="picked"><Poster info={picked} size="w185" /><div><strong>{picked.title} {picked.year ? `(${picked.year})` : ""}</strong><p className="muted">{picked.overview}</p></div></div>
          <div><Choice label="Episodes to get" value={get} onChange={setGet} options={allAmounts} error={act.fields.get} />{get === "none" && <p className="help">The show is only added. Nothing is searched or downloaded until you pick releases with Interactive search, or tick the episodes you want on its page.</p>}</div>
          <Keep value={keep} onChange={setKeep} error={act.fields.keep} />
          <Quality value={profile} onChange={setProfile} error={act.fields.profile} />
          {act.error && <Problem>{act.error}</Problem>}
          <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Adding…" : "Add show"}</button><button type="button" onClick={() => (pick ? onClose() : setPicked(undefined))}>{pick ? "Cancel" : "Back"}</button></div>
        </form>
      </Dialog>
    );
  return (
    <Dialog key="find" title="Add a Show" onClose={onClose}>
      <form onSubmit={act.submit(look)}>
        <Input label="Title" value={q} onChange={setQ} help="Add the year it started to narrow it down." autoFocus />
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Searching…" : "Search"}</button><button type="button" onClick={onClose}>{added.length ? "Done" : "Cancel"}</button></div>
      </form>
      {!found && <Added list={added} path="/shows" go={go} />}
      <div aria-live="polite">{found?.length === 0 && <p className="after">No shows found. Check the spelling.</p>}</div>
      {!!found?.length && <ul className="found">{found.map((s) => (
        <li key={s.tmdbId}><button onClick={() => (s.id ? go(`/shows/${s.id}`) : setPicked(s))}><Poster info={s} size="w185" /><span><strong>{s.title}</strong><span className="muted">{s.year || "Year unknown"}{s.id && ", already in your library"}</span></span></button></li>
      ))}</ul>}
      <p className="help after">This product uses the TMDB API but is not endorsed or certified by TMDB.</p>
    </Dialog>
  );
}

const marks: Record<Episode["status"], [string, string]> = { ready: ["Ready", "ok"], missing: ["Looking", "warning"], unaired: ["Not aired yet", "unknown"], skipped: ["Not wanted", "unknown"], old: ["Not kept", "unknown"] };

type Shared = { show: string; title: string; words: string; seasons: Season[]; keep: number; target: number; season: Season; manage: boolean; me: User; go: (p: string) => void; look: Look; seen: ReadonlySet<string>; reload: () => Promise<unknown> };

// The search button for a season (number 0) or an episode, with its progress and outcome beside it,
// and what it found.
function Search({ show, title, words, seasons, season, manage, look, reload, number, searchedAt, label, note, copy, coming, canSearch }: Shared & { number: number; searchedAt: number; label: string; note: string; copy?: Copied | null; coming?: Coming; canSearch: boolean }) {
  const [asked, setAsked] = useState<{ before: number; hash: string; sent: boolean; fix?: boolean }>();
  const [open, setOpen] = useState(false);
  const [use, setUse] = useState<Found1>();
  const [fixing, setFixing] = useState(false);
  const [viewing, setViewing] = useState(false);
  const act = useAction();
  const working = season.working === number, starting = !!asked && !asked.sent, finished = !!asked?.sent && !working;
  const busy = act.busy || starting || season.working >= 0;
  const mine = look?.season === season.number && look.episode === number ? look : null;
  const search = async (hash = "", anyway = false) => {
    const mine = { before: searchedAt, hash, sent: false };
    setAsked(mine);
    try { await api("POST", `/api/shows/${show}/search`, { season: season.number, episode: number, hash, anyway }); } catch (e) { setAsked(undefined); throw e; }
    await reload();
    setAsked({ ...mine, sent: true });
  };
  const fix = async (wrong: boolean) => {
    const mine = { before: searchedAt, hash: "", sent: false, fix: true };
    setAsked(mine);
    try { await api("POST", `/api/shows/${show}/fix`, { season: season.number, episode: number, wrong }); } catch (e) { setAsked(undefined); throw e; }
    await reload();
    setAsked({ ...mine, sent: true });
  };
  const progress = starting || working ? <p><span className="spinner" aria-hidden="true" />{(working && season.progress) || "Starting the search."}</p>
    : finished ? (searchedAt !== asked.before ? <p><strong className="status ok">Search finished.</strong> {note || "The chosen release is linked."}{backupsFound(mine)}</p> : <p className={asked.fix ? undefined : "problem"}>{note || (asked.fix ? "The file works." : "The search didn't finish.")}{backupsFound(mine)}</p>)
    : <p className="muted">{note}{searchedAt > 0 && ` Last searched ${moment(searchedAt)}.`}</p>;
  return (
    <div className="search">
      <div className="search-line">
        {manage && canSearch && <button disabled={busy || !!coming} onClick={() => act.run(() => search())}>{starting || working ? "Searching…" : label}</button>}
        <div role="status">{coming && !starting && !working ? <p><OnItsWay coming={coming} manage={manage} /></p> : progress}{!starting && !working && (!finished || mine?.working) && <Looking look={mine} />}</div>
        <div className="buttons">
          {manage && searchedAt > 0 && <button aria-haspopup="dialog" onClick={() => setOpen(true)}>Search results</button>}
          {manage && <Interactive kind="shows" id={show} title={`${title}, ${number ? code({ season: season.number, number }) : seasonName(season.number)}`} words={wordsFor(words, season, number)} season={season.number} seasons={seasons} reload={reload} />}
          {manage && number > 0 && copy && <button aria-haspopup="dialog" onClick={() => setViewing(true)}>Preview</button>}
          {manage && number > 0 && copy && <button aria-haspopup="dialog" disabled={busy} onClick={() => setFixing(true)}>Fix</button>}
        </div>
      </div>
      {viewing && <Preview what={code({ season: season.number, number })} path={`/api/shows/${show}`} query={`?season=${season.number}&episode=${number}`} about={copy?.file && <Clues copy={copy} />} busy={busy} onWrong={() => fix(true)} onClose={() => setViewing(false)} />}
      {fixing && <Fix what={code({ season: season.number, number })} onFix={fix} onClose={() => setFixing(false)} />}
      {act.error && <Problem>{act.error}</Problem>}
      {open && <Dialog read title={`Search Results for ${number ? code({ season: season.number, number }) : seasonName(season.number)}`} onClose={() => setOpen(false)}>
        <div role="status" className="progress">{progress}</div>
        <Results {...{ show, manage, copy, busy }} list={number ? [] : season.episodes} season={season.number} number={number} pending={starting || working ? asked?.hash : undefined} onUse={setUse} />
      </Dialog>}
      {use && <Confirm title={use.service ? "Use this release?" : "Try this release?"} text={`${use.service ? "" : `Cachearr will add it to ${use.untried} to find out whether it's cached. `}${use.title} holds ${use.covers || "these episodes"}. ${number ? "Only this episode will change. " : ""}${use.reason ? `Cachearr turned it down: ${use.reason} ` : ""}${number ? "Its current file stays" : "Current files stay"} until the new ${number ? "one has" : "ones have"} been read successfully.`} action={use.service ? "Use this release" : "Try this release"} plain onConfirm={(anyway) => search(use.hash, anyway)} onClose={() => setUse(undefined)} />}
    </div>
  );
}

// The search for everything a show is missing, with its progress and outcome beside the button.
function SearchAll({ show, manage, reload, children }: { show: Details; manage: boolean; reload: () => Promise<unknown>; children: ReactNode }) {
  const [asked, setAsked] = useState<{ missing: string[]; sent: boolean }>();
  const act = useAction();
  const meta = useRefresh(`/api/shows/${show.id}`, reload);
  const episodes = show.seasons.flatMap((x) => x.episodes);
  const working = show.searching || (!!asked && !asked.sent), at = show.seasons.find((x) => x.working >= 0);
  const left = asked ? episodes.filter((e) => asked.missing.includes(code(e)) && e.status === "missing") : [];
  const search = async () => {
    setAsked({ missing: episodes.filter((e) => e.status === "missing").map(code), sent: false });
    try { await api("POST", `/api/shows/${show.id}/search`, {}); } catch (e) { setAsked(undefined); throw e; }
    await reload();
    setAsked((a) => a && { ...a, sent: true });
  };
  if (!manage) return null;
  return (
    <div className="search">
      <div className="search-line below">
        <div className="buttons"><button disabled={act.busy || meta.busy || working || !!at} onClick={() => act.run(search)}>{working ? "Searching…" : "Search now"}</button>{meta.button(act.busy || working || !!at)}<CheckFolder kind="shows" id={show.id} title={show.info.title} disabled={act.busy || working || !!at} seasons={show.seasons} reload={reload} /><Interactive kind="shows" id={show.id} title={show.info.title} words={show.words} seasons={show.seasons} reload={reload} />{children}</div>
        <div role="status">
          {meta.note}
          {working ? <p><span className="spinner" aria-hidden="true" />{at ? `${seasonName(at.number)}: ${at.progress || "Starting the search."}` : "Starting the search."}</p>
            : asked && <p><strong className="status ok">Search finished.</strong> {asked.missing.length ? outcome(asked.missing.length, left) : "No episodes are missing."}{show.look?.season === -1 && backupsFound(show.look)}</p>}
          {!working && show.look?.season === -1 && (!asked || show.look.working) && <Looking look={show.look} />}
        </div>
      </div>
      {(act.error || meta.error) && <Problem>{act.error || meta.error}</Problem>}
    </div>
  );
}

type ResultsProps = { show: string; list: Episode[]; season: number; number: number; copy?: Copied | null; manage: boolean; busy: boolean; pending?: string; onUse: (r: Found1) => void };

function Results(p: ResultsProps) {
  const own = useApi<Found1[]>(`/api/shows/${p.show}/results?season=${p.season}&episode=${p.number}`, "shows");
  if (own.error) return <Problem>{own.error}</Problem>;
  if (!own.data) return null;
  if (p.number) return <EpisodeResults {...p} own={own.data} />;
  // For a season, how many of its episodes each release provides.
  const partly = new Map<string, number>();
  for (const e of p.list) if (e.copy) partly.set(e.copy.hash, (partly.get(e.copy.hash) ?? 0) + 1);
  const whole = [...partly].find(([, n]) => n === p.list.length)?.[0];
  return own.data.length ? <Releases {...p} results={own.data} using={whole} partly={partly} /> : <p className="muted">No releases were found.</p>;
}

// An episode often comes from a search of its whole season, so those results are offered as well.
function EpisodeResults({ own, ...p }: ResultsProps & { own: Found1[] }) {
  const { data, error } = useApi<Found1[]>(`/api/shows/${p.show}/results?season=${p.season}&episode=0&holding=${p.number}`, "shows");
  const [chosen, setChosen] = useState<string>();
  if (error) return <Problem>{error}</Problem>;
  if (!data) return null;
  const holds = (list: Found1[]) => !!p.copy && list.some((r) => r.hash === p.copy!.hash);
  const from = !data.length ? "episode" : !own.length ? "season" : chosen ?? (!holds(own) && holds(data) ? "season" : "episode");
  const list = from === "season" ? data : own, used = !holds(own) && data.find((r) => r.hash === p.copy?.hash), whole = seasonName(p.season).replace("S", "s");
  return (
    <div className="search">
      {used && <p>This episode came from the search of the whole {p.season ? "season" : "specials list"}. It uses <strong className="release">{used.title}</strong>, which holds {used.covers || "several episodes"}.</p>}
      {own.length > 0 && data.length > 0 && <Choice label="Results from" value={from} onChange={setChosen} options={[{ value: "episode", label: "The search for this episode" }, { value: "season", label: `The search for all of ${whole}` }]} />}
      {from === "season" && <p className="muted">These come from the latest search for all of {whole}. Only releases that include this episode are shown.</p>}
      {list.length ? <Releases key={from} {...p} results={list} using={p.copy?.hash} /> : <p className="muted">No releases were found.</p>}
    </div>
  );
}

// A choice that the browser remembers.
export function useOrder(key: string, usual: string) {
  const [order, setOrder] = useState(() => { try { return localStorage.getItem(key) ?? usual; } catch { return usual; } });
  return [order, (o: string) => { setOrder(o); try { localStorage.setItem(key, o); } catch { /* storage may be off */ } }] as const;
}

// What happened to a show, or to one episode, with a search and a sort.
function History({ show, me, go, season = 0, number = 0 }: { show: string; me: User; go: (p: string) => void; season?: number; number?: number }) {
  const { data, error } = useApi<Activity[]>(`/api/shows/${show}/history?season=${season}&episode=${number}`, "shows");
  if (error) return <Problem>{error}</Problem>;
  if (!data) return null;
  return <Log entries={data} me={me} go={go} />;
}

// Episodes whose file may be another one's, by its name or by how other releases number the season.
const mixedUp = (season: Season) => [...(season.order?.wrong ?? []), ...(season.order?.doubt ?? [])];
const mixup = (x: Mixup) => x.is ? `The file's name looks like ${x.is}.` : "It was matched by its number only, and releases number this season in different ways.";
const confirmed = (show: string, season: number, number: number) => api("POST", `/api/shows/${show}/confirm`, { season, number });

type More = { more: { directors: string[]; writers: string[]; guests: { name: string; role?: string }[]; score: number; votes: number } | null; scores: ScoresOf };

// Who made an episode and what people think of it. It's looked up only when someone opens it.
function EpisodeAbout({ show, e }: { show: string; e: Episode }) {
  const [open, setOpen] = useState(false);
  const { data, error } = useApi<More>(open ? `/api/shows/${show}/episodes/${e.season}/${e.number}` : "", "none");
  const m = data?.more, guests = m?.guests.map((p) => (p.role ? `${p.name} (${p.role})` : p.name)).join(", ");
  const rows = m ? ([["Director", m.directors.join(", ")], ["Writer", m.writers.join(", ")], ["Guest cast", guests]] as const).filter(([, v]) => v) : [];
  return (
    <details onToggle={(x) => setOpen((was) => was || x.currentTarget.open)}><summary>Cast, Crew and Scores</summary>
      {error ? <Problem>{error}</Problem> : !data ? <p role="status"><span className="spinner" aria-hidden="true" />Getting the details.</p>
        : !rows.length && !m?.votes && !data.scores ? <p className="muted">Nothing is known about this episode's cast, crew or scores yet.</p>
        : <><Scores i={m ?? {}} known={data.scores} /><dl className="facts">{rows.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl></>}
    </details>
  );
}

function EpisodeRow({ e, open, setOpen, ...shared }: Shared & { e: Episode; open: boolean; setOpen: (open: boolean) => void }) {
  const [asking, setAsking] = useState(false);
  const [taking, setTaking] = useState(false);
  const act = useAction();
  const { season, show, keep, target, manage, reload } = shared;
  const want = async (wanted: boolean) => { await api("PUT", `/api/shows/${show}/wanted`, { season: e.season, episode: e.number, wanted }); await reload(); };
  const latest = `latest ${keep === 1 ? "episode" : `${keep} episodes`}`, on = e.wanted && !e.older, kept = e.kept && keep > 0;
  const mixed = manage && mixedUp(season).find((x) => x.number === e.number), doubt = e.copy && !e.copy.health ? e.copy.doubt || (mixed && mixup(mixed)) : "";
  const working = season.working === e.number || (season.working === 0 && e.status === "missing");
  const [label, tone] = working ? ["Working on it", "accent"] : e.copy?.health ? faults[e.copy.health] : doubt ? ["Check this one", "warning"] : marks[e.status];
  const soon = e.status === "unaired" && e.airAt > 0;
  return (
    <li>
      <button className="episode" aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <span className="number">{e.number}</span>
        <span className="name"><strong>{e.title || `Episode ${e.number}`}</strong><span className="muted">{e.aired ? date(e.aired) : "No air date yet"}{manage && e.copy && ` · ${gb(e.copy.size)}`}{kept && " · always kept"}{shared.seen.has(`${e.season}x${e.number}`) && " · watched"}</span></span>
        <span className={`status ${tone}`}>{label}</span>
      </button>
      {open && <Dialog read title={`${code(e)}: ${e.title || `Episode ${e.number}`}`} onClose={() => setOpen(false)}><div className="episode-more">
        <p><span className={`status ${tone}`}>{label}</span> {e.copy?.health && `${e.copy.trouble} `}<span className="muted">{e.aired ? date(e.aired) : "No air date yet"}{e.runtime > 0 && ` · ${e.runtime} min`}</span></p>
        {e.overview && <p className="overview">{e.overview}</p>}
        <EpisodeAbout show={show} e={e} />
        {e.copy && doubt && <div className="doubt"><p><strong>Is this the right file?</strong> {doubt}</p><Clues copy={e.copy} here={e} />{manage && <><p className="muted">Play some of it with Preview, below. If it's wrong, choose Fix and report it, and Cachearr looks for another.</p><div className="buttons"><button disabled={act.busy} onClick={() => act.run(async () => { await confirmed(show, e.season, e.number); await reload(); })}>{act.busy ? "Saving…" : "It's the right one"}</button></div></>}</div>}
        {soon && e.wanted && <p className="muted">Cachearr will start looking after it airs, from {moment(e.airAt)}.</p>}
        {e.older && <p className="muted">{e.copy ? `Older than the ${latest} this show keeps, so it will be removed once newer ones have files.` : `Older than the ${latest} this show keeps.`}</p>}
        {kept && <p className="muted">Always kept, on top of the {latest}.</p>}
        {e.status === "missing" && <NextLook at={e.nextAt} soon="within a few minutes" />}
        {manage && <Check label="Get this episode" checked={on} onChange={(wanted) => { if (wanted ? e.older : kept && e.copy) setAsking(true); else void act.run(() => want(wanted)); }} />}
        {act.error && <Problem>{act.error}</Problem>}
        <Search {...shared} number={e.number} searchedAt={e.searchedAt} label="Search now" note={e.note} copy={e.copy} coming={e.coming} canSearch={!e.older && e.airAt !== 0 && e.airAt * 1000 <= Date.now()} />
        {manage && e.copy && <details><summary>Current File</summary><p className="release">{e.copy.title}</p><p className="muted">{gb(e.copy.size)}{e.copy.files ? ` in ${e.copy.files} parts` : ""} on {e.copy.service}, linked {moment(e.copy.linkedAt)}{e.copy.manual ? ", chosen by hand" : ", the best match when it was linked"}</p><FileState copy={e.copy} /><BackupList backups={e.backups} /><Points points={e.copy.points} score={e.copy.score} />{e.better && <p className="muted">Good enough is {target} points, so a better release may replace this one.</p>}</details>}
        {manage && e.copy && <div className="buttons"><button onClick={() => setTaking(true)}>Remove from library</button></div>}
        {taking && <Confirm title={`Remove ${code(e)} from your library?`} text="Cachearr will take its link out of the folder and stop looking for this episode. If the file holds other episodes too, they go with it. Nothing is deleted from your debrid account, and ticking “Get this episode” brings it back." action="Remove episode" onConfirm={async () => { await api("POST", `/api/shows/${show}/folder/gone`, { season: e.season, episodes: [e.number], do: "stop", last: true }); await reload(); }} onClose={() => setTaking(false)} />}
        {manage && <section><h3>History</h3><History show={show} me={shared.me} go={shared.go} season={e.season} number={e.number} /></section>}
        {asking && (on
          ? <Confirm title="Stop keeping this episode?" text={`${code(e)} will no longer be kept on purpose. If it's older than the ${latest}, Cachearr will remove it from your library. Nothing is deleted from your debrid account.`} action="Stop keeping it" onConfirm={() => want(false)} onClose={() => setAsking(false)} />
          : <Confirm title="Keep this older episode?" text={`This show keeps only its ${latest}, and ${code(e)} is older. Cachearr will ${e.copy ? "keep it" : "get it and keep it"} until you untick this box. It doesn't count toward the ${latest}.`} action={e.copy ? "Always keep it" : "Get and keep it"} plain onConfirm={() => want(true)} onClose={() => setAsking(false)} />)}
      </div></Dialog>}
    </li>
  );
}

// What a doubtful file's name can mean, so a person knows what to look for in it.
function Clues({ copy, here }: { copy: Copied; here?: { season: number; number: number } }) {
  if (!copy.file) return null;
  return <div className="clues"><p className="release">{copy.file}</p>{copy.readings && <><p className="muted">{copy.readings.length > 1 ? "Going by its name, it could be:" : "Going by its name, it is:"}</p><ul>{copy.readings.map((r) => (
    <li key={r.from.join() + code(r)}><strong>{code(r)}: {r.title}</strong>{here && here.season === r.season && here.number === r.number && ", as linked"} <span className="muted">({[r.titled && "its title is in the name", r.from.length > 0 && `by the numbers of ${listed(r.from)}`].filter(Boolean).join(", and ")})</span>{r.overview && <p className="muted">{r.overview}</p>}</li>))}</ul></>}</div>;
}

// Says when a season's files may be with the wrong episodes, and puts them right.
function OrderNotice({ show, season, reload, onOpen }: { show: string; season: Season; reload: () => Promise<unknown>; onOpen: (number: number) => void }) {
  const [asking, setAsking] = useState(false);
  const { wrong, doubt } = season.order!;
  return (
    <div className="search">
      {wrong.length > 0 && <div className="search-line below">
        <p className="problem">{wrong.length === 1 ? "1 episode seems to have" : `${wrong.length} episodes seem to have`} another episode's file, going by its name or by how other releases number this season.</p>
        <div className="buttons"><button disabled={season.working >= 0} onClick={() => setAsking(true)}>{season.working >= 0 ? "Working on it…" : "Fix the order"}</button></div>
      </div>}
      <Mixups {...{ show, season, reload, onOpen }} list={wrong} />
      {doubt.length > 0 && <p className="muted">{doubt.length === 1 ? "1 file was" : `${doubt.length} files were`} matched by number only, and releases number this season in different ways. Open one to play some of it and be sure it's the right episode.</p>}
      <Mixups {...{ show, season, reload, onOpen }} list={doubt} />
      {asking && <Confirm title="Fix the order of this season?" text="Cachearr will link each episode to the file that really holds it, going by titles in file names and by what other releases say. File names in your library stay the same, but they'll play a different file. If an episode has no right file here, Cachearr searches for one, which can add a release to your debrid account. Nothing is deleted from it. Watched marks in your media server stay with the episode, so check them afterward." action="Fix the order" plain onConfirm={async (anyway) => { await api("POST", `/api/shows/${show}/order`, { season: season.number, anyway }); await reload(); }} onClose={() => setAsking(false)} />}
    </div>
  );
}

// The episodes a warning is about. Each opens, and can be settled on the spot.
function Mixups({ show, season, list, reload, onOpen }: { show: string; season: Season; list: Mixup[]; reload: () => Promise<unknown>; onOpen: (number: number) => void }) {
  const [all, setAll] = useState(false);
  const [saving, setSaving] = useState(0);
  const act = useAction();
  if (!list.length) return null;
  const few = 5, shown = all || list.length <= few + 1 ? list : list.slice(0, few);
  return (
    <>
      <ul className="rows mixups">{shown.map((x) => (
        <li key={x.number}><span><button className="linklike" aria-haspopup="dialog" onClick={() => onOpen(x.number)}>{code({ season: season.number, number: x.number })}: {season.episodes.find((e) => e.number === x.number)?.title || `Episode ${x.number}`}</button>{x.is && <><br /><span className="muted">Its file looks like {x.is}.</span></>}</span>
          <button disabled={act.busy} onClick={() => { setSaving(x.number); void act.run(async () => { await confirmed(show, season.number, x.number); await reload(); }); }}>{act.busy && saving === x.number ? "Saving…" : "It's the right one"}</button></li>))}</ul>
      {shown.length < list.length && <div className="buttons"><button onClick={() => setAll(true)}>Show all {list.length}</button></div>}
      {act.error && <Problem>{act.error}</Problem>}
    </>
  );
}

function SeasonBlock({ start, ...shared }: Shared & { start: number }) { // start: the episode to open right away, 0 for only the season, or -1
  const { season, show, keep, manage, reload } = shared;
  const [open, setOpen] = useState(start >= 0);
  const [episode, setEpisode] = useState(Math.max(start, 0));
  const here = useRef<HTMLLIElement>(null);
  const [order, setOrder] = useOrder("episodes", "up");
  const act = useAction();
  const list = season.episodes, ready = list.filter((e) => e.status === "ready").length, missing = list.filter((e) => e.status === "missing").length, bad = list.filter((e) => e.copy?.health === "broken" || e.copy?.health === "wrong").length, odd = list.filter((e) => e.copy && !e.copy.health && (e.copy.doubt || manage && mixedUp(season).some((x) => x.number === e.number))).length;
  useEffect(() => { if (start < 0) return; history.replaceState(null, "", location.pathname); here.current?.scrollIntoView(); }, []); // so loading the page again doesn't open it again
  return (
    <li className="season" ref={here}>
      <h3><button aria-expanded={open} onClick={() => setOpen(!open)}><span>{seasonName(season.number)}</span>
        <span className={`status ${season.working >= 0 ? "accent" : bad ? "error" : missing || odd ? "warning" : ready === list.length ? "ok" : "unknown"}`}>{season.working >= 0 ? "Working on it" : `${ready} of ${list.length} ready${bad ? `, ${bad} broken` : ""}${odd ? `, ${odd} to check` : ""}${missing ? `, ${missing} missing` : ""}`}</span></button></h3>
      {open && <div className="season-body">
        <Search {...shared} number={0} searchedAt={season.searchedAt} label="Find missing episodes" note={season.note} canSearch={missing > 0} />
        {manage && season.order && <OrderNotice {...{ show, season, reload }} onOpen={setEpisode} />}
        <div className="season-bar">{manage && <Check label={season.number ? "Get every episode of this season" : "Get every special"} checked={list.every((e) => e.wanted)} onChange={(wanted) => act.run(async () => { await api("PUT", `/api/shows/${show}/wanted`, { season: season.number, wanted }); await reload(); })} />}
          {list.length > 1 && <Choice label="Sort" value={order} onChange={setOrder} options={orders} />}</div>
        {manage && keep > 0 && season.number > 0 && <p className="help">Only the {keep === 1 ? "latest episode is" : `latest ${keep} episodes are`} kept. To keep an older one as well, open it and choose to get it.</p>}
        {act.error && <Problem>{act.error}</Problem>}
        <ul className="episodes">{inOrder(list, order).map((e) => <EpisodeRow key={e.number} e={e} open={episode === e.number} setOpen={(o) => setEpisode(o ? e.number : 0)} {...shared} />)}</ul>
      </div>}
    </li>
  );
}

const kinds = [{ value: "standard", label: "Season and episode (S01E02)" }, { value: "daily", label: "Air date, for daily and news shows (2026-12-27)" }, { value: "anime", label: "Running number, as anime does (28)" }];

export function ShowFacts({ i }: { i: Info }) {
  const rows: [string, string | undefined | false][] = [["Created by", i.creators?.join(", ")], ["Network", i.networks?.join(", ")], ["First aired", i.first && date(i.first)], ["Show status", i.stage === "Returning Series" ? "Still running" : i.stage], ["Original language", i.language && tongue(i.language)]];
  return <dl className="facts">{rows.map(([k, v]) => v && <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>;
}

export function ShowPage({ id, me, go }: { id: string; me: User; go: (p: string) => void }) {
  const { data: s, error, reload } = useApi<Details>(`/api/shows/${id}`, "shows");
  const related = useApi<Found[]>(`/api/shows/${id}/related`, "none");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations");
  const [removing, setRemoving] = useState(false);
  const [history, setHistory] = useState(false);
  const [order, setOrder] = useOrder("seasons", "down");
  const [adding, setAdding] = useState<Info>();
  const [keep, setKeep] = useState<number>();
  const [trimming, setTrimming] = useState(0);
  const [first] = useState(() => new URLSearchParams(location.search).get("episode")?.split("x").map(Number) ?? [-1, 0]); // an episode the address names
  const act = useAction();
  const seen = new Set(useSeen()?.episodes[id]);
  useEffect(() => { if (s) document.title = `${s.info.title} · Cachearr`; }, [s?.info.title]);
  if (!s) return error ? <><Problem>{error}</Problem><button onClick={() => go("/shows")}>Back to TV Shows</button></> : null;
  const manage = can(me, "library.manage"), verb = manage ? "Add" : can(me, "requests.create") ? "Request" : "", i = s.info;
  const change = (body: Partial<Pick<Show, "profile" | "kind" | "follow" | "keep">>) => act.run(async () => { await api("PATCH", `/api/shows/${id}`, body); await reload(); });
  const real = s.seasons.filter((x) => x.number > 0), all = real.flatMap((x) => x.episodes);
  const now = Date.now() / 1000;
  const next = all.filter((e) => !e.copy && e.airAt > now).sort((a, b) => a.airAt - b.airAt)[0];
  const ready = all.filter((e) => e.status === "ready").length, missing = all.filter((e) => e.status === "missing").length;
  const facts = [i.year, plural(real.length, "season"), i.runtime && `${i.runtime} min`, i.genres?.join(", ")].filter(Boolean).join(" · ");
  const extra = keep && keep > 0 ? all.filter((e) => e.copy && !e.kept && e.airAt !== 0 && e.airAt <= now).length - keep : 0;
  return (
    <>
      {i.backdrop && <img className="backdrop" src={`/api/art/w1280/${i.backdrop}`} alt="" onError={(e) => { e.currentTarget.hidden = true; }} />}
      <div className="movie">
        <Poster info={i} size="w342" />
        <div>
          <Name info={i} />
          {i.tagline && <p className="tagline">{i.tagline}</p>}
          <p className="muted">{i.rating && <span className="rating" aria-label={`Rated ${i.rating}`}>{i.rating}</span>}{facts}</p>
          <Scores i={i} path={`/api/shows/${id}`} />
          <p aria-live="polite"><span className={`status ${all.some((e) => e.copy?.health === "broken" || e.copy?.health === "wrong") ? "error" : missing ? "warning" : ready ? "ok" : "unknown"}`}>{tally(s.seasons.flatMap((x) => x.episodes))}</span></p>
          {next && <p><strong>Next episode:</strong> {upcoming(next)}</p>}
          <p className="overview">{i.overview}</p>
          <ShowFacts i={i} />
          {manage && <div className="controls">
            <Quality value={s.profile} onChange={(profile) => change({ profile })} />
            <div><Choice label="How releases number episodes" value={s.kind} onChange={(kind) => change({ kind: kind as Show["kind"] })} options={kinds} /><p className="help">Change this only if searches find the wrong episodes.</p></div>
            <div className="checks"><Check label="Get new episodes as they air" checked={s.follow} onChange={(follow) => change({ follow })} />
              <Keep value={keep ?? s.keep} onChange={setKeep} error={act.fields.keep} /></div>
            {keep !== undefined && keep !== s.keep && <div className="buttons"><button disabled={act.busy} onClick={async () => { if (extra > 0) setTrimming(extra); else if (await change({ keep })) setKeep(undefined); }}>Save</button><button onClick={() => setKeep(undefined)}>Cancel</button></div>}
            {act.error && <Problem>{act.error}</Problem>}
          </div>}
          <SearchAll show={s} manage={manage} reload={reload}><button aria-haspopup="dialog" onClick={() => setHistory(true)}>History</button>{manage && <Retitle path={`/api/shows/${id}`} info={i} disabled={act.busy || s.searching} reload={reload} />}{manage && <button onClick={() => setRemoving(true)}>Remove</button>}</SearchAll>
          {manage && <Suspects show={id} list={s.suspects} reload={reload} />}
        </div>
      </div>
      <section><div className="season-bar"><h2>Seasons</h2>{s.seasons.length > 1 && <Choice label="Seasons Sort" value={order} onChange={setOrder} options={orders} />}</div>
        {s.seasons.length ? <ul className="seasons">{inOrder(s.seasons, order).map((x) => <SeasonBlock key={x.number} start={x.number === first[0] ? first[1] ?? 0 : -1} show={id} title={i.title} words={s.words} seasons={s.seasons} keep={s.keep} target={s.target} season={x} manage={manage} me={me} go={go} look={s.look} seen={seen} reload={reload} />)}</ul> : <p className="muted">{s.order} doesn't list any episodes yet. Cachearr checks twice a day.</p>}
        {s.apart && <p className="muted">This show is numbered like {s.order}, not like the rest of your library: {s.apart}</p>}
        <p className="help">Exact air times come from <a href="https://www.tvmaze.com" target="_blank" rel="noreferrer">TVmaze</a>.</p>
      </section>
      {!!i.cast?.length && <section><h2>Cast</h2><ul className="cast">{i.cast.map((p, n) => <li key={n}><Face photo={p.photo} /><span><strong>{p.name}</strong>{p.role && <span className="muted">{p.role}</span>}</span></li>)}</ul></section>}
      {!!related.data?.length && <section><h2>You Might Also Like</h2><Shelf kind="shows" titles={related.data} here={id} verb={verb} go={go} onAdd={setAdding} /></section>}
      {related.error && <p className="muted">Recommendations aren't available right now. {related.error}</p>}
      {!!i.keywords?.length && <section><h2>Keywords</h2><ul className="tags">{i.keywords.map((k) => <li key={k}>{k}</li>)}</ul></section>}
      {history && <Dialog read title={`History of ${i.title}`} onClose={() => setHistory(false)}><History show={id} me={me} go={go} /></Dialog>}
      {adding && (manage ? <AddShow pick={adding} profile={set.data?.profile ?? s.profile} go={go} onClose={() => { setAdding(undefined); void related.reload(); }} /> : <Ask kind="show" pick={adding} go={go} onClose={() => setAdding(undefined)} />)}
      {trimming > 0 && keep !== undefined && <Confirm title={`Keep only the latest ${plural(keep, "episode")}?`} text={`Cachearr will remove ${plural(trimming, "older episode")} of ${i.title} from your library now, and older ones from then on as new ones arrive, watched or not. Nothing is deleted from your debrid account.`} action={`Remove ${plural(trimming, "episode")}`}
        onConfirm={async () => { await api("PATCH", `/api/shows/${id}`, { keep }); setKeep(undefined); await reload(); }} onClose={() => setTrimming(0)} />}
      {removing && <Confirm title={`Remove ${i.title}?`} text="Cachearr will delete its links, details and artwork for every episode, and ask your media server to drop the show, which can take it a while. Nothing is deleted from your debrid account." action="Remove show"
        onConfirm={async () => { await api("DELETE", `/api/shows/${id}`); go("/shows"); }} onClose={() => setRemoving(false)} />}
    </>
  );
}
