import { brightness } from "./words";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { api, useApi, type Activity, type LibrarySettings, type Point, type Profile, type User } from "./api";
import { SeenMark, useSeen } from "./seen";
import { Check, Choice, Confirm, Dialog, Input, moment, Problem, useAction } from "./ui";
import { Browse } from "./browse";
import { anyRelease, pick, providers, type Entry } from "./filter";
import { type Backup, BackupList, FileState, Fix, type Coming, type Look, Looking, NextLook, OnItsWay, backupsFound } from "./health";
import { Preview } from "./preview";
import { CheckFolder } from "./folder";
import { Interactive } from "./find";
import { Retitle } from "./retitle";
import { useRefresh } from "./refresh";
import { Log } from "./log";
import { Ask } from "./requests";

export type Info = { tmdbId: number; title: string; listedTitle?: string; originalTitle?: string; aliases?: string[]; year: number; overview?: string; runtime?: number; genres?: string[]; poster?: string; backdrop?: string; logo?: string; cinema?: string; language?: string;
  tagline?: string; rating?: string; score?: number; votes?: number; stage?: string; budget?: number; directors?: string[]; writers?: string[]; producers?: string[]; keywords?: string[];
  cast?: { name: string; role?: string; photo?: string }[]; collection?: { id: number; name: string } };
type Found = Info & { id?: string };
type Related = { collection: string; parts: Found[]; recommended: Found[] };
type Movie = { id: string; createdAt: number; file?: Entry["file"] | null; addedBy?: string; status: "waiting" | "wanted" | "working" | "available" | "skipped"; note: string; profile: string; misses: number; searchedAt: number; nextAt: number; info: Info };
export type Result = { hash: string; title: string; indexer: string; size: number; score: number; points: Point[]; service: string; reason: string; untried?: string };
export type Copied = { service: string; title: string; hash: string; size: number; score: number; points: Point[]; manual: boolean; linkedAt: number; health: "" | "suspect" | "broken" | "wrong"; trouble: string; readAt: number; files?: number; doubt?: string; file?: string; readings?: Reading[] };
export type Reading = { from: string[]; titled: boolean; season: number; number: number; title: string; overview: string };
type Details = Movie & { coming: Coming; copy: null | Copied; target: number; better: boolean; backups: Backup[]; look: Look; results: Result[]; history: Activity[] };

const states: Record<Movie["status"], [string, string]> = { available: ["Ready to watch", "ok"], working: ["Working on it", "accent"], wanted: ["Looking", "warning"], waiting: ["Not released yet", "unknown"], skipped: ["Not wanted", "unknown"] };
const State = ({ s, broken }: { s: Movie["status"]; broken?: boolean }) => { const [label, tone] = broken && s === "available" ? ["Broken file", "error"] : states[s]; return <span className={`status ${tone}`}>{label}</span>; };
export const gb = (n: number) => (n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : n ? `${Math.max(1, Math.round(n / 1e6))} MB` : "Size not stated");
export const can = (me: User, p: string) => !!me.permissions?.includes(p);

export function Poster({ info, size }: { info: { title: string; poster?: string }; size: "w185" | "w342" }) {
  const [bad, setBad] = useState(false);
  return info.poster && !bad ? <img className="poster" src={`/api/art/${size}/${info.poster}`} alt="" loading="lazy" onError={() => setBad(true)} /> : <span className="poster blank" aria-hidden="true">{info.title}</span>;
}

// The title of a page, as its own artwork if there is any.
export function Name({ info }: { info: { title: string; listedTitle?: string; logo?: string } }) {
  const [bad, setBad] = useState("");
  const [tone, setTone] = useState("");
  // The artwork has TMDB's title, so it can't stand for one a person chose.
  if (!info.logo || info.listedTitle || bad === info.logo) return <h1>{info.title}</h1>;
  // Some logos are nearly white or nearly black, and need a backing in one of the two modes.
  const look = (img: HTMLImageElement) => {
    const c = document.createElement("canvas"), g = c.getContext("2d");
    c.width = 100; c.height = 40;
    if (!g) return;
    g.drawImage(img, 0, 0, c.width, c.height);
    setTone(brightness(g.getImageData(0, 0, c.width, c.height).data));
  };
  return <h1><img key={info.logo} className={`title-logo ${tone}`} src={`/api/art/w500/${info.logo}`} alt={info.title} onLoad={(e) => look(e.currentTarget)} onError={() => setBad(info.logo!)} /></h1>;
}

export function Movies({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error } = useApi<Movie[]>("/api/movies", "movies");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations");
  const [adding, setAdding] = useState(() => new URLSearchParams(location.search).get("add") ?? undefined); // what to search for, "" to start with nothing
  useEffect(() => { if (adding) history.replaceState(null, "", location.pathname); }, []);
  const [shown, setShown] = useState<string[]>();
  const manage = can(me, "library.manage"), seen = new Set(useSeen()?.movies);
  const entries = useMemo(() => data?.map((m): Entry => ({ id: m.id, title: m.info.title, names: [m.info.originalTitle ?? "", ...(m.info.aliases ?? []), m.info.collection?.name ?? "", ...(m.info.directors ?? []), ...(m.info.cast ?? []).map((p) => p.name)], year: m.info.year, minutes: m.info.runtime ?? 0,
    genres: m.info.genres ?? [], rating: m.info.rating ?? "", votes: m.info.score ?? 0, status: m.status === "available" ? "ready" : m.status === "waiting" ? "unreleased" : m.status === "skipped" ? "unwanted" : "missing", file: m.file ?? undefined, broken: m.file?.broken, better: m.file?.better, added: m.createdAt, addedBy: m.addedBy ?? "" })) ?? [], [data]);
  const byId = new Map(data?.map((m) => [m.id, m]));
  const ask = !manage && can(me, "requests.create");
  const add = <button className="primary" disabled={!set.data || set.data.missing.includes("TMDB")} onClick={() => setAdding("")}>{ask ? "Request a movie" : "Add movie"}</button>;
  return (
    <>
      <header className="head"><div><h1>Movies</h1></div>{(manage || ask) && !!data?.length && add}</header>
      {error && <Problem>{error}</Problem>}
      {manage && set.data?.missing && <SetupNote me={me} missing={set.data.missing} go={go} />}
      {data?.length === 0 && <div className="empty"><h2>No movies yet</h2><p>{manage ? "Add one, and Cachearr will find the best copy that's already cached." : "They'll appear here once they've been added."}</p>{(manage || ask) && add}</div>}
      {entries.length > 0 && <Browse what="movies" entries={entries} onShown={setShown} manage={manage} verb={ask ? "request" : "add"} find={(manage || ask) && set.data && !set.data.missing.includes("TMDB") ? setAdding : undefined} />}
      <ul className="posters">
        {shown?.flatMap((id) => byId.get(id) ?? []).map((m) => (
          <li key={m.id}><a href={`/movies/${m.id}`} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey || e.button) return; e.preventDefault(); go(`/movies/${m.id}`); }}>
            <Poster info={m.info} size="w342" />{seen.has(m.id) && <SeenMark />}<strong>{m.info.title}</strong><span className="muted">{m.info.year || "Year unknown"}</span><span className="poster-state"><State s={m.status} broken={m.file?.broken} />{m.status === "working" && m.note && <span className="muted">{m.note}</span>}</span>
          </a></li>
        ))}
      </ul>
      {adding !== undefined && (ask ? <Ask kind="movie" find={adding} go={go} onClose={() => setAdding(undefined)} /> : <AddMovie profile={set.data?.profile ?? "best4k"} find={adding} go={go} onClose={() => setAdding(undefined)} />)}
    </>
  );
}

// The page where something that's still missing can be added.
export const servicePage = (missing: string) => missing.includes("Settings") ? "/settings" : missing.includes("TMDB") ? "/settings/services/metadata" : missing.includes("indexer") ? "/settings/services/indexers" : missing.includes("mount") ? "/settings/services/mounts" : "/settings/services";

export function SetupNote({ me, missing, what = "movies", go }: { me: User; missing: string; what?: string; go: (p: string) => void }) {
  const page = servicePage(missing), name = page === "/settings" ? "Open Settings" : "Open Services";
  const allowed = can(me, page === "/settings" ? "system.manage" : "integrations.manage");
  return <section className="setup"><h2>One more step before Cachearr can find {what}</h2><p>{allowed ? missing : "An admin still needs to finish setting up Cachearr."}</p>{allowed && <button onClick={() => go(page)}>{name}</button>}</section>;
}

const Quality = ({ value, onChange, error }: { value: string; onChange: (v: string) => void; error?: string }) => {
  const { data } = useApi<Profile[]>("/api/profiles", "profiles");
  return <div><Choice label="Quality" value={value} onChange={onChange} error={error} options={data?.map((p) => ({ value: p.id, label: p.name })) ?? [{ value, label: "" }]} /><p className="help">{data?.find((p) => p.id === value)?.description}</p></div>;
};
export { Quality };

// Adds everything still missing from a collection, one at a time.
function AddAll({ name, movies, profile: start, onClose }: { name: string; movies: Info[]; profile: string; onClose: () => void }) {
  const [profile, setProfile] = useState(start);
  const [done, setDone] = useState(0);
  const act = useAction();
  return (
    <Dialog title={`Complete ${name}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => {
        for (let n = done; n < movies.length; n++) { await api("POST", "/api/movies", { tmdbId: movies[n]!.tmdbId, profile }); setDone(n + 1); }
        onClose();
      })}>
        <p>Cachearr will add {movies.length === 1 ? "this movie" : `these ${movies.length} movies`}:</p>
        <ul className="plain">{movies.map((m) => <li key={m.tmdbId}>{m.title} {m.year ? `(${m.year})` : "(no date yet)"}</li>)}</ul>
        <Quality value={profile} onChange={setProfile} error={act.fields.profile} />
        <div role="status">{act.busy && `Added ${done} of ${movies.length}`}</div>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{movies.length === 1 ? "Add movie" : `Add ${movies.length} movies`}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

export type ScoresOf = { imdb: number; votes: number; critics: number | null } | null;
type Rated = { score?: number; votes?: number };

// What people think of a title: TMDB's own score, and those of other sites if OMDb is connected.
export function Scores({ i, path, known }: { i: Rated; path?: string; known?: ScoresOf }) {
  const own = useApi<{ scores: ScoresOf }>(path ? `${path}/scores` : "", "integrations"), more = known ?? own.data?.scores;
  const votes = (n: number) => `${n.toLocaleString()} ${n === 1 ? "vote" : "votes"}`;
  if (!i.votes && !more) return null;
  return (
    <p className="ratings">
      {!!i.votes && <span><strong>{Math.round((i.score ?? 0) * 10)}%</strong> <span className="muted">user score from {votes(i.votes)}{more && " on TMDB"}</span></span>}
      {!!more?.imdb && <span><strong>{more.imdb.toFixed(1)}</strong> <span className="muted">of 10 on IMDb{more.votes > 0 && ` from ${votes(more.votes)}`}</span></span>}
      {more?.critics != null && <span><strong>{more.critics}%</strong> <span className="muted">of critics on Rotten Tomatoes</span></span>}
    </p>
  );
}

type Peek = Info & { first?: string; networks?: string[]; creators?: string[] };

// Everything about a title that isn't in the library, without adding it.
export function AboutTitle({ kind, title, verb, button, go, onAdd, onClose }: { button?: ReactNode; kind: "movies" | "shows"; title: Found; verb: "Add" | "Request" | ""; go: (p: string) => void; onAdd: (m: Info) => void; onClose: () => void }) {
  const { data, error } = useApi<{ id: string; info: Peek; scores: ScoresOf }>(`/api/describe/${kind}/${title.tmdbId}`, "none");
  const i = data?.info, id = data?.id || title.id;
  const facts = i && [i.year || "No date yet", i.runtime && (i.runtime < 60 ? `${i.runtime} min` : `${Math.floor(i.runtime / 60)} hr ${i.runtime % 60} min`), i.genres?.join(", ")].filter(Boolean).join(" · ");
  return (
    <Dialog read title={title.title} onClose={onClose}>
      {error ? <Problem>{error}</Problem> : !i ? <p role="status"><span className="spinner" aria-hidden="true" />Getting the details.</p> : <div className="about">
        <Poster info={i} size="w342" />
        <div>
          {i.tagline && <p className="tagline">{i.tagline}</p>}
          <p className="muted">{i.rating && <span className="rating" aria-label={`Rated ${i.rating}`}>{i.rating}</span>}{facts}</p>
          <Scores i={i} known={data.scores} />
          <p className="overview">{i.overview || "TMDB has no description of it."}</p>
          <dl className="facts">{([["Director", i.directors?.join(", ")], ["Created by", i.creators?.join(", ")], ["Network", i.networks?.join(", ")], ["Release date", i.cinema && date(i.cinema)], ["First aired", i.first && date(i.first)], ["Cast", i.cast?.slice(0, 6).map((p) => p.name).join(", ")]] as const).map(([k, v]) => v && <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>
        </div>
      </div>}
      <div className="buttons">{id ? <button className="primary" onClick={() => go(`/${kind}/${id}`)}>Open</button> : button ?? (verb && <button className="primary" onClick={() => { onClose(); onAdd(i ?? title); }}>{verb === "Add" ? `Add ${kind === "movies" ? "movie" : "show"}` : "Request it"}</button>)}<button onClick={onClose}>Close</button></div>
    </Dialog>
  );
}

// Titles that go with the one on screen. The poster and title show more about one, and the button adds it.
export function Shelf({ kind, titles, here, verb, go, onAdd }: { kind: "movies" | "shows"; titles: Found[]; here: string; verb: "Add" | "Request" | ""; go: (p: string) => void; onAdd: (m: Info) => void }) {
  const [look, setLook] = useState<Found>();
  return (
    <>
      <ul className="shelf">{titles.map((m) => (
        <li key={m.tmdbId}>
          {m.id === here ? <><Poster info={m} size="w185" /><strong>{m.title}</strong></> : <button className="shelf-title" aria-haspopup={m.id ? undefined : "dialog"} aria-label={m.id ? `Open ${m.title}` : `About ${m.title}`} onClick={() => (m.id ? go(`/${kind}/${m.id}`) : setLook(m))}><Poster info={m} size="w185" /><strong>{m.title}</strong></button>}
          <span className="muted">{m.year || "No date yet"}</span>
          {m.id === here ? <span className="muted">This {kind === "movies" ? "movie" : "show"}</span> : m.id ? <button aria-label={`Open the page of ${m.title}`} onClick={() => go(`/${kind}/${m.id}`)}>Open</button> : verb && <button aria-label={`${verb} ${m.title}`} onClick={() => onAdd(m)}>{verb}</button>}
        </li>
      ))}</ul>
      {look && <AboutTitle {...{ kind, verb, go, onAdd }} title={look} onClose={() => setLook(undefined)} />}
    </>
  );
}

const money = new Intl.NumberFormat(undefined, { style: "currency", currency: "USD", maximumFractionDigits: 0 });
export const date = (d: string) => new Date(d + "T00:00:00").toLocaleDateString(undefined, { dateStyle: "long" });
export const tongue = (code: string) => { try { return new Intl.DisplayNames(undefined, { type: "language" }).of(code) ?? code; } catch { return code; } };

export function Facts({ i }: { i: Info }) {
  const rows: [string, string | undefined | false][] = [
    ["Director", i.directors?.join(", ")], ["Screenplay", i.writers?.join(", ")], ["Producer", i.producers?.join(", ")],
    ["Release date", i.cinema && date(i.cinema)], ["Movie status", i.stage], ["Original language", i.language && tongue(i.language)], ["Budget", !!i.budget && money.format(i.budget)],
  ];
  return <dl className="facts">{rows.map(([k, v]) => v && <div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>;
}

export function Face({ photo }: { photo?: string }) {
  const [bad, setBad] = useState(false);
  return photo && !bad ? <img src={`/api/art/w185/${photo}`} alt="" loading="lazy" onError={() => setBad(true)} /> : <span className="face" aria-hidden="true" />;
}

// What was just added, shown under the search for the next title.
export function Added({ list, path, go }: { list: Found[]; path: string; go: (p: string) => void }) {
  return (
    <div role="status">{list.length > 0 && <ul className="rows added">{list.map((m) => (
      <li key={m.tmdbId}><span><strong className="status ok">Added</strong> {m.title} {m.year ? `(${m.year})` : ""}</span><button type="button" aria-label={`Open ${m.title}`} onClick={() => go(`${path}/${m.id}`)}>Open</button></li>
    ))}</ul>}</div>
  );
}

// After a title is added, the search comes back for the next one. With once, its page opens instead.
export function AddMovie({ profile: start, pick, find = "", once, go, onClose }: { profile: string; pick?: Info; find?: string; once?: boolean; go: (p: string) => void; onClose: () => void }) {
  const [q, setQ] = useState(find);
  const [found, setFound] = useState<(Info & { id?: string })[]>();
  const [picked, setPicked] = useState(pick);
  const [added, setAdded] = useState<Found[]>([]);
  const [profile, setProfile] = useState(start);
  const [now, setNow] = useState(true);
  const act = useAction();
  const look = async () => { if (q.trim()) setFound(await api("GET", `/api/lookup/movies?q=${encodeURIComponent(q.trim())}`)); };
  useEffect(() => { if (find) void act.run(look); }, []);
  if (picked)
    return (
      <Dialog key="pick" title={`Add ${picked.title}?`} onClose={onClose}>
        <form onSubmit={act.submit(async () => { const m = await api<Movie>("POST", "/api/movies", { tmdbId: picked.tmdbId, profile, later: !now }); if (pick) return onClose(); if (once) return go(`/movies/${m.id}`); setAdded([{ ...picked, id: m.id }, ...added]); setQ(""); setFound(undefined); setPicked(undefined); })}>
          <div className="picked"><Poster info={picked} size="w185" /><div><strong>{picked.title} {picked.year ? `(${picked.year})` : ""}</strong><p className="muted">{picked.overview}</p></div></div>
          <Quality value={profile} onChange={setProfile} error={act.fields.profile} />
          <div><Check label="Get this movie" checked={now} onChange={setNow} />{!now && <p className="help">It's only added. Nothing is searched or downloaded until you pick a release with Interactive search, or tick this on its page.</p>}</div>
          {act.error && <Problem>{act.error}</Problem>}
          <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Adding…" : "Add movie"}</button><button type="button" onClick={() => (pick ? onClose() : setPicked(undefined))}>{pick ? "Cancel" : "Back"}</button></div>
        </form>
      </Dialog>
    );
  return (
    <Dialog key="find" title="Add a Movie" onClose={onClose}>
      <form onSubmit={act.submit(look)}>
        <Input label="Title" value={q} onChange={setQ} help="Add the year to narrow it down." autoFocus />
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Searching…" : "Search"}</button><button type="button" onClick={onClose}>{added.length ? "Done" : "Cancel"}</button></div>
      </form>
      {!found && <Added list={added} path="/movies" go={go} />}
      <div aria-live="polite">{found?.length === 0 && <p className="after">No movies found. Check the spelling.</p>}</div>
      {!!found?.length && <ul className="found">{found.map((m) => (
        <li key={m.tmdbId}><button onClick={() => (m.id ? go(`/movies/${m.id}`) : setPicked(m))}><Poster info={m} size="w185" /><span><strong>{m.title}</strong><span className="muted">{m.year || "Year unknown"}{m.id && ", already in your library"}</span></span></button></li>
      ))}</ul>}
      <p className="help after">This product uses the TMDB API but is not endorsed or certified by TMDB.</p>
    </Dialog>
  );
}

const minus = (n: number) => String(n).replace("-", "\u2212"); // a true minus sign, which screen readers say

const group = "Release group";

// Laid out like a nutrition label. The release group only counts if the profile prefers some.
export function Points({ points, score }: { points: Point[]; score: number }) {
  const ruled = points.some((p) => p.label === group);
  return (
    <div className="score-label"><table className="points"><caption>Score Facts</caption><tbody>
      {points.map((p, n) => <tr key={n}><th scope="row">{p.label}</th><td>{p.value}</td><td className={p.got < 0 ? "problem" : undefined}>{p.got < 0 ? minus(p.got) : `${p.got} of ${p.max}`}</td></tr>)}
      {!ruled && <tr><th scope="row">{group}</th><td>None preferred</td><td>N/A</td></tr>}
    </tbody><tfoot>
      <tr><th scope="row" colSpan={2}>Total</th><td>{score < 0 ? <span className="problem">{minus(score)}</span> : <>{score} <small>of {points.reduce((n, p) => n + p.max, 0)}</small></>}</td></tr>
    </tfoot></table></div>
  );
}

// What a search found, best first, with a search and filters. Rejected releases stay hidden until asked for.
export function Releases<R extends Result & { covers?: string }>({ results, using, partly, manage, busy, pending, onUse }: { results: R[]; using?: string; partly?: Map<string, number>; manage: boolean; busy: boolean; pending?: string; onUse: (r: R) => void }) {
  const [f, setF] = useState(anyRelease);
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const shown = pick(results, f), from = providers(results);
  return (
    <div className="found-releases">
      <div className="release-bar">
        <Input label="Search these results" type="search" most={250} value={f.text} onChange={set("text")} />
        <Choice label="Provider" value={f.provider} onChange={set("provider")} options={[{ value: "", label: "All providers" }, ...from.map((x) => ({ value: x, label: x }))]} />
        <Choice label="Show" value={f.state} onChange={set("state")} options={[{ value: "good", label: "Suitable" }, { value: "cached", label: "Cached" }, { value: "untried", label: "Not tried yet" }, { value: "uncached", label: "Not cached" }, { value: "rejected", label: "Turned down" }, { value: "all", label: "Everything" }]} />
        <Choice label="Quality" value={f.quality} onChange={set("quality")} options={[{ value: "", label: "Any quality" }, { value: "4k", label: "4K" }, { value: "1080p", label: "1080p" }, { value: "720p", label: "720p" }, { value: "other", label: "Other" }]} />
      </div>
      <p role="status" className="muted">{shown.length ? `${shown.length} of ${results.length} ${results.length === 1 ? "release" : "releases"}` : f === anyRelease ? `Nothing suitable among the ${results.length} releases found.` : "No releases match."}</p>
      {shown.length > 0 && <ul className="releases">{shown.map((r, n) => (
        <li key={r.hash + n} className={!r.reason && !r.service && !r.untried ? "uncached" : undefined}>
          <div><p className="release">{r.title}</p>{r.covers && <p className="muted">{r.covers}{!!partly?.get(r.hash) && <>, <strong className="status ok">in use for {partly.get(r.hash)}</strong></>}</p>}<p className={r.reason || (!r.service && !r.untried) ? "problem" : "muted"}>{r.reason || (r.service ? `${r.score} points, ${gb(r.size)}, cached on ${r.service}` : r.untried && !r.hash ? `${r.score} points, ${gb(r.size)}, a Usenet post that wasn't tried yet` : r.untried ? `${r.score} points, ${gb(r.size)}, not tried on ${r.untried} yet` : <><strong>Not cached</strong>, {minus(r.score)} points, {gb(r.size)}</>)}</p>
            {!r.reason && r.points.length > 0 && <details><summary>Why this score</summary><Points points={r.points} score={r.score} /></details>}</div>
          {using && r.hash === using ? <span className="status ok">In use</span> : pending && r.hash === pending ? <span className="muted"><span className="spinner" aria-hidden="true" />Getting it ready…</span> : manage && r.hash && (r.service || r.untried) && <button disabled={busy} aria-label={`${r.service ? "Use" : "Try"} ${r.title}`} onClick={() => onUse(r)}>{r.service ? "Use this" : "Try this"}</button>}
        </li>
      ))}</ul>}
    </div>
  );
}

export function MoviePage({ id, me, go }: { id: string; me: User; go: (p: string) => void }) {
  const { data: m, error, reload } = useApi<Details>(`/api/movies/${id}`, "movies");
  const [removing, setRemoving] = useState(false);
  const [open, setOpen] = useState<"results" | "history" | "fix" | "preview">();
  const [use, setUse] = useState<Result>();
  const [adding, setAdding] = useState<Info>();
  const [completing, setCompleting] = useState(false);
  const related = useApi<Related>(`/api/movies/${id}/related`, "movies");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations");
  const act = useAction();
  const meta = useRefresh(`/api/movies/${id}`, reload);
  const watched = useSeen()?.movies.includes(id);
  // The search asked for on this page, so its outcome can be shown beside the button.
  const [asked, setAsked] = useState<{ before?: Details; hash: string; sent: boolean; fix?: boolean }>();
  const search = async (hash = "", anyway = false) => {
    const mine = { before: m, hash, sent: false };
    setAsked(mine);
    try { await api("POST", `/api/movies/${id}/search`, hash ? { hash, anyway } : {}); } catch (e) { setAsked(undefined); throw e; }
    await reload();
    setAsked({ ...mine, sent: true });
  };
  const fix = async (wrong: boolean) => {
    const mine = { before: m, hash: "", sent: false, fix: true };
    setAsked(mine);
    try { await api("POST", `/api/movies/${id}/fix`, { wrong }); } catch (e) { setAsked(undefined); throw e; }
    await reload();
    setAsked({ ...mine, sent: true });
  };
  useEffect(() => { if (m) document.title = `${m.info.title} · Cachearr`; }, [m?.info.title]);
  if (!m) return error ? <><Problem>{error}</Problem><button onClick={() => go("/movies")}>Back to movies</button></> : null;
  const manage = can(me, "library.manage");
  const good = m.results.filter((r) => !r.reason);
  const working = m.status === "working", finished = !!asked?.sent && m !== asked.before && !working, starting = !!asked && !finished && !working;
  const total = m.results.length, cached = good.filter((r) => r.service).length;
  const found = total ? `Found ${total >= 100 ? "at least 100" : total} ${total === 1 ? "release" : "releases"}, ${cached} cached and suitable.` : "Found no releases.";
  const i = m.info, more = related.data, lacking = more?.parts.filter((x) => !x.id) ?? [];
  const facts = [m.info.year, m.info.runtime && (m.info.runtime < 60 ? `${m.info.runtime} min` : `${Math.floor(m.info.runtime / 60)} hr ${m.info.runtime % 60} min`), m.info.genres?.join(", ")].filter(Boolean).join(" · ");
  const progress = starting || working ? <p><span className="spinner" aria-hidden="true" />{(working && m.note) || "Starting the search."}</p>
    : finished ? (m.searchedAt !== asked.before?.searchedAt ? <p><strong className="status ok">Search finished.</strong> {found} {m.note || (m.copy ? "The chosen release is linked." : "")}{backupsFound(m.look)}</p> : <p className={asked.fix ? undefined : "problem"}>{m.note || (asked.fix ? "The file works." : "The search didn't finish.")}{backupsFound(m.look)}</p>)
    : m.searchedAt > 0 && <p className="muted">Last searched {moment(m.searchedAt)}. {found}</p>;
  const others = ( // for those who manage the library
    <>
      {total > 0 && <button aria-haspopup="dialog" onClick={() => setOpen("results")}>Search results</button>}
      <button aria-haspopup="dialog" onClick={() => setOpen("history")}>History</button>
      {m.copy && <button aria-haspopup="dialog" onClick={() => setOpen("preview")}>Preview</button>}
      {m.copy && <button aria-haspopup="dialog" disabled={act.busy || starting || working} onClick={() => setOpen("fix")}>Fix</button>}
      <Retitle path={`/api/movies/${id}`} info={i} disabled={act.busy || starting || working} reload={reload} />
      <button onClick={() => setRemoving(true)}>Remove</button>
    </>
  );
  return (
    <>
      {i.backdrop && <img className="backdrop" src={`/api/art/w1280/${i.backdrop}`} alt="" onError={(e) => { e.currentTarget.hidden = true; }} />}
      <div className="movie">
        <Poster info={m.info} size="w342" />
        <div>
          <Name info={i} />
          {i.tagline && <p className="tagline">{i.tagline}</p>}
          <p className="muted">{i.rating && <span className="rating" aria-label={`Rated ${i.rating}`}>{i.rating}</span>}{facts}{watched && " · Watched"}</p>
          <Scores i={i} path={`/api/movies/${id}`} />
          <div aria-live="polite"><State s={m.status} broken={m.copy?.health === "broken" || m.copy?.health === "wrong"} />{m.coming && !working && !starting ? <p><OnItsWay coming={m.coming} manage={manage} /></p> : m.note && !(manage && (starting || working || finished)) && <p>{m.note}</p>}{m.status === "wanted" && !starting && <NextLook at={m.nextAt} what={m.coming ? "check" : "search"} soon="within a minute" />}</div>
          <p className="overview">{m.info.overview}</p>
          <Facts i={i} />
          {manage && <div className="controls">
            <Quality value={m.profile} onChange={(profile) => act.run(async () => { await api("PATCH", `/api/movies/${id}`, { profile }); await reload(); })} />
            {!m.copy && <Check label="Get this movie" checked={m.status !== "skipped"} disabled={act.busy || starting || working} onChange={(wanted) => act.run(async () => { await api("PUT", `/api/movies/${id}/wanted`, { wanted }); await reload(); })} />}
            <div className="buttons"><button disabled={act.busy || meta.busy || starting || working || !!m.coming} onClick={() => act.run(() => search())}>{starting || working ? "Searching…" : "Search now"}</button>{meta.button(act.busy || starting || working)}<CheckFolder kind="movies" id={id} title={i.title} disabled={act.busy || starting || working} reload={reload} /><Interactive kind="movies" id={id} title={i.title} words={[i.title, i.year].filter(Boolean).join(" ")} reload={reload} />{others}</div>
            <div role="status" className="progress">{meta.note}{progress}{!starting && !working && (!finished || m.look?.working) && <Looking look={m.look} />}</div>
            {(act.error || meta.error) && <Problem>{act.error || meta.error}</Problem>}
          </div>}
        </div>
      </div>
      {!!i.cast?.length && <section><h2>Cast</h2><ul className="cast">{i.cast.map((p, n) => <li key={n}><Face photo={p.photo} /><span><strong>{p.name}</strong>{p.role && <span className="muted">{p.role}</span>}</span></li>)}</ul></section>}
      {more?.collection && <section><h2>{more.collection}</h2><p className="muted">{lacking.length ? `You have ${more.parts.length - lacking.length} of ${more.parts.length}.` : `You have all ${more.parts.length}.`}</p>
        <Shelf kind="movies" titles={more.parts} here={id} verb={manage ? "Add" : can(me, "requests.create") ? "Request" : ""} go={go} onAdd={setAdding} />
        {manage && lacking.length > 1 && <button onClick={() => setCompleting(true)}>Add the {lacking.length} missing</button>}</section>}
      {manage && m.copy && <section><h2>Current File</h2><p className="release">{m.copy.title}</p><p className="muted">{gb(m.copy.size)} on {m.copy.service}, linked {moment(m.copy.linkedAt)}{m.copy.manual ? ", chosen by hand" : ", the best match when it was linked"}</p><FileState copy={m.copy} /><BackupList backups={m.backups} /><Points points={m.copy.points} score={m.copy.score} />{m.better && <p className="muted">Good enough is {m.target} points, so a better release may replace this one.</p>}</section>}
      {!!more?.recommended.length && <section><h2>You Might Also Like</h2><Shelf kind="movies" titles={more.recommended} here={id} verb={manage ? "Add" : can(me, "requests.create") ? "Request" : ""} go={go} onAdd={setAdding} /></section>}
      {related.error && <p className="muted">Collections and recommendations aren't available right now. {related.error}</p>}
      {!!i.keywords?.length && <section><h2>Keywords</h2><ul className="tags">{i.keywords.map((k) => <li key={k}>{k}</li>)}</ul></section>}
      {open === "results" && <Dialog read title={`Search Results for ${i.title}`} onClose={() => setOpen(undefined)}>
        <div role="status" className="progress">{progress}</div>
        <Releases results={m.results} using={m.copy?.hash} manage={manage} busy={act.busy || starting || working} pending={starting || working ? asked?.hash : undefined} onUse={setUse} />
      </Dialog>}
      {open === "preview" && <Preview what={i.title} path={`/api/movies/${id}`} busy={act.busy || starting || working} onWrong={() => fix(true)} onClose={() => setOpen(undefined)} />}
      {open === "fix" && <Fix what={i.title} onFix={fix} onClose={() => setOpen(undefined)} />}
      {open === "history" && <Dialog read title={`History of ${i.title}`} onClose={() => setOpen(undefined)}><Log entries={m.history} me={me} go={go} /></Dialog>}
      {adding && (manage ? <AddMovie pick={adding} profile={set.data?.profile ?? m.profile} go={go} onClose={() => { setAdding(undefined); void related.reload(); }} /> : <Ask kind="movie" pick={adding} go={go} onClose={() => setAdding(undefined)} />)}
      {completing && <AddAll name={more!.collection} movies={lacking} profile={set.data?.profile ?? m.profile} onClose={() => { setCompleting(false); void related.reload(); }} />}
      {use && <Confirm title={use.service ? "Use this release?" : "Try this release?"} text={`${use.service ? "" : `Cachearr will add it to ${use.untried} to find out whether it's cached. `}${use.title}${use.reason ? `. Cachearr turned it down: ${use.reason}` : "."} The current file stays until the new one has been read successfully.`} action={use.service ? "Use this release" : "Try this release"} plain
        onConfirm={(anyway) => search(use.hash, anyway)} onClose={() => setUse(undefined)} />}
      {removing && <Confirm title={`Remove ${m.info.title}?`} text="Cachearr will delete its link, details and artwork, and ask your media server to drop the movie, which can take it a while. Nothing is deleted from your debrid account." action="Remove movie"
        onConfirm={async () => { await api("DELETE", `/api/movies/${id}`); go("/movies"); }} onClose={() => setRemoving(false)} />}
    </>
  );
}
