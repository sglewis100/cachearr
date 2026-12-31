import { useEffect, useRef, useState } from "react";
import { api, ApiError, message, useApi, type LibrarySettings, type User } from "./api";
import { anyRequest, findRequests, justMe, waitingTitles } from "./filter";
import { Name } from "./log";
import { can, Face, Facts, Poster, Quality, type Info } from "./movies";
import { allAmounts, amounts, ShowFacts, type Info as ShowInfo } from "./shows";
import { same, SaveLine, useUnsaved } from "./unsaved";
import { person, requestState } from "./words";
import { Check, Choice, Dialog, Input, moment, Problem, useAction } from "./ui";

export type Kind = "movie" | "show";
export type Request = { id: string; kind: Kind; tmdbId: number; title: string; year: number; poster: string; get: string; status: "pending" | "approved" | "declined"; state: "" | "ready" | "looking" | "waiting" | "later" | "removed"; reason: string; titleId: string; createdAt: number; decidedAt: number; decidedBy: string; decidedName?: string; decidedId?: string; userId?: string; username: string; name: string; mine: boolean };
type Asked = Pick<Request, "id" | "kind" | "title" | "year" | "get">;
export type RequestPage = { list: Request[]; limit: number; used: number; auto: boolean };

const nouns = { movie: "movie", show: "show" };

// Who asked and when, and who decided and when.
function People({ r, me, go }: { r: Request; me: User; go: (p: string) => void }) {
  if (!r.username) return <p className="muted">Requested by someone else, approved {moment(r.decidedAt)}</p>;
  const users = can(me, "users.manage"), auto = r.decidedBy === "Cachearr";
  const name = (username: string, own?: string, id?: string) => (username === me.username && (!id || id === me.id) ? "you" : <Name text={person(username, own)} path={users && !!id && `/settings/users/${id}`} go={go} />);
  return (
    <>
      <p className="muted">Requested by {name(r.username, r.name, r.userId)}, {moment(r.createdAt)}{r.kind === "show" && `. ${amounts.find((a) => a.value === r.get)?.label ?? ""}`}</p>
      {r.status !== "pending" && <p className="muted">{r.status === "declined" ? "Declined" : "Approved"} {auto ? "automatically" : <>by {name(r.decidedBy, r.decidedName, r.decidedId)}</>}, {moment(r.decidedAt)}</p>}
    </>
  );
}

const full = (r: { title: string; year: number }) => (r.year ? `${r.title} (${r.year})` : r.title);

export function Requests({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error, reload } = useApi<RequestPage>("/api/requests", "requests");
  const [asking, setAsking] = useState(false);
  const [open, setOpen] = useState<{ what: "about" | "approve" | "decline" | "withdraw"; r: Request }>();
  const [every, setEvery] = useState(false); // approving all of them
  const [all, setAll] = useState(false);
  const approver = can(me, "requests.approve");
  const usual = { ...anyRequest, who: approver ? "" : justMe };
  const [f, setF] = useState(usual);
  const found = findRequests(data?.list ?? [], f), filtered = f.text.trim() !== "" || f.who !== usual.who || !!f.state;
  const pending = found.filter((r) => r.status === "pending"), done = found.filter((r) => r.status !== "pending");
  const people = [...new Map(data?.list.filter((r) => !r.mine).map((r) => [r.username, r.name])).entries()].sort(([a], [b]) => a.localeCompare(b));
  const waiting = waitingTitles(data?.list ?? [], "").length;
  // How titles are getting on changes without a hint of its own.
  useEffect(() => { const t = setInterval(() => void reload(), 30_000); return () => clearInterval(t); }, [reload]);
  const row = (r: Request) => {
    const [text, tone] = requestState(r);
    const there = r.status === "approved" && r.state !== "removed";
    const show = () => (there ? go(`/${r.kind}s/${r.titleId}`) : setOpen({ what: "about", r }));
    return (
      <li key={r.id}>
        <button className="bare" tabIndex={-1} aria-hidden="true" onClick={show}><Poster info={r} size="w185" /></button>
        <div>
          <button className="bare" aria-haspopup={there ? undefined : "dialog"} onClick={show}><strong>{full(r)}</strong></button> <span className="muted">{r.kind === "show" ? "TV show" : "Movie"}</span>
          <People r={r} me={me} go={go} />
          <p><span className={`status ${tone}`}>{text}</span>{r.status === "declined" && r.reason && `: ${r.reason}`}</p>
        </div>
        <div className="buttons">
          {r.status === "pending" && approver && <><button className="primary" aria-label={`Approve ${r.title}`} onClick={() => setOpen({ what: "approve", r })}>Approve</button><button aria-label={`Decline ${r.title}`} onClick={() => setOpen({ what: "decline", r })}>Decline</button></>}
          {r.status === "pending" && r.mine && <button aria-label={`Remove request for ${r.title}`} onClick={() => setOpen({ what: "withdraw", r })}>Remove request</button>}
          {there && <button aria-label={`Open ${r.title}`} onClick={show}>Open</button>}
        </div>
      </li>
    );
  };
  const close = () => { setOpen(undefined); void reload(); };
  return (
    <>
      <header className="head"><div><h1>Requests</h1>{data && data.limit > 0 && <p>You've used {data.used} of your {data.limit} requests for this week.</p>}</div>
        {data && <div className="buttons">{approver && waiting > 0 && <button className="primary" aria-haspopup="dialog" onClick={() => setEvery(true)}>Approve all</button>}<button className={approver ? undefined : "primary"} onClick={() => setAsking(true)}>Request a title</button></div>}</header>
      {error && <Problem>{error}</Problem>}
      {data && !found.length && !filtered && <div className="empty"><h2>No requests yet</h2><p>{approver ? "When someone requests a movie or show, you can approve or decline it here." : "Ask for a movie or show, and you'll see here when it's ready to watch."}</p></div>}
      {!!data?.list.length && <section className="browse" aria-label="Search and filter requests">
        <div className="filters">
          <Input label={approver ? "Search by title, year or person" : "Search by title or year"} type="search" value={f.text} onChange={(text) => setF({ ...f, text })} />
          <Choice label="Requested by" value={f.who} onChange={(who) => setF({ ...f, who })} options={[{ value: "", label: "All users" }, { value: justMe, label: "Just me" }, ...(approver ? people : []).map(([u, n]) => ({ value: u, label: person(u, n) }))]} />
          <Choice label="Status" value={f.state} onChange={(state) => setF({ ...f, state })} options={[{ value: "", label: "All" }, { value: "pending", label: "Waiting for approval" }, { value: "looking", label: "Looking for it" }, { value: "waiting", label: "Not released yet" }, { value: "ready", label: "Ready to watch" }, { value: "declined", label: "Declined" }, { value: "removed", label: "No longer in the library" }]} />
        </div>
        {!approver && !f.who && <p role="status" className="muted">You cannot see other users' pending requests but will see their already approved requests.</p>}
        {filtered && <div className="browse-count"><p role="status" className="muted">{found.length ? `${found.length} ${found.length === 1 ? "request" : "requests"}` : "No requests match."}</p><button onClick={() => setF(usual)}>Clear filters</button></div>}
      </section>}
      {pending.length > 0 && <section><h2>Waiting for Approval</h2><ul className="requests">{pending.map(row)}</ul></section>}
      {done.length > 0 && <section><h2>{approver ? "Decided" : "Answered"}</h2><ul className="requests">{(all || filtered ? done : done.slice(0, 10)).map(row)}</ul>{!all && !filtered && done.length > 10 && <button onClick={() => setAll(true)}>Show all {done.length}</button>}</section>}
      {asking && <Ask go={go} onClose={() => { setAsking(false); void reload(); }} />}
      {every && <ApproveAll list={data!.list} who={f.who} onClose={() => { setEvery(false); void reload(); }} />}
      {open?.what === "about" && <About r={open.r} me={me} go={go} approver={approver} onPick={(what) => setOpen({ what, r: open.r })} onClose={() => setOpen(undefined)} />}
      {open?.what === "approve" && <Approve r={open.r} onClose={close} />}
      {open?.what === "decline" && <Decline r={open.r} onClose={close} />}
      {open?.what === "withdraw" && <Withdraw r={open.r} onClose={close} />}
    </>
  );
}

// What's known about a title that isn't in the library.
function About({ r, me, go, approver, onPick, onClose }: { r: Request; me: User; go: (p: string) => void; approver: boolean; onPick: (what: "approve" | "decline" | "withdraw") => void; onClose: () => void }) {
  const { data: i, error } = useApi<Info & ShowInfo>(`/api/requests/${r.id}`);
  const facts = i && [i.year, i.runtime && `${i.runtime} min`, i.genres?.join(", ")].filter(Boolean).join(" · ");
  const [text, tone] = requestState(r);
  return (
    <Dialog read title={full(r)} onClose={onClose}>
      <div className="about">
        <Poster info={r} size="w342" />
        <div>
          {i?.tagline && <p className="tagline">{i.tagline}</p>}
          {i && <p className="muted">{i.rating && <span className="rating" aria-label={`Rated ${i.rating}`}>{i.rating}</span>}{facts}</p>}
          {!!i?.votes && <p><strong>{Math.round((i.score ?? 0) * 10)}%</strong> <span className="muted">user score from {i.votes.toLocaleString()} {i.votes === 1 ? "vote" : "votes"}</span></p>}
          <p><span className={`status ${tone}`}>{text}</span>{r.status === "declined" && r.reason && `: ${r.reason}`}</p>
          <People r={r} me={me} go={go} />
          {error ? <Problem>{error}</Problem> : i ? <p>{i.overview || "There's no description yet."}</p> : <p role="status"><span className="spinner" aria-hidden="true" />Getting the details.</p>}
          {r.status === "pending" && <div className="buttons">{approver && <><button className="primary" onClick={() => onPick("approve")}>Approve</button><button onClick={() => onPick("decline")}>Decline</button></>}{r.mine && <button onClick={() => onPick("withdraw")}>Remove request</button>}</div>}
        </div>
      </div>
      {i && (r.kind === "show" ? <ShowFacts i={i} /> : <Facts i={i} />)}
      {!!i?.cast?.length && <><h3 className="after">Cast</h3><ul className="cast">{i.cast.slice(0, 8).map((p, n) => <li key={n}><Face photo={p.photo} /><span><strong>{p.name}</strong>{p.role && <span className="muted">{p.role}</span>}</span></li>)}</ul></>}
    </Dialog>
  );
}

// Approves everything that's waiting, or one person's requests, a title at a time.
export function ApproveAll({ list, who: start, onClose }: { list: Request[]; who: string; onClose: () => void }) {
  const set = useApi<LibrarySettings>("/api/settings/library");
  const [asked] = useState(list); // what was on screen, even if the page changes meanwhile
  const names = new Map(asked.filter((r) => r.status === "pending").map((r) => [r.username, r.name]));
  const [who, setWho] = useState(names.has(start) ? start : "");
  const [profile, setProfile] = useState<string>();
  const [at, setAt] = useState<number>();
  const [failed, setFailed] = useState<{ r: Request; why: string }[]>();
  const stop = useRef(false);
  const value = profile ?? set.data?.profile, titles = waitingTitles(asked, who), n = titles.length;
  useEffect(() => () => { stop.current = true; }, []);
  const approve = async () => {
    const bad: { r: Request; why: string }[] = [];
    stop.current = false;
    for (let k = 0; k < n && !stop.current; k++) {
      setAt(k);
      try { await api("POST", `/api/requests/${titles[k]!.id}/approve`, { profile: value, get: titles[k]!.get }); } catch (e) {
        bad.push({ r: titles[k]!, why: message(e) });
        if (e instanceof ApiError && (e.status === 0 || e.status === 401)) break; // the rest would fail as well
      }
    }
    setAt(undefined);
    if (bad.length) setFailed(bad); else onClose();
  };
  if (failed)
    return (
      <Dialog key="failed" title="Some requests weren't approved" onClose={onClose}>
        <ul className="plain">{failed.map((x) => <li key={x.r.id}><strong>{full(x.r)}</strong>: {x.why}</li>)}</ul>
        <div className="buttons after"><button className="primary" autoFocus onClick={onClose}>Close</button></div>
      </Dialog>
    );
  const busy = at !== undefined;
  return (
    <Dialog key="ask" title="Approve All Requests" onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); void approve(); }}>
        <Choice label="Requested by" value={who} onChange={setWho} options={[{ value: "", label: "Everyone" }, ...[...names].map(([u, name]) => ({ value: u, label: person(u, name) }))]} />
        <p>{n === 1 ? "Cachearr adds this title to the library and starts looking:" : `Cachearr adds these ${n} titles to the library and starts looking:`}</p>
        <ul className="plain">{titles.map((r) => <li key={r.id}>{full(r)}{r.kind === "show" && <span className="muted">, {amounts.find((a) => a.value === r.get)?.label.toLowerCase()}</span>}</li>)}</ul>
        {value && <Quality value={value} onChange={setProfile} />}
        {set.error && <Problem>{set.error}</Problem>}
        <div role="status">{busy && <p><span className="spinner" aria-hidden="true" />Approving {at + 1} of {n}: {titles[at]?.title}</p>}</div>
        <div className="buttons"><button type="submit" className="primary" disabled={busy || !value || !n}>{n === 1 ? "Approve 1 title" : `Approve ${n} titles`}</button><button type="button" onClick={() => { if (busy) stop.current = true; else onClose(); }}>{busy ? "Stop" : "Cancel"}</button></div>
      </form>
    </Dialog>
  );
}

export function Approve({ r, onClose }: { r: Asked; onClose: () => void }) {
  const set = useApi<LibrarySettings>("/api/settings/library");
  const [profile, setProfile] = useState<string>();
  const [get, setGet] = useState(r.get);
  const [now, setNow] = useState(true);
  const act = useAction();
  const value = profile ?? set.data?.profile;
  return (
    <Dialog title={`Approve ${full(r)}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => { await api("POST", `/api/requests/${r.id}/approve`, { profile: value, get, later: !now }); onClose(); })}>
        <p>{now && get !== "none" ? "Cachearr adds it to the library and starts looking." : "Cachearr only adds it to the library. You pick what to get on its page."}</p>
        {r.kind === "show" ? <Choice label="Episodes to get" value={get} onChange={setGet} options={allAmounts} error={act.fields.get} /> : <Check label="Get this movie" checked={now} onChange={setNow} />}
        {value && <Quality value={value} onChange={setProfile} error={act.fields.profile} />}
        {(act.error || set.error) && <Problem>{act.error || set.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy || !value}>{act.busy ? "Adding…" : "Approve"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

function Decline({ r, onClose }: { r: Request; onClose: () => void }) {
  const [reason, setReason] = useState("");
  const act = useAction();
  return (
    <Dialog title={`Decline ${full(r)}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => { await api("POST", `/api/requests/${r.id}/decline`, { reason }); onClose(); })}>
        <Input label="Reason" value={reason} onChange={setReason} error={act.fields.reason} help={r.mine ? "Optional." : `Optional. ${r.name || r.username} will see it.`} autoFocus />
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="danger" disabled={act.busy}>Decline</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

export function Withdraw({ r, onClose }: { r: Asked; onClose: () => void }) {
  const act = useAction();
  return (
    <Dialog title={`Remove your request for ${full(r)}?`} onClose={onClose}>
      <p>You can request it again later.</p>
      {act.error && <Problem>{act.error}</Problem>}
      <div className="buttons"><button className="danger" disabled={act.busy} onClick={async () => { if (await act.run(() => api("DELETE", `/api/requests/${r.id}`))) onClose(); }}>Remove request</button><button onClick={onClose}>Cancel</button></div>
    </Dialog>
  );
}

// Finds a title and asks for it. With pick, the title is already chosen.
export function Ask({ kind: only, pick, find = "", go, onClose }: { kind?: Kind; pick?: Info; find?: string; go: (p: string) => void; onClose: () => void }) {
  const [kind, setKind] = useState<Kind>(only ?? "movie");
  const [q, setQ] = useState(find);
  const [found, setFound] = useState<(Info & { id?: string })[]>();
  const [picked, setPicked] = useState(pick);
  const [get, setGet] = useState("all");
  const [made, setMade] = useState<Request>();
  const act = useAction();
  const look = async () => { if (q.trim()) setFound(await api("GET", `/api/lookup/${kind}s?q=${encodeURIComponent(q.trim())}`)); };
  useEffect(() => { if (find) void act.run(look); }, []);
  if (made)
    return (
      <Dialog key="made" title={made.status === "approved" ? `${made.title} is approved` : `You requested ${made.title}`} onClose={onClose}>
        <p role="status">{made.status === "approved" ? "Cachearr is looking for it now." : "It's waiting for approval."} You can follow it on the Requests page.</p>
        <div className="buttons"><button className="primary" autoFocus onClick={onClose}>Close</button></div>
      </Dialog>
    );
  if (picked)
    return (
      <Dialog key="pick" title={`Request ${picked.title}?`} onClose={onClose}>
        <form onSubmit={act.submit(async () => setMade(await api<Request>("POST", "/api/requests", { kind, tmdbId: picked.tmdbId, get: kind === "show" ? get : "" })))}>
          <div className="picked"><Poster info={picked} size="w185" /><div><strong>{full(picked)}</strong><p className="muted">{picked.overview}</p></div></div>
          {kind === "show" && <Choice label="Episodes to get" value={get} onChange={setGet} options={amounts} error={act.fields.get} />}
          {act.error && <Problem>{act.error}</Problem>}
          <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Sending…" : "Request it"}</button><button type="button" onClick={() => (pick ? onClose() : setPicked(undefined))}>{pick ? "Cancel" : "Back"}</button></div>
        </form>
      </Dialog>
    );
  return (
    <Dialog key="find" title={only ? `Request a ${nouns[only]}` : "Request a title"} onClose={onClose}>
      <form onSubmit={act.submit(look)}>
        <Input label="Title" value={q} onChange={setQ} help="Add the year to narrow it down." autoFocus />
        {!only && <div className="segments" role="radiogroup" aria-label="Kind">{(["movie", "show"] as const).map((k) => <label key={k}><input type="radio" name="kind" checked={kind === k} onChange={() => { setKind(k); setFound(undefined); }} /><span>{k === "movie" ? "Movie" : "TV show"}</span></label>)}</div>}
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Searching…" : "Search"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
      <div aria-live="polite">{found?.length === 0 && <p className="after">Nothing found. Check the spelling.</p>}</div>
      {!!found?.length && <ul className="found">{found.map((m) => (
        <li key={m.tmdbId}><button onClick={() => (m.id ? go(`/${kind}s/${m.id}`) : setPicked(m))}><Poster info={m} size="w185" /><span><strong>{m.title}</strong><span className="muted">{m.year || "Year unknown"}{m.id && ", already in the library"}</span></span></button></li>
      ))}</ul>}
      <p className="help after">This product uses the TMDB API but is not endorsed or certified by TMDB.</p>
    </Dialog>
  );
}

// How many requests wait for an answer, for whoever may give one.
export function usePending(me: User) {
  const [n, setN] = useState(0);
  const approver = can(me, "requests.approve");
  const { data } = useApi<RequestPage | null>(approver ? "/api/requests" : "", "requests");
  useEffect(() => setN(data?.list.filter((r) => r.status === "pending").length ?? 0), [data]);
  return n;
}

export function RequestSettings() {
  const { data, error } = useApi<{ limit: number; auto: boolean }>("/api/settings/requests");
  const [v, setV] = useState<{ limit: string; auto: boolean }>();
  const [kept, setKept] = useState<typeof v>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  useEffect(() => { if (data && !v) { const x = { limit: String(data.limit), auto: data.auto }; setV(x); setKept(x); } }, [data]);
  const change = (x: Partial<NonNullable<typeof v>>) => setV({ ...v!, ...x });
  const dirty = !!v && !same(v, kept);
  const save = () => act.run(async () => { await api("PUT", "/api/settings/requests", { limit: Math.trunc(Number(v!.limit || 0)), auto: v!.auto }); setKept(v); setSaved(true); });
  useUnsaved(dirty, save);
  return (
    <section>
      <h2>Requests</h2>
      <p className="muted">For people with the Limited role. You can set something else for one person under Users.</p>
      {error && <Problem>{error}</Problem>}
      {v && <form className="narrow" noValidate onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <Input label="Requests a week for each person" type="number" value={v.limit} onChange={(limit) => change({ limit })} error={act.fields.limit} help="0 means any number. Declined ones don't count." />
        <Check label="Approve every request automatically" checked={v.auto} onChange={(auto) => change({ auto })} />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>}
    </section>
  );
}
