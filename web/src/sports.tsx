import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, message, useApi, type LibrarySettings, type User } from "./api";
import { Confidence, Estimate } from "./confidence";
import { LeaguePage, Olympics } from "./sportleague";
import { EventPage, SportShow } from "./sportevent";
import { keepLibrary, lastLibrary, LibraryKinds } from "./library";
import { can, Quality, SetupNote } from "./movies";
import { has, keptStatus, withStatus } from "./filter";
import { useOrder } from "./shows";
import { aboutScores, bySport, clock, dayOf, gets, inDays, inSport, lengths, level, longDay, picked, shortDay, starts, stateOf, type League, type OfLeague, type Picked, type SportEvent, type Team } from "./sportwords";
import { Check, Choice, Dialog, follow, Input, Problem, Tabs, useAction } from "./ui";

const tabs = [{ path: "/sports", name: "Browse" }, { path: "/sports/events", name: "Upcoming" }, { path: "/sports/past", name: "Past" }, { path: "/sports/archives", name: "Archives" }, { path: "/sports/following", name: "Following" }, { path: "/sports/find", name: "Find Sports" }];
export const art = (kind: "poster" | "show" | "thumb" | "logo", id: string, more = "") => `/api/sports/art/${kind}/${encodeURIComponent(id)}${more}`;
export const leaguePath = (id: string) => (id.includes(":") ? "/sports/olympics" : `/sports/leagues/${id}`);
const start = (v: string | null, list: string[]) => (v && list.includes(v) ? v : list[0]!);

// A picture of an event, or its name where there's none.
export function Art({ src, title, wide }: { src: string; title: string; wide?: boolean }) {
  const [bad, setBad] = useState("");
  return bad !== src ? <img className={wide ? "sport-art" : "poster"} src={src} alt="" loading="lazy" onError={() => setBad(src)} /> : <span className={wide ? "sport-art blank" : "poster blank"} aria-hidden="true">{title}</span>;
}

// Everything under /sports. While they're off, nothing of it is there.
export function Sports({ path, visit, me, go }: { path: string; visit: number; me: User; go: (p: string) => void }) {
  const { data: set, error } = useApi<LibrarySettings>("/api/settings/library", "integrations");
  if (!set) return error ? <Problem>{error}</Problem> : null;
  if (!set.sportsOn) return <Off {...{ me, go }} />;
  const [, kind = "", id = ""] = /^\/sports\/(leagues|events)\/(.+)$/.exec(path) ?? [];
  if (kind === "leagues") return <LeaguePage key={id} id={decodeURIComponent(id)} me={me} go={go} />;
  if (kind === "events") return <EventPage key={id} id={decodeURIComponent(id)} me={me} go={go} />;
  if (path === "/sports/show") return <SportShow key={visit} me={me} go={go} />;
  if (path === "/sports/olympics") return <Olympics me={me} go={go} />;
  const manage = can(me, "library.manage"), now = tabs.find((t) => t.path === path)?.path ?? "/sports";
  return (
    <>
      <header className="head"><div><h1>Library</h1></div></header>
      <LibraryKinds now="/sports" sports go={go} />
      <Tabs label="Sports" tabs={manage ? tabs : tabs.slice(0, -1)} now={now} go={go} />
      {manage && set.missingSports && <SetupNote me={me} missing={set.missingSports} what="sports" go={go} />}
      {now === "/sports" && <Browse manage={manage} go={go} />}
      {(now === "/sports/events" || now === "/sports/past") && <Events key={`${now} ${visit}`} past={now === "/sports/past"} go={go} me={me} />}
      {now === "/sports/archives" && <Archives key={visit} go={go} me={me} />}
      {now === "/sports/following" && <Following manage={manage} go={go} />}
      {now === "/sports/find" && (manage ? <Find go={go} profile={set.profile} /> : <p>Only people who manage the library can follow sports.</p>)}
    </>
  );
}

// The menu opens the part of the library someone looked at last, which must not stay this one.
function Off({ me, go }: { me: User; go: (p: string) => void }) {
  const admin = can(me, "system.manage");
  useEffect(() => { if (lastLibrary() === "/sports") { keepLibrary("/library"); go("/library"); } }, []);
  return <div className="empty"><h1>Sports are off</h1><p>{admin ? "Turn them on in Settings, under Library." : "An admin can turn them on in Settings."}</p><button onClick={() => go(admin ? "/settings" : "/")}>{admin ? "Open Settings" : "Go home"}</button></div>;
}

export type Shelved = { kind: "show" | "event"; id: string; title: string; league: string; leagueId: string; sport: string; day: string; ready: number; looking: number; coming: number; added: number };
export const shelfPath = (x: Shelved) => (x.kind === "show" ? `/sports/show?title=${encodeURIComponent(x.title)}` : `/sports/events/${x.id}`);
export const counted = (x: Pick<Shelved, "ready" | "looking" | "coming">) => [x.ready && `${x.ready} ready`, x.looking && `${x.looking} missing`, x.coming && `${x.coming} coming`].filter(Boolean).join(", ") || "None ready";

export function SportCard({ x, mark, go }: { x: Shelved; mark?: string; go: (p: string) => void }) {
  const to = shelfPath(x);
  return (
    <li><a href={to} onClick={follow(to, go)}>
      <Art src={art(x.kind === "show" ? "show" : "poster", x.id)} title={x.title} /><strong>{x.title}</strong>
      <span className="muted">{x.kind === "show" ? x.league : new Date(x.day + "T00:00:00").toLocaleDateString(undefined, { month: "long", year: "numeric" })}{mark}</span>
      <span className="counts"><span className={`status ${x.looking ? "warning" : x.ready ? "ok" : "unknown"}`}>{x.kind === "event" ? (x.ready ? "Ready" : "Looking") : counted(x)}</span></span>
    </a></li>
  );
}

const states = ["ready", "missing"]; // what Status offers here, out of what it offers for movies and shows
function Browse({ manage, go }: { manage: boolean; go: (p: string) => void }) {
  const { data, error } = useApi<Shelved[]>("/api/sports/shelf", "sports");
  const [text, setText] = useState(""), [linked] = useState(() => start(new URLSearchParams(location.search).get("status"), ["", ...states])), [state, setState] = useState(() => { try { return linked || keptStatus(sessionStorage.getItem("browse"), states); } catch { return linked; } }), [sort, setSort] = useOrder("sort sports", "added"), [group, setGroup] = useOrder("group sports", "");
  // The sport stays until the browser tab is closed, also after opening a title. A link that names a status is about all of them.
  const [of, setOf] = useState<Picked>(() => { const all = { sport: "", league: "" }; try { return linked ? all : { ...all, ...JSON.parse(sessionStorage.getItem("sport") ?? "{}") }; } catch { return all; } });
  const choose = (s: string) => { setState(s); try { sessionStorage.setItem("browse", withStatus(sessionStorage.getItem("browse"), s)); } catch { /* storage may be off */ } };
  useEffect(() => { if (linked) { choose(linked); history.replaceState(null, "", location.pathname); } }, []);
  const pick = (p: Picked) => { setOf(p); try { sessionStorage.setItem("sport", JSON.stringify(p)); } catch { /* storage may be off */ } };
  if (!data) return error ? <Problem>{error}</Problem> : <p role="status"><span className="spinner" aria-hidden="true" />Getting your sports.</p>;
  if (!data.length) return <div className="empty"><h2>No events yet</h2><p>{manage ? "Follow a league, team or fighter, and its events appear here once Cachearr finds them." : "They'll appear here once someone follows a sport."}</p>{manage && <button className="primary" onClick={() => go("/sports/find")}>Find sports</button>}</div>;
  const only = picked(data, of);
  const list = data.filter((x) => has(`${x.title} ${x.league}`, text) && inSport(x, only) && (!state || (state === "ready" ? x.ready : x.looking) > 0))
    .sort((a, b) => (sort === "title" ? a.title.localeCompare(b.title, undefined, { numeric: true }) : sort === "day" ? b.day.localeCompare(a.day) : b.added - a.added) || b.day.localeCompare(a.day));
  const posters = (list: Shelved[]) => <ul className="posters">{list.map((x) => <SportCard key={x.kind + x.id} x={x} go={go} />)}</ul>;
  return (
    <>
      <section className="browse" aria-label="Search and filter sports">
        <div className="sport-bar">
          <Input label="Find a title" type="search" value={text} onChange={setText} />
          <Choice label="Status" value={state} onChange={choose} options={[{ value: "", label: "All" }, { value: "ready", label: "Ready" }, { value: "missing", label: "Missing" }]} />
          <SportPick list={data} now={only} onChange={pick} />
          <Choice label="Sort by" value={sort} onChange={setSort} options={[{ value: "added", label: "Recently added" }, { value: "day", label: "Newest first" }, { value: "title", label: "Title" }]} />
        </div>
        <div className="between"><p role="status" className="muted">{list.length ? `${list.length} ${list.length === 1 ? "title" : "titles"}` : "Nothing matches."}</p><Check label="Group by sport" checked={!!group} onChange={(on) => setGroup(on ? "yes" : "")} /></div>
      </section>
      {group ? bySport(list).map((g) => <section className="sport-group" key={g.leagueId}><h2>{g.league}{g.sport !== g.league && <span className="muted"> {g.sport}</span>}</h2>{posters(g.items)}</section>) : posters(list)}
    </>
  );
}

// One event in a list, with its picture, when it is and how it's doing.
// One that nobody asked for has no picture, as each would have to be downloaded first.
export function EventLine({ e, day, go, children }: { e: SportEvent; day?: ReactNode; go: (p: string) => void; children?: ReactNode }) {
  const to = `/sports/events/${e.id}`, [word, tone] = stateOf(e), skipped = e.status === "skipped";
  return <li><a href={to} className={skipped ? "plain" : undefined} onClick={follow(to, go)}>{!skipped && <Art wide src={art("thumb", e.id)} title={e.name} />}<span className="what"><strong>{e.name}</strong><span className="muted">{[day === true ? shortDay(dayOf(e)) : day, clock(e), e.league].filter(Boolean).join(" · ")}</span>{children && e.searchedAt > 0 && e.note && <span className="muted">{e.note}</span>}</span><span className={`status ${tone}`}>{word}</span></a>{children}</li>;
}

export const Segments = ({ label, value, onChange, options }: { label: string; value: string; onChange: (v: string) => void; options: { value: string; label: string }[] }) => (
  <div className="segments" role="radiogroup" aria-label={label}>{options.map((o) => <label key={o.value}><input type="radio" name={label} checked={o.value === value} onChange={() => onChange(o.value)} /><span>{o.label}</span></label>)}</div>
);

const pastViews = [{ value: "past", label: "All" }, { value: "looking", label: "Looking" }, { value: "ready", label: "Ready" }];

export type Listing = { events: SportEvent[]; leagues: OfLeague[]; years: string[]; more: boolean; total: number; reading: string[]; programs: ArchiveProgram[] };
type ArchiveProgram = { id: string; leagueId: string; name: string; events: number; all: number; ready: number; left: number; queued: number; ahead: boolean };

// Two lists: a sport, and one league of it or of any sport.
function SportPick({ list, now, onChange }: { list: OfLeague[]; now: Picked; onChange: (p: Picked) => void }) {
  const leagues = bySport(list).filter((g) => !now.sport || g.sport === now.sport);
  return (
    <>
      <Choice label="Sport" value={now.sport} onChange={(sport) => onChange(picked(list, { ...now, sport }))} options={[{ value: "", label: "All" }, ...[...new Set(list.map((x) => x.sport))].filter(Boolean).sort((a, b) => a.localeCompare(b)).map((s) => ({ value: s, label: s }))]} />
      <Choice label="League" value={now.league} onChange={(league) => onChange({ ...now, league })} options={[{ value: "", label: "All" }, ...leagues.map((g) => ({ value: g.leagueId, label: g.league }))]} />
    </>
  );
}

// What's coming up, or everything that's over, also what nobody asked for: any of it can be fetched on its own.
function Events({ past, go, me }: { past: boolean; go: (p: string) => void; me: User }) {
  const asked = new URLSearchParams(location.search), here = past ? "/sports/past" : "/sports/events";
  const [chosen, setView] = useState(() => start(asked.get("view"), ["past", "looking", "ready", "stopped"])), view = past ? chosen : "coming";
  const [of, setOf] = useState<Picked>({ sport: asked.get("sport") ?? "", league: asked.get("league") ?? "" });
  const [text, setText] = useState(""), [q, setQ] = useState(""), [pages, setPages] = useState(1);
  useEffect(() => { const t = setTimeout(() => { setQ(text.trim()); setPages(1); }, 250); return () => clearTimeout(t); }, [text]);
  const path = `/api/sports/events?${new URLSearchParams({ view, ...of, q })}`, { data, error } = useApi<Listing>(`${path}&pages=${pages}`, "sports");
  const act = useAction(), manage = can(me, "library.manage");
  const turn = (v: string, p: Picked) => { setView(v); setOf(p); setPages(1); history.replaceState(null, "", `${here}?${new URLSearchParams({ ...(past && v !== "past" && { view: v }), ...(p.sport && { sport: p.sport }), ...(p.league && { league: p.league }) })}`.replace(/\?$/, "")); };
  const get = (e: SportEvent) => act.run(() => api("POST", `/api/sports/events/${e.id}/search`, { hash: "" }));
  const none = text || of.sport || of.league ? "Nothing here matches." : { coming: "No events are scheduled for what you follow.", past: "Nothing you follow is over yet.", looking: "Nothing is being looked for.", ready: "No events are ready yet.", stopped: "Nothing was given up on." }[view];
  return (
    <>
      <div className="sport-bar">
        {past && <Segments label="Show" value={view} onChange={(v) => turn(v, of)} options={view === "stopped" ? [...pastViews, { value: "stopped", label: "No longer looking" }] : pastViews} />}
        <Input label="Find an event" type="search" value={text} onChange={setText} />
        {data && <SportPick list={data.leagues} now={picked(data.leagues, of)} onChange={(p) => turn(chosen, p)} />}
      </div>
      {past && view === "past" && manage && <p className="muted">Everything that's over in what you follow. Choose Get for any event you want, and Cachearr looks for that one only.</p>}
      {(error || act.error) && <Problem>{error || act.error}</Problem>}
      {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Getting the events.</p>}
      {data && !data.events.length && <p className="muted" role="status">{none}</p>}
      {data && inDays(data.events).map((d) => <section className="event-day" key={d.day}><h2>{longDay(d.day)}</h2><ul className="event-list">{d.events.map((e) => <EventLine key={e.id} e={e} go={go}>{past && manage && (e.status === "skipped" || e.status === "stopped") && <button aria-label={`Get ${e.name}`} disabled={act.busy} onClick={() => void get(e)}>{e.searchedAt > 0 ? "Try again" : "Get"}</button>}</EventLine>)}</ul></section>)}
      {data?.more && <button onClick={() => setPages(pages + 1)}>Show more</button>}
      <p className="muted after">Scores and winners are hidden unless an admin turns them on.{can(me, "system.manage") && <> You can change that in <a href="/settings/sports" onClick={follow("/settings/sports", go)}>Settings</a>.</>}</p>
    </>
  );
}

// Combat sports from more than five years ago. They have a list and a search of their own, and nothing in it is
// looked for before someone asks, for one event or for a whole program. What was found is in Browse with the rest.
function Archives({ go, me }: { go: (p: string) => void; me: User }) {
  const asked = new URLSearchParams(location.search);
  const [text, setText] = useState(asked.get("q") ?? ""), [q, setQ] = useState(text.trim()), [league, setLeague] = useState(asked.get("league") ?? ""), [program, setProgram] = useState(asked.get("program") ?? ""), [year, setYear] = useState(asked.get("year") ?? ""), [all, setAll] = useState(false), [order, setOrder] = useOrder("sort archives", "newest"), [pages, setPages] = useState(1);
  useEffect(() => { const t = setTimeout(() => { setQ(text.trim()); setPages(1); }, 250); return () => clearTimeout(t); }, [text]);
  const now = new URLSearchParams({ ...(q && { q }), ...(league && { league }), ...(league && program && { program }), ...(year && { year }) }).toString();
  useEffect(() => { const s = now && `?${now}`; history.replaceState(null, "", location.pathname + s); try { sessionStorage.setItem("archives", s); } catch { /* storage may be off */ } }, [now]); // so going back from an event finds the same search
  const { data, error } = useApi<Listing>(`/api/sports/events?${new URLSearchParams({ view: "archives", q, league, program: league && program, year, order, pages: String(pages) })}`, "sports");
  const act = useAction(), manage = can(me, "library.manage"), combat = data?.leagues.filter((l) => l.sport === "Combat") ?? [];
  if (data && !combat.length) return <div className="empty"><h2>No archives yet</h2><p>Follow a wrestling, boxing or MMA league, and everything it had more than five years ago is listed here.</p>{manage && <button className="primary" onClick={() => go("/sports/find")}>Find sports</button>}</div>;
  const again = (set: (v: string) => void) => (v: string) => { set(v); setPages(1); };
  const chosen = league ? data?.programs.find((p) => p.id === program) : undefined;
  const years = [...new Set([...(data?.years ?? []), ...(year ? [year] : [])])].sort().reverse();
  return (
    <>
      <div className="sport-bar tight">
        <Input label="Search the archives" type="search" value={text} onChange={setText} />
        <Choice label="League" value={league} onChange={(v) => { setProgram(""); again(setLeague)(v); }} options={[{ value: "", label: "All" }, ...bySport(combat).map((g) => ({ value: g.leagueId, label: g.league }))]} />
        {league && !!data && <Choice label="Program" value={program} onChange={again(setProgram)} options={[{ value: "", label: "All" }, ...data.programs.map((p) => ({ value: p.id, label: p.name })), ...(program && !chosen ? [{ value: program, label: "None that year" }] : [])]} />}
        <Choice label="Year" value={year} onChange={again(setYear)} options={[{ value: "", label: "Any" }, ...years.map((y) => ({ value: y, label: y }))]} />
        <Choice label="Sort by" value={order} onChange={again(setOrder)} options={[{ value: "newest", label: "Newest first" }, { value: "oldest", label: "Oldest first" }]} />
      </div>
      <p className="muted">Wrestling, boxing and MMA from more than five years ago.{manage && " Choose Get for one event, or choose a league and a program to get all of it."}</p>
      {chosen && <Whole p={chosen} year={year} manage={manage} busy={act.busy} onGet={() => setAll(true)} onStop={() => void act.run(() => api("DELETE", `/api/sports/programs/${chosen.id}/archives`))} />}
      {chosen && all && <GetAll p={chosen} year={year} onClose={() => setAll(false)} />}
      {!!data?.reading.length && <p role="status"><span className="spinner" aria-hidden="true" />Reading the older events of {data.reading.join(", ")}. This can take a few minutes.</p>}
      {(error || act.error) && <Problem>{error || act.error}</Problem>}
      {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Getting the events.</p>}
      {data && (data.total > 0 || !data.reading.length) && <p role="status" className="muted">{data.total ? `${data.total.toLocaleString()} ${data.total === 1 ? "event" : "events"}` : "Nothing here matches."}</p>}
      {data && <ul className="event-list">{data.events.map((e) => <EventLine key={e.id} e={e} day={day(e)} go={go}>{manage && (e.status === "skipped" || e.status === "stopped") && <button aria-label={`Get ${e.name}, ${day(e)}`} disabled={act.busy} onClick={() => void act.run(() => api("POST", `/api/sports/events/${e.id}/search`, { hash: "" }))}>{e.searchedAt > 0 ? "Try again" : "Get"}</button>}</EventLine>)}</ul>}
      {data?.more && <button className="after" onClick={() => setPages(pages + 1)}>Show more</button>}
    </>
  );
}
// The search someone came from.
export const lastArchive = () => { try { return sessionStorage.getItem("archives") ?? ""; } catch { return ""; } };
const span = (p: ArchiveProgram, year: string) => `${p.name}${year && ` from ${year}`}`;

// How far a whole program is, and what to do about the rest.
function Whole({ p, year, manage, busy, onGet, onStop }: { p: ArchiveProgram; year: string; manage: boolean; busy: boolean; onGet: () => void; onStop: () => void }) {
  return (
    <div className="between archive-program">
      <div><p><strong>{span(p, year)}:</strong> {p.ready.toLocaleString()} of {p.all.toLocaleString()} ready{p.queued > 0 && `, ${p.queued.toLocaleString()} still to look for`}.</p>
        <p className="muted">{p.all > p.events && `Counts the ${(p.all - p.events).toLocaleString()} from the last five years too. `}{p.ahead ? "Cachearr also looks for new ones as they happen." : "Cachearr doesn't look for new ones."}</p></div>
      {manage && <div className="buttons">{p.queued > 0 && <button disabled={busy} onClick={onStop}>Stop looking</button>}{(p.left > 0 || !p.ahead) && <button className="primary" aria-haspopup="dialog" disabled={busy} onClick={onGet}>Get all</button>}</div>}
    </div>
  );
}

const perHour = 120; // searches at most, so everything new still comes first
function GetAll({ p, year, onClose }: { p: ArchiveProgram; year: string; onClose: () => void }) {
  const [ahead, setAhead] = useState(true), act = useAction(), hours = Math.ceil(p.left / perHour);
  return (
    <Dialog title={`Get all of ${span(p, year)}?`} onClose={onClose}>
      <div className="stack">
        <p>{p.left > 0 ? <>Cachearr looks for {p.left === 1 ? "the one event" : `the ${p.left.toLocaleString()} events`} you don't have, once each. {hours > 1 ? `That takes about ${hours} hours.` : p.left > 10 && "That can take up to an hour."}</> : "You already have, or have asked for, everything that's over."}{p.ready > 0 && p.left > 0 && ` The ${p.ready.toLocaleString()} you have ${p.ready === 1 ? "stays as it is" : "stay as they are"}.`}</p>
        {p.ahead ? <p className="muted">New ones are looked for already, as they happen.</p> : <Check label="Also look for new ones as they happen" checked={ahead} onChange={setAhead} />}
        {(act.fields.year || act.error) && <Problem>{act.fields.year || act.error}</Problem>}
        <div className="buttons"><button className="primary" disabled={act.busy || (!p.left && !ahead)} onClick={() => void act.run(async () => { await api("POST", `/api/sports/programs/${p.id}/archives`, { year, ahead: ahead && !p.ahead }); onClose(); })}>Get all</button><button onClick={onClose}>Cancel</button></div>
      </div>
    </Dialog>
  );
}

const day = (e: SportEvent) => new Date(dayOf(e) + "T00:00:00").toLocaleDateString(undefined, { month: "short", day: "numeric", year: "numeric" });

function Following({ manage, go }: { manage: boolean; go: (p: string) => void }) {
  const { data, error } = useApi<League[]>("/api/sports", "sports");
  if (!data) return error ? <Problem>{error}</Problem> : null;
  if (!data.length) return <div className="empty"><h2>Nothing followed yet</h2><p>{manage ? "Choose a league, team or fighter, and Cachearr looks for its events." : "Leagues, teams and fighters appear here once someone follows them."}</p>{manage && <button className="primary" onClick={() => go("/sports/find")}>Find sports</button>}</div>;
  const row = (l: League) => {
    const to = leaguePath(l.id);
    return <tr key={l.id}><th scope="row"><a href={to} onClick={follow(to, go)}><strong>{l.olympic ? `Olympics: ${l.name}` : l.name}</strong></a><span className="muted">{gets(l)}</span>{l.note && <span className="problem">{l.note}</span>}</th>
      <td data-name="Next">{l.next ? `${shortDay(dayOf(l.next))}: ${l.next.name}` : l.readAt ? "No date yet" : "Reading its schedule"}</td><td data-name="Ready">{l.ready.toLocaleString()}</td><td data-name="Confidence"><Confidence id={l.id} low={l.low} high={l.high} /></td></tr>;
  };
  return (
    <>
      <section>
        <div className="between"><p className="muted">The leagues, teams and fighters Cachearr looks for.</p>{manage && <button onClick={() => go("/sports/find")}>Find sports</button>}</div>
        <div className="scroll"><table className="sport-table"><thead><tr><th scope="col" style={{ width: "38%" }}>Name</th><th scope="col" style={{ width: "28%" }}>Next</th><th scope="col" style={{ width: "10%" }}>Ready</th><th scope="col" style={{ width: "24%" }}>Confidence</th></tr></thead><tbody>{data.map(row)}</tbody></table></div>
      </section>
      <section><h2>What Confidence Means</h2><p className="overview">{aboutScores} Choose any score to see how it got there.</p></section>
    </>
  );
}

type Found = { kind: "league" | "team" | "fighter" | "olympics"; id: string; name: string; sport: string; country: string; score: number; following: boolean };
const kindName = { league: "League", team: "Team", fighter: "Fighter", olympics: "League" };
const least: Record<string, number> = { "": -1, low: 1, medium: 4, high: 8 };

function Find({ profile, go }: { profile: string; go: (p: string) => void }) {
  const [text, setText] = useState(""), [q, setQ] = useState(""), [kind, setKind] = useState(""), [from, setFrom] = useState("");
  const [pick, setPick] = useState<Found>(), [note, setNote] = useState<{ name: string; id: string }>();
  const [most, setMost] = useState(50);
  useEffect(() => { const t = setTimeout(() => { setQ(text.trim()); setMost(50); }, 350); return () => clearTimeout(t); }, [text]);
  const { data, error } = useApi<Found[]>(q ? `/api/sports/find?q=${encodeURIComponent(q)}` : "", "sports");
  const list = !q ? undefined : data?.filter((f) => (!kind || (f.kind === "olympics" ? "league" : f.kind) === kind) && (!from || f.score >= least[from]!));
  return (
    <>
      <div className="sport-bar">
        <Input label="Search for a league, team or fighter" type="search" value={text} onChange={setText} help="For a fighter, enter their full name." />
        <Choice label="Show" value={kind} onChange={setKind} options={[{ value: "", label: "Everything" }, { value: "league", label: "Leagues" }, { value: "team", label: "Teams" }, { value: "fighter", label: "Fighters" }]} />
        <Choice label="Confidence" value={from} onChange={setFrom} options={[{ value: "", label: "Any" }, { value: "low", label: "Low or better" }, { value: "medium", label: "Medium or better" }, { value: "high", label: "High only" }]} />
      </div>
      <div role="status">{note && <p><strong className="status ok">Following {note.name}.</strong> Cachearr is reading the schedule now. <a href={leaguePath(note.id)} onClick={follow(leaguePath(note.id), go)}>Choose what to grab</a></p>}{q && !data && !error && <p><span className="spinner" aria-hidden="true" />Searching.</p>}</div>
      {q && error && <Problem>{error}</Problem>}
      {list && !list.length && <p className="muted">Nothing found. Check the spelling{from && ", or choose Any under Confidence"}.</p>}
      <ul className="rows found-sports">{list?.slice(0, most).map((f) => (
        <li key={f.kind + f.id + f.name}><span className="what"><strong>{f.name}</strong><span className="muted">{[kindName[f.kind], f.sport !== f.name && f.sport, f.country].filter(Boolean).join(" · ")}</span></span>
          <span>{f.kind === "olympics" ? <span className="muted">By sport</span> : <Estimate name={f.name} score={f.score} />}</span>
          <span>{f.kind === "olympics" ? <button onClick={() => go("/sports/olympics")}>Open</button> : f.following ? (f.kind === "league" ? <button onClick={() => go(leaguePath(f.id))}>Following</button> : <span className="status ok">Following</span>) : <button aria-label={`Follow ${f.name}`} aria-haspopup="dialog" onClick={() => setPick(f)}>Follow</button>}</span></li>
      ))}</ul>
      {list && list.length > most && <button onClick={() => setMost(most + 100)}>Show more</button>}
      <p className="help after">Schedules come from <a href="https://sportarr.net" target="_blank" rel="noreferrer">Sportarr</a>, with data from <a href="https://www.thesportsdb.com" target="_blank" rel="noreferrer">TheSportsDB</a>. Pictures are downloaded only for what you follow.</p>
      {pick && <Follow f={pick} usual={profile} onDone={(id) => { setNote({ name: pick.name, id }); setPick(undefined); }} onClose={() => setPick(undefined)} />}
    </>
  );
}

function Follow({ f, usual, onDone, onClose }: { f: Found; usual: string; onDone: (league: string) => void; onClose: () => void }) {
  const choices = useApi<{ teams: Team[]; leagues: Found[]; begin: string; length: string }>(`/api/sports/choices?kind=${f.kind}&id=${encodeURIComponent(f.id)}`);
  const [every, setEvery] = useState(false), [mine, setMine] = useState<Team[]>([]), [text, setText] = useState("");
  const [league, setLeague] = useState(""), [playoffs, setPlayoffs] = useState(true);
  const [o, setO] = useState({ begin: "future", profile: usual, length: "full", highlights: false });
  const act = useAction(), d = choices.data;
  useEffect(() => { if (d) setO((x) => ({ ...x, begin: d.begin, length: d.length })); }, [d]);
  const teams = d?.teams ?? [], games = f.kind === "league" && teams.length > 1;
  const at = league || d?.leagues[0]?.id || "", score = f.kind === "league" ? f.score : d?.leagues.find((l) => l.id === at)?.score ?? -1;
  const send = () => act.run(async () => {
    const one: Team = { id: f.id, name: f.name, kind: f.kind === "fighter" ? "fighter" : "team" };
    const l = await api<League>("POST", "/api/sports/follow", { id: f.kind === "league" ? f.id : at, teams: f.kind === "league" ? (every ? [] : mine) : [one], onlyTeams: f.kind !== "league", every: games && every, playoffs: games && playoffs, ...o });
    onDone(l.id);
  });
  return (
    <Dialog wide title={`Follow ${f.name}`} onClose={onClose}>
      {!d && !choices.error && <p role="status"><span className="spinner" aria-hidden="true" />Getting the choices.</p>}
      {choices.error && <Problem>{choices.error}</Problem>}
      {d && <form onSubmit={(e) => { e.preventDefault(); void send(); }}><div className="stack">
        {games && <>
          <Segments label="Games to get" value={every ? "every" : "some"} onChange={(v) => setEvery(v === "every")} options={[{ value: "some", label: "Teams I choose" }, { value: "every", label: "Every game" }]} />
          {every ? <p className="status warning">That can be thousands of games a season. Following a few teams is enough for most people.</p> : <>
            {teams.length > 12 && <Input label="Find a team" type="search" value={text} onChange={setText} />}
            <div className="team-list" role="group" aria-label="Teams">{teams.filter((t) => has(t.name, text)).map((t) => <Check key={t.id} label={t.name} checked={mine.some((m) => m.id === t.id)} onChange={(on) => setMine(on ? [...mine, t] : mine.filter((m) => m.id !== t.id))} />)}</div>
            <p className="muted" role="status">{mine.length ? `Chosen: ${mine.map((m) => m.name).join(", ")}` : "No team chosen yet."}</p></>}
          <Check label="Get every playoff game, whoever plays" checked={playoffs} onChange={setPlayoffs} />
        </>}
        {f.kind === "league" && !games && <p>Cachearr sorts these events into groups, and starts with the ones most people want. You can change them afterwards under What to Grab.</p>}
        {f.kind === "team" && <p>Cachearr gets this team's games, not the whole league. When both broadcasts are out there, this team's own is preferred.</p>}
        {f.kind === "fighter" && <div className="doubt"><p><strong>This won't catch every fight.</strong> Schedules don't list the full card, so Cachearr finds a fighter only when their name is in the event's title.</p></div>}
        {f.kind !== "league" && (d.leagues.length ? <Choice label="In" value={at} onChange={setLeague} options={d.leagues.map((l) => ({ value: l.id, label: l.name }))} help={f.kind === "team" && d.leagues.length > 1 ? "Leagues and cups are followed one at a time." : undefined} /> : <Problem>Cachearr doesn't know which league this team plays in.</Problem>)}
        {score >= 0 && score < 4 && <p className="status warning">Confidence is {level(score)}: cached files are rare here.</p>}
        <div className="two-columns">
          <Choice label="Start with" value={o.begin} onChange={(begin) => setO({ ...o, begin })} options={starts} error={act.fields.begin} />
          <Quality value={o.profile} onChange={(profile) => setO({ ...o, profile })} error={act.fields.profile} />
          <Choice label="Length" value={o.length} onChange={(length) => setO({ ...o, length })} options={lengths} error={act.fields.length} />
        </div>
        <div><Check label="Also highlights" checked={o.highlights} onChange={(highlights) => setO({ ...o, highlights })} /><p className="help">Short versions, kept beside the full event. They never replace it.</p></div>
      </div>
      {act.fields.teams && <Problem>{act.fields.teams}</Problem>}{act.error && <Problem>{act.error}</Problem>}
      <div className="buttons"><button type="submit" className="primary" disabled={act.busy || (f.kind !== "league" && !at)}>{act.busy ? "Following…" : "Follow"}</button><button type="button" onClick={onClose}>Cancel</button></div></form>}
    </Dialog>
  );
}

// A picture from the person's computer, sent as it is.
export function PictureButton({ id, own, label, onDone }: { id: string; own: boolean; label: string; onDone: () => void }): ReactNode {
  const [state, setState] = useState<{ busy?: boolean; error?: string }>({});
  const send = async (f?: File) => {
    setState({ busy: true });
    try {
      const r = await fetch(`/api/sports/art/${encodeURIComponent(id)}`, { method: "PUT", headers: { "Content-Type": "application/octet-stream" }, body: f ?? "" });
      if (!r.ok) throw new Error((await r.json().catch(() => null))?.error ?? "The picture wasn't saved.");
      setState({}); onDone();
    } catch (e) { setState({ error: message(e) }); }
  };
  const file = useRef<HTMLInputElement>(null);
  return <><button type="button" disabled={state.busy} onClick={() => file.current?.click()}>{state.busy ? "Saving…" : own ? `Change the ${label}` : `Add a ${label}`}</button>
    <input ref={file} type="file" accept="image/jpeg,image/png" hidden onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) void send(f); }} />
    {own && <button type="button" disabled={state.busy} onClick={() => void send()}>Remove the {label}</button>}{state.error && <Problem>{state.error}</Problem>}</>;
}
