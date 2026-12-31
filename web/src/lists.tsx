import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, ApiError, message, useApi, type LibrarySettings, type User } from "./api";
import { AboutTitle, AddMovie, can, Poster, Quality, SetupNote, type Info } from "./movies";
import { Approve, ApproveAll, Ask, Withdraw, type Kind, type RequestPage } from "./requests";
import { AddShow, allAmounts, amounts, useOrder } from "./shows";
import { deed, deeds, everyTitle, festival, lacking, sift, standing, type Category, type Rights, type Title } from "./titles";
import { Check, Choice, Dialog, follow, Input, moment, Problem, Tabs, useAction } from "./ui";
import { listed } from "./words";

type Toggle = { id: string; name: string; options: { value: string; name: string }[] };
type List = { id: string; kind: Kind | ""; name: string; toggles: Toggle[] };
type MyList = List & { on: boolean; choice: Record<string, string>; own?: boolean; by?: string };
type Overview = Rights & { lists: MyList[]; ready: boolean; titles: boolean; linked: boolean; trouble?: string };
type Titles = { items: Title[]; at: number; trouble?: string };
type Collection = { id: string; name: string; poster: string; total: number; have: number };
type Opened = Collection & Rights & { items: Title[]; trouble?: string };
type Go = { me: User; go: (p: string) => void };

const kindName = (k: Kind | "") => (k === "movie" ? "Movies" : k === "show" ? "TV Shows" : "");
const tabs = [{ path: "/lists", name: "Lists" }, { path: "/lists/collections", name: "Collections" }, { path: "/lists/awards", name: "Awards" }];

export function Lists({ path, me, go }: Go & { path: string }) {
  const [kind, setKind] = useOrder("lists-kind", "");
  const [, , part = "", a = "", b = ""] = path.split("/");
  const own = !["collections", "awards"].includes(part); // the Lists tab, with all of them or the one that's picked
  if (part === "collections" && a) return <OneCollection key={a} id={a} me={me} go={go} />;
  return (
    <>
      <header className="head"><div><h1>Lists</h1></div>{own && <a href="/profile/lists" onClick={follow("/profile/lists", go)}>Choose your lists</a>}</header>
      <div className="lists-tabs">
        <Tabs label="Lists" tabs={tabs} now={own ? "/lists" : `/lists/${part}`} go={go} />
        {own && <div className="segments" role="radiogroup" aria-label="Show">{(["", "movie", "show"] as const).map((k) => <label key={k}><input type="radio" name="kinds" checked={kind === k} onChange={() => setKind(k)} /><span>{kindName(k) || "All"}</span></label>)}</div>}
      </div>
      {own ? <Mine id={part} kind={kind as Kind | ""} me={me} go={go} /> : part === "collections" ? <Collections go={go} /> : <Awards award={a} year={Number(b)} me={me} go={go} />}
    </>
  );
}

// Titles with their buttons, in one row to scroll through or as a whole page of them.
function Cards({ titles, notes, row, label, rights, me, go, onChange }: Go & { titles: Title[]; notes?: string[]; row?: boolean; label: string; rights: Rights; onChange: () => void }) {
  const set = useApi<LibrarySettings>(can(me, "library.manage") ? "/api/settings/library" : "", "integrations");
  const [open, setOpen] = useState<{ what: "look" | "add" | "request" | "remove" | "approve"; t: Title; info?: Info }>();
  const act = (t: Title, info?: Info) => { const d = deed(t, rights); if (d === "open") go(`/${t.kind}s/${t.id}`); else if (d) setOpen({ what: d, t, info }); };
  const button = (t: Title, big?: boolean) => {
    const d = deed(t, rights), wait = d === "request" && rights.until > 0;
    return d && <button className={big ? "primary" : undefined} disabled={wait} aria-label={`${deeds[d]}: ${t.title}`} onClick={() => act(t, open?.info)}>{deeds[d]}</button>;
  };
  const close = () => { setOpen(undefined); onChange(); };
  const t = open?.t, asked = t && { id: t.request?.id ?? "", kind: t.kind, title: t.title, year: t.year, get: t.request?.get ?? "" };
  const pick = t && (open.info ?? { tmdbId: t.tmdbId, title: t.title, year: t.year, poster: t.poster });
  return (
    <>
      <ul className={row ? "titles strip" : "titles"} aria-label={label} tabIndex={row ? 0 : undefined}>{titles.map((t, n) => {
        const s = standing(t);
        return (
          <li key={`${n} ${t.kind} ${t.tmdbId}`} className={t.won ? "won" : undefined}>
            {t.tmdbId ? <button className="title" aria-label={`${t.id ? "Open" : "About"} ${t.title}`} onClick={() => (t.id ? go(`/${t.kind}s/${t.id}`) : setOpen({ what: "look", t }))}><Poster info={t} size="w342" /><strong>{t.title}</strong></button> : <div className="title"><Poster info={t} size="w342" /><strong>{t.title}</strong></div>}
            {notes?.[n] && <span className="prize">{notes[n]}</span>}
            {t.who && <span>{t.who}</span>}
            <span className="muted">{t.year || (t.tmdbId ? "No date yet" : "Not on TMDB")}</span>
            {s && <span className={`status ${s[1]}`}>{s[0]}</span>}
            {button(t)}
          </li>
        );
      })}</ul>
      {t && pick && asked && <>
        {open.what === "look" && <AboutTitle kind={`${t.kind}s`} title={{ ...pick, id: t.id }} verb="" button={button(t, true)} go={go} onAdd={() => {}} onClose={() => setOpen(undefined)} />}
        {open.what === "add" && (t.kind === "movie" ? <AddMovie profile={set.data?.profile ?? "best4k"} pick={pick} go={go} onClose={close} /> : <AddShow profile={set.data?.profile ?? "best4k"} pick={pick} go={go} onClose={close} />)}
        {open.what === "request" && <Ask kind={t.kind} pick={pick} go={go} onClose={close} />}
        {open.what === "remove" && <Withdraw r={asked} onClose={close} />}
        {open.what === "approve" && <Approve r={asked} onClose={close} />}
      </>}
    </>
  );
}

// Why the Request buttons don't work right now.
const Wait = ({ rights }: { rights: Rights }) => (rights.may === "request" && rights.until > 0 ? <p role="status" className="muted">You've used all your requests for this week. You can request again {moment(rights.until)}.</p> : null);

const Loading = ({ children }: { children: ReactNode }) => <p role="status"><span className="spinner" aria-hidden="true" />{children}</p>;

// The lists a person has on: every one in a row of its own, or the one that's picked as a whole page.
function Mine({ id, kind, me, go }: Go & { id: string; kind: Kind | "" }) {
  const { data, error, reload } = useApi<Overview>("/api/lists", "lists requests integrations");
  const fits = (l: MyList) => !kind || !l.kind || l.kind === kind;
  const one = data?.lists.find((l) => l.id === id), gone = !!one && !fits(one);
  useEffect(() => { if (gone) go("/lists"); }, [gone]);
  if (error) return <Problem>{error}</Problem>;
  if (!data) return <Loading>Getting your lists.</Loading>;
  const on = data.lists.filter((l) => l.on), shown = on.filter(fits);
  const admin = can(me, "integrations.manage"), more = { rights: data, me, go, onChange: () => void reload() };
  const choices = one && !shown.includes(one) ? [one, ...shown] : shown;
  const pick = <select className="pick" aria-label="Choose a list" value={one?.id ?? ""} onChange={(e) => go(e.target.value ? `/lists/${e.target.value}` : "/lists")}>
    <option value="">Show All</option>{choices.map((l) => <option key={l.id} value={l.id}>{l.name}{l.kind && ` (${kindName(l.kind)})`}</option>)}
  </select>;
  if (id && !one) return <div className="empty"><h2>List not found</h2><p>An admin may have turned it off.</p><button onClick={() => go("/lists")}>Show all lists</button></div>;
  return (
    <>
      {!data.ready && <section className="setup"><h2>Charts come from MDBList</h2><p>{admin ? "Connect it with a free key, and this page shows what's popular, streaming and coming. Collections and awards work without it." : "An admin can connect it. Collections and awards work without it."}</p>{admin && <button onClick={() => go("/settings/services/metadata")}>Open Services</button>}</section>}
      {!data.titles && <SetupNote me={me} missing="Add TMDB under Services. Titles, posters and collections come from it." what="titles and posters" go={go} />}
      <Wait rights={data} />
      {data.trouble && <Problem>Your own lists: {data.trouble}</Problem>}
      {one ? !gone && <Whole key={one.id} list={one} pick={pick} {...more} /> : <>
        {data.lists.length > 0 && !shown.length && <div className="empty"><h2>{on.length ? `No lists of ${kindName(kind)}` : "All your lists are turned off"}</h2><p>Turn them on under Lists in My Profile.</p></div>}
        {shown.map((l, n) => <Row key={l.id} list={l} pick={n ? undefined : pick} {...more} />)}
      </>}
    </>
  );
}

// The options of a list, as its own site has them. The last choice stays for the next visit.
function Toggles({ list, onChange }: { list: MyList; onChange: () => Promise<unknown> }) {
  const [choice, setChoice] = useState(list.choice);
  const act = useAction();
  if (!list.toggles.length) return null;
  const pick = (id: string, value: string) => {
    const next = { ...choice, [id]: value }, before = choice;
    setChoice(next);
    void act.run(async () => { await api("PUT", `/api/me/lists/${list.id}`, { choice: next }); await onChange(); }).then((ok) => { if (!ok) setChoice(before); });
  };
  return (
    <div className="toggles">
      {list.toggles.map((t) => (t.options.length <= 3
        ? <div key={t.id} className="segments" role="radiogroup" aria-label={`${t.name} of ${list.name}, ${kindName(list.kind)}`}>{t.options.map((o) => <label key={o.value}><input type="radio" name={`${list.id} ${t.id}`} checked={choice[t.id] === o.value} disabled={act.busy} onChange={() => pick(t.id, o.value)} /><span>{o.name}</span></label>)}</div>
        : <Choice key={t.id} label={t.name} value={choice[t.id] ?? ""} onChange={(v) => pick(t.id, v)} options={t.options.map((o) => ({ value: o.value, label: o.name }))} />))}
      <span role="status">{act.busy && <><span className="spinner" aria-hidden="true" /><span className="hidden">Changing the list.</span></>}</span>
      {act.error && <Problem>{act.error}</Problem>}
    </div>
  );
}

const Heading = ({ l }: { l: MyList }) => <>{l.name}{l.kind && <span className="muted"> {kindName(l.kind)}</span>}{l.own && <span className="muted"> {l.by ? `by ${l.by}` : "Your own"}</span>}</>;

// One list on the page. It's only read once it's nearly on screen.
function Row({ list, pick, rights, me, go, onChange }: Go & { list: MyList; pick?: ReactNode; rights: Rights; onChange: () => void }) {
  const [near, setNear] = useState(false);
  const at = useRef<HTMLElement>(null);
  useEffect(() => {
    const o = new IntersectionObserver((e) => { if (e.some((x) => x.isIntersecting)) { setNear(true); o.disconnect(); } }, { rootMargin: "400px" });
    o.observe(at.current!);
    return () => o.disconnect();
  }, []);
  const { data, error, reload } = useApi<Titles>(near ? `/api/lists/${list.id}` : "", "lists requests");
  return (
    <section ref={at} className="list">
      <div className="list-head"><h2><a href={`/lists/${list.id}`} onClick={follow(`/lists/${list.id}`, go)}><Heading l={list} /></a></h2><div className="list-side">{!!data && data.items.length > 20 && <a href={`/lists/${list.id}`} aria-label={`See all ${data.items.length} of ${list.name}, ${kindName(list.kind)}`} onClick={follow(`/lists/${list.id}`, go)}>See all {data.items.length}</a>}{pick}</div></div>
      <Toggles list={list} onChange={reload} />
      {error && <Problem>{error}</Problem>}
      {data?.trouble && <Trouble t={data} />}
      {!data && !error && <Loading>Getting the list.</Loading>}
      {data && (data.items.length ? <Cards row titles={data.items.slice(0, 20)} label={`${list.name} ${kindName(list.kind)}`} rights={rights} me={me} go={go} onChange={() => { void reload(); onChange(); }} /> : !data.trouble && <p className="muted">This list is empty right now.</p>)}
    </section>
  );
}

const Trouble = ({ t }: { t: Titles }) => <Problem>{t.trouble}{t.at > 0 && ` This is the list from ${moment(t.at)}.`}</Problem>;
const Back = ({ to, name, go }: { to: string; name: string; go: (p: string) => void }) => <p><a href={to} onClick={follow(to, go)}>Back to {name}</a></p>;

// One list, with as many of its titles in a row as fit.
function Whole({ list, pick, rights, me, go, onChange }: Go & { list: MyList; pick: ReactNode; rights: Rights; onChange: () => void }) {
  const { data, error, reload } = useApi<Titles>(`/api/lists/${list.id}`, "lists requests");
  const [f, setF] = useState(everyTitle);
  const [open, setOpen] = useState(false);
  const used = [f.genre, f.from || f.to, f.absent].filter(Boolean).length;
  const titles = data?.items ?? [], shown = sift(titles, f), change = (x: Partial<typeof f>) => setF({ ...f, ...x });
  const genres = [...new Set(titles.flatMap((t) => t.genres ?? []))].sort();
  return (
    <section className="list">
      <div className="list-head"><h2><Heading l={list} /></h2><div className="list-side">{pick}</div></div>
      <Toggles list={list} onChange={reload} />
      {error && <Problem>{error}</Problem>}
      {data?.trouble && <Trouble t={data} />}
      {!data && !error && <Loading>Getting the list.</Loading>}
      {titles.length > 0 && <section className="browse" aria-label="Filter this list">
        <div className="list-find"><Input label="Search this list" type="search" value={f.text} onChange={(text) => change({ text })} /><button aria-expanded={open} onClick={() => setOpen(!open)}>Filters{used ? ` (${used})` : ""}</button></div>
        {open && <div className="browse-more">
          {genres.length > 1 && <Choice label="Genre" value={f.genre} onChange={(genre) => change({ genre })} options={[{ value: "", label: "All" }, ...genres.map((g) => ({ value: g, label: g }))]} />}
          <Input label="From year" type="number" value={f.from} onChange={(from) => change({ from })} />
          <Input label="To year" type="number" value={f.to} onChange={(to) => change({ to })} />
          <Check label="Only what isn't in the library" checked={f.absent} onChange={(absent) => change({ absent })} />
        </div>}
        <div className="browse-count"><p role="status" className="muted">{shown.length === titles.length ? `${titles.length} titles` : `${shown.length} of ${titles.length} titles`}</p>{shown.length !== titles.length && <button onClick={() => setF(everyTitle)}>Clear filters</button>}</div>
      </section>}
      {data && !titles.length && !data.trouble && <p className="muted">This list is empty right now.</p>}
      <Cards titles={shown} label={list.name} rights={rights} me={me} go={go} onChange={() => { void reload(); onChange(); }} />
    </section>
  );
}

const have = (c: Collection) => (c.total ? `You have ${c.have} of ${c.total}` : "");

function Collections({ go }: { go: (p: string) => void }) {
  const [text, setText] = useState(""), [q, setQ] = useState("");
  const [show, setShow] = useState(""), [most, setMost] = useState(60);
  useEffect(() => { const t = setTimeout(() => { setQ(text.trim()); setMost(60); }, 350); return () => clearTimeout(t); }, [text]);
  const { data, error } = useApi<Collection[]>(`/api/collections?q=${encodeURIComponent(q)}`, "lists");
  const list = (data ?? []).filter((c) => !show || (show === "part" ? c.have > 0 && c.have < c.total : c.total > 0 && c.have === c.total));
  const waiting = text.trim() !== q;
  return (
    <>
      <section className="browse" aria-label="Find a collection"><div className="filters">
        <Input label="Search every collection" type="search" value={text} onChange={setText} help="Also finds ones that aren't shown below." />
        <Choice label="Show" value={show} onChange={(v) => { setShow(v); setMost(60); }} options={[{ value: "", label: "All" }, { value: "part", label: "Missing something" }, { value: "all", label: "Complete" }]} />
      </div></section>
      {error && <Problem>{error}</Problem>}
      {(!data && !error) || waiting ? <Loading>{q || waiting ? "Searching." : "Getting the collections."}</Loading> : data && !list.length && <div className="empty"><h2>{q || show ? "No collections match" : "No collections yet"}</h2><p>{q ? "Check the spelling, or search for one of its movies' names." : show ? "Choose All to see the others." : "Cachearr looks for them once an hour. You can search for one now."}</p></div>}
      <ul className="posters collections">{list.slice(0, most).map((c) => (
        <li key={c.id}><a href={`/lists/collections/${c.id}`} onClick={follow(`/lists/collections/${c.id}`, go)}><Poster info={{ title: c.name, poster: c.poster }} size="w342" /><strong>{c.name}</strong><span className="muted">{have(c)}</span></a></li>
      ))}</ul>
      {list.length > most && <button className="after" onClick={() => setMost(most + 120)}>Show more</button>}
    </>
  );
}

function OneCollection({ id, me, go }: Go & { id: string }) {
  const { data, error, reload } = useApi<Opened>(`/api/collections/${id}`, "lists requests");
  const [doing, setDoing] = useState<"all" | "approve">();
  const waiting = data?.items.filter((t) => t.request && !t.request.mine) ?? [];
  const asked = useApi<RequestPage>(waiting.length ? "/api/requests" : "", "requests");
  if (error) return <><Back to="/lists/collections" name="Collections" go={go} /><Problem>{error}</Problem></>;
  if (!data) return <Loading>Getting the collection.</Loading>;
  const todo = lacking(data.items), ids = new Set(waiting.map((t) => t.request!.id));
  const close = () => { setDoing(undefined); void reload(); };
  return (
    <>
      <Back to="/lists/collections" name="Collections" go={go} />
      <header className="head"><div><h1>{data.name}</h1><p>{have(data)}{data.have === data.total && data.total > 0 && ". It's complete."}</p></div>
        <div className="buttons">
          {waiting.length > 0 && data.approve && <button disabled={!asked.data} onClick={() => setDoing("approve")}>{waiting.length === 1 ? "Approve 1 request" : `Approve ${waiting.length} requests`}</button>}
          {todo.length > 0 && data.may && <button className="primary" disabled={data.may === "request" && data.until > 0} onClick={() => setDoing("all")}>{data.may === "add" ? "Add all" : "Request all"}</button>}
        </div></header>
      <Wait rights={data} />
      {data.trouble && <Problem>{data.trouble}</Problem>}
      <Cards titles={data.items} label={data.name} rights={data} me={me} go={go} onChange={() => void reload()} />
      {doing === "all" && <Everything name={data.name} titles={todo} all={data.items.length} rights={data} onClose={close} />}
      {doing === "approve" && asked.data && <ApproveAll list={asked.data.list.filter((r) => ids.has(r.id))} who="" onClose={close} />}
    </>
  );
}

// Adds or requests what's still missing from a collection, a title at a time.
function Everything({ name, titles: start, all, rights, onClose }: { name: string; titles: Title[]; all: number; rights: Rights; onClose: () => void }) {
  const adds = rights.may === "add", [titles] = useState(start);
  const most = adds || rights.left < 0 ? titles.length : Math.min(titles.length, rights.left), list = titles.slice(0, most), n = list.length;
  const set = useApi<LibrarySettings>(adds ? "/api/settings/library" : "");
  const [profile, setProfile] = useState<string>();
  const [get, setGet] = useState("all");
  const [at, setAt] = useState<number>();
  const [failed, setFailed] = useState<{ t: Title; why: string }[]>();
  const stop = useRef(false);
  useEffect(() => () => { stop.current = true; }, []);
  const value = profile ?? set.data?.profile, shows = list.some((t) => t.kind === "show"), busy = at !== undefined;
  const run = async () => {
    const bad: { t: Title; why: string }[] = [];
    stop.current = false;
    for (let k = 0; k < n && !stop.current; k++) {
      const t = list[k]!, more = t.kind === "show" ? { get } : {};
      setAt(k);
      try { await (adds ? api("POST", `/api/${t.kind}s`, { tmdbId: t.tmdbId, profile: value, ...more, ...(t.kind === "show" ? { keep: 0 } : {}) }) : api("POST", "/api/requests", { kind: t.kind, tmdbId: t.tmdbId, ...more })); } catch (e) {
        bad.push({ t, why: message(e) });
        if (e instanceof ApiError && (e.status === 0 || e.status === 401)) break; // the rest would fail as well
      }
    }
    setAt(undefined);
    if (bad.length) setFailed(bad); else onClose();
  };
  const verb = adds ? "Add" : "Request", noun = shows ? "title" : "movie";
  if (failed)
    return (
      <Dialog key="failed" title={`Some titles weren't ${adds ? "added" : "requested"}`} onClose={onClose}>
        <ul className="plain">{failed.map((x) => <li key={`${x.t.kind}${x.t.tmdbId}`}><strong>{x.t.title}</strong>: {x.why}</li>)}</ul>
        <div className="buttons after"><button className="primary" autoFocus onClick={onClose}>Close</button></div>
      </Dialog>
    );
  return (
    <Dialog key="ask" title={`${verb} ${name}?`} onClose={() => { if (!busy) onClose(); }}>
      <form onSubmit={(e) => { e.preventDefault(); void run(); }}>
        <p>{adds ? "Cachearr will add" : "You'll request"} {n === 1 ? `this ${noun}` : `these ${n} ${noun}s`}.{all > titles.length && ` It skips ${all - titles.length === 1 ? "the one that's" : `the ${all - titles.length} that are`} already in the library or requested.`}</p>
        {!adds && rights.left >= 0 && <p>{most < titles.length ? `You have ${rights.left} ${rights.left === 1 ? "request" : "requests"} left this week, so the other ${titles.length - most} have to wait.` : `This uses ${n} of the ${rights.left} ${rights.left === 1 ? "request" : "requests"} you have left this week.`}</p>}
        <ul className="plain">{list.map((t) => <li key={`${t.kind}${t.tmdbId}`}>{t.title} {t.year ? `(${t.year})` : "(no date yet)"}{t.kind === "show" && <span className="muted">, TV show</span>}</li>)}</ul>
        {shows && <Choice label="Episodes to get of each show" value={get} onChange={setGet} options={adds ? allAmounts : amounts} />}
        {adds && value && <Quality value={value} onChange={setProfile} />}
        {set.error && <Problem>{set.error}</Problem>}
        <div role="status">{busy && <p><span className="spinner" aria-hidden="true" />{adds ? "Adding" : "Requesting"} {at + 1} of {n}: {list[at]?.title}</p>}</div>
        <div className="buttons"><button type="submit" className="primary" disabled={busy || !n || (adds && !value)}>{n === 1 ? `${verb} 1 ${noun}` : `${verb} ${n} ${noun}s`}</button><button type="button" onClick={() => { if (busy) stop.current = true; else onClose(); }}>{busy ? "Stop" : "Cancel"}</button></div>
      </form>
    </Dialog>
  );
}

function Awards({ award, year, me, go }: Go & { award: string; year: number }) {
  const { data, error } = useApi<{ id: string; name: string; years: number[] }[]>("/api/awards");
  const a = data?.find((x) => x.id === award) ?? data?.[0], y = a?.years.includes(year) ? year : a?.years[0];
  const move = (id: string, want: number) => { const to = data!.find((x) => x.id === id)!; go(`/lists/awards/${id}/${to.years.includes(want) ? want : to.years[0]}`); };
  if (error) return <Problem>{error}</Problem>;
  if (!a || !y) return null;
  const n = a.years.indexOf(y);
  return (
    <>
      <div className="award-bar">
        <Choice label="Award" value={a.id} onChange={(id) => move(id, y)} options={data!.map((x) => ({ value: x.id, label: x.name }))} />
        <Choice label="Year" value={String(y)} onChange={(v) => move(a.id, Number(v))} options={a.years.map((v) => ({ value: String(v), label: String(v) }))} />
        <div className="buttons"><button disabled={n === a.years.length - 1} onClick={() => move(a.id, a.years[n + 1]!)}>Year before</button><button disabled={n === 0} onClick={() => move(a.id, a.years[n - 1]!)}>Year after</button></div>
      </div>
      <Year key={`${a.id} ${y}`} path={`/api/awards/${a.id}/${y}`} me={me} go={go} />
    </>
  );
}

function Year({ path, me, go }: Go & { path: string }) {
  const { data, error, reload } = useApi<Rights & { categories: Category[] }>(path, "requests");
  if (error) return <Problem>{error}</Problem>;
  if (!data) return <Loading>Getting the winners.</Loading>;
  const { prizes, rest } = festival(data.categories), more = { rights: data, me, go, onChange: () => void reload() };
  return (
    <>
      <Wait rights={data} />
      {prizes.length > 0 && <section className="list"><h2>Prizes</h2><Cards titles={prizes.map((p) => p.t)} notes={prizes.map((p) => p.prize)} label="Prizes" {...more} /></section>}
      {rest.map((c) => <section key={c.name} className="list"><h2>{c.name}</h2><Cards row titles={c.items} notes={c.items.map((t) => (t.won ? "Winner" : ""))} label={c.name} {...more} /></section>)}
    </>
  );
}

// A person's own lists page: what's on it, and in which order.
export function MyLists({ go }: Go) {
  const { data, error, reload } = useApi<Overview>("/api/lists");
  const [mine, setMine] = useState<MyList[]>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const list = mine ?? data?.lists;
  const save = async (next: MyList[]) => {
    setMine(next); // show it at once, and go back if saving fails
    setSaved(false);
    if (await act.run(() => api("PUT", "/api/me/lists", { order: next.map((l) => ({ id: l.id, on: l.on })) }))) setSaved(true); else { setMine(undefined); void reload(); }
  };
  const move = (from: number, by: number) => { const next = [...list!]; next.splice(from + by, 0, ...next.splice(from, 1)); void save(next); };
  return (
    <section>
      <h2>Lists</h2>
      <p className="muted">Choose what your <a href="/lists" onClick={follow("/lists", go)}>Lists</a> page shows, and in which order. Nobody else's changes.{data && !data.linked && <> To see your own MDBList lists here too, connect your account under <a href="/profile/tracking" onClick={follow("/profile/tracking", go)}>Tracking</a>.</>}</p>
      {error && <Problem>{error}</Problem>}
      {data?.trouble && <Problem>Your own lists: {data.trouble}</Problem>}
      {list?.length === 0 && <p>There are no lists yet. {data?.ready ? "An admin turned all of them off." : "They appear once an admin connects MDBList."}</p>}
      {!!list?.length && <ol className="rows arrange">{list.map((l, n) => {
        const name = listed([l.name, kindName(l.kind)].filter(Boolean));
        return (
          <li key={l.id}>
            <label className="check"><input type="checkbox" checked={l.on} disabled={act.busy} onChange={() => void save(list.map((x) => (x === l ? { ...l, on: !l.on } : x)))} /><span><strong>{l.name}</strong><br /><span className="muted">{l.own ? (l.by ? `A list by ${l.by} that you like on MDBList` : "Your own list on MDBList") : kindName(l.kind)}</span></span></label>
            <div className="buttons"><button disabled={act.busy || n === 0} aria-label={`Move ${name} up`} onClick={() => move(n, -1)}>Up</button><button disabled={act.busy || n === list.length - 1} aria-label={`Move ${name} down`} onClick={() => move(n, 1)}>Down</button></div>
          </li>
        );
      })}</ol>}
      <p role="status">{act.busy ? <><span className="spinner" aria-hidden="true" />Saving.</> : saved && "Saved."}</p>
      {act.error && <Problem>{act.error}</Problem>}
    </section>
  );
}

// Which lists people can choose from.
export function ListSettings({ go }: { go: (p: string) => void }) {
  const { data, error, reload } = useApi<{ lists: List[]; off: string[]; ready: boolean }>("/api/settings/lists", "integrations");
  const [mine, setMine] = useState<string[]>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const off = mine ?? data?.off ?? [];
  const save = async (next: string[]) => {
    setMine(next);
    setSaved(false);
    if (await act.run(() => api("PUT", "/api/settings/lists", { off: next }))) setSaved(true); else { setMine(undefined); void reload(); }
  };
  return (
    <section>
      <h2>Lists</h2>
      <p className="muted">What people can have on their Lists page. Each person chooses from these in My Profile. Collections and awards are always there.</p>
      {error && <Problem>{error}</Problem>}
      {data && !data.ready && <p>These come from MDBList. <a href="/settings/services/metadata" onClick={follow("/settings/services/metadata", go)}>Connect it under Services</a> first.</p>}
      {data && (["movie", "show"] as const).map((k) => <fieldset key={k} className="checks"><legend>{kindName(k)}</legend>{data.lists.filter((l) => l.kind === k).map((l) => <Check key={l.id} label={l.name} checked={!off.includes(l.id)} disabled={act.busy} onChange={(on) => void save(on ? off.filter((x) => x !== l.id) : [...off, l.id])} />)}</fieldset>)}
      <p role="status">{act.busy ? <><span className="spinner" aria-hidden="true" />Saving.</> : saved && "Saved."}</p>
      {act.error && <Problem>{act.error}</Problem>}
    </section>
  );
}
