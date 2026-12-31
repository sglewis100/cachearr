import { useEffect, useState } from "react";
import { api, useApi, type Activity, type User } from "./api";
import { Confidence } from "./confidence";
import { Log } from "./log";
import { can, gb, Points, Releases, type Result } from "./movies";
import { art, Art, counted, leaguePath, PictureButton, Segments, lastArchive } from "./sports";
import { OwnQuality } from "./sportleague";
import { clock, dayOf, lacking, level, longDay, stateOf, type SportEvent } from "./sportwords";
import { Check, Confirm, Dialog, follow, moment, Problem, useAction } from "./ui";
import { listed } from "./words";

type Details = SportEvent & { three: boolean; lost: number; until: number; result: string; ownPicture: boolean; history: Activity[] };
type Found = Result & { part: string };

export const partName = (e: Pick<SportEvent, "expects">, part: string) => { const n = e.expects.indexOf(part); return e.expects.length > 1 && n >= 0 ? `Pt. ${n + 1}, ${part}` : part; };

export function EventPage({ id, me, go }: { id: string; me: User; go: (p: string) => void }) {
  const path = `/api/sports/events/${encodeURIComponent(id)}`;
  const [open, setOpen] = useState<"results" | "history" | "remove">(), [shown, setShown] = useState(false), [use, setUse] = useState<Found>(), [asked, setAsked] = useState(0), [picture, setPicture] = useState(0);
  const { data: e, error, reload } = useApi<Details>(path + (shown ? "?result=1" : ""), "sports");
  const manage = can(me, "library.manage"), act = useAction();
  const results = useApi<Found[]>(manage && open === "results" ? `${path}/results` : "", "sports");
  useEffect(() => { if (e) document.title = `${e.name} · Cachearr`; }, [e?.name]);
  const list = e && e.ends * 1000 >= Date.now() ? "/sports/events" : e?.archived ? "/sports/archives" : "/sports/past";
  const to = list === "/sports/archives" ? list + lastArchive() : list;
  const back = <a className="back" href={to} onClick={follow(to, go)}>Back to {list === "/sports/archives" ? "Archives" : list === "/sports/past" ? "Past" : "Upcoming"}</a>;
  if (!e) return error ? <>{back}<Problem>{error}</Problem></> : null;
  const [word, tone] = stateOf(e), parts = e.expects.length > 1, left = lacking(e), working = e.status === "working", over = e.ends * 1000 < Date.now(), done = asked > 0 && !working && e.searchedAt >= asked;
  const save = (x: Partial<Pick<Details, "always" | "profile" | "parts">>) => act.run(async () => { await api("PUT", path, { always: e.always, profile: e.profile, parts: e.parts, ...x }); await reload(); });
  const search = async (hash = "") => { setAsked(Math.floor(Date.now() / 1000) - 5); await api("POST", `${path}/search`, { hash }); await reload(); };
  const link = `/api/sports/art/poster/${encodeURIComponent(id)}`, src = (part = "") => `${link}?${new URLSearchParams({ ...(part && { part }), ...(picture && { v: String(picture) }) })}`;
  const up = Math.min(10, e.score + 1), down = Math.max(0, e.score - 1), game = e.home && e.away;
  return (
    <>
      {back}
      <div className="movie">
        <div><Art src={src()} title={e.name} /></div>
        <div>
          <h1>{e.name}</h1>
          <p className="muted">{[longDay(dayOf(e)) + (dayOf(e).slice(0, 4) !== String(new Date().getFullYear()) ? "" : `, ${dayOf(e).slice(0, 4)}`), clock(e), e.venue].filter(Boolean).join(" · ")}</p>
          <p><a href={leaguePath(e.leagueId)} onClick={follow(leaguePath(e.leagueId), go)}>{e.league}</a>{e.program && e.program !== e.league && <span className="muted"> · {e.program}</span>}</p>
          <div aria-live="polite"><span className={`status ${tone}`}>{word}</span>
            {parts && e.status === "available" && left.length > 0 ? <p>{e.expects.length - left.length} of {e.expects.length} parts are ready. Cachearr is still looking for {left.length === 1 && "the "}{listed(left.map((x) => x.toLowerCase()))}.</p> : e.note && <p>{e.note}</p>}
            {e.status === "wanted" && e.nextAt > 0 && <p className="muted">Next search {e.nextAt * 1000 <= Date.now() + 60_000 ? "within a minute" : moment(e.nextAt)}.</p>}</div>
          {e.hasResult && over && <p><strong>Score</strong><br />{e.result ? `${e.result} ` : <span className="muted">Hidden, so nothing is spoiled. </span>}{(shown || !e.result) && <button className="linklike" onClick={() => setShown(!shown)}>{shown ? "Hide the score" : "Show the score"}</button>}</p>}
          {manage && <div className="controls">
            <OwnQuality value={e.profile} usual={`Same as ${e.league}`} disabled={act.busy} onChange={(profile) => void save({ profile })} />
            <div className="checks"><div><Check label="Always search for this event" checked={e.always || e.alwaysProgram} disabled={act.busy || e.alwaysProgram} onChange={(always) => void save({ always })} />
              <p className="help">{e.alwaysProgram ? `Turned on for all of ${e.program}.` : e.status === "stopped" ? "Cachearr goes back to looking, and never gives up on this event." : `Without it, Cachearr stops replacing a lost file ${e.lost} days after the event.`}</p></div></div>
            <div className="buttons">
              <button disabled={act.busy || working || !over} title={over ? undefined : "This event isn't over yet."} onClick={() => void act.run(() => search())}>{working ? "Searching…" : "Search now"}</button>
              {e.searchedAt > 0 && <button aria-haspopup="dialog" onClick={() => setOpen("results")}>Search results</button>}
              <button aria-haspopup="dialog" onClick={() => setOpen("history")}>History</button>
              <PictureButton id={id} own={e.ownPicture} label="poster" onDone={() => { setPicture(Date.now()); void reload(); }} />
              {(e.status !== "skipped" || e.files.length > 0) && <button aria-haspopup="dialog" onClick={() => setOpen("remove")}>Remove</button>}
            </div>
            <div role="status" className="progress">{working ? <p><span className="spinner" aria-hidden="true" />{e.note || "Searching."}</p> : done ? <p><strong className="status ok">Search finished.</strong> {e.note || (e.files.length ? "A file is linked." : "")}</p> : e.searchedAt > 0 ? <p className="muted">Last searched {moment(e.searchedAt)}.</p> : !over && <p className="muted">Cachearr starts looking once the event is over.</p>}</div>
            {act.error && <Problem>{act.error}</Problem>}
          </div>}
        </div>
      </div>
      {parts && <section><h2>Parts</h2><ul className="rows">{(e.files.some((f) => f.part === "Full event") ? ["Full event"] : e.expects).map((p) => { const f = e.files.find((x) => x.part === p); return <li key={p}><span className="what"><strong>{partName(e, p)}</strong><span className="muted">{f && gb(f.size) + (f.service && ` on ${f.service}`)}</span></span>{f ? <span className="status ok">Ready</span> : <span className={`status ${e.status === "stopped" ? "unknown" : over ? "warning" : "unknown"}`}>{e.status === "stopped" ? "No longer looking" : over ? "Looking" : "Not aired yet"}</span>}</li>; })}</ul></section>}
      {parts && <section><h2>How It Appears in Your Media Server</h2>
        {manage && <Segments label="How it appears" value={e.three ? "three" : "one"} onChange={(x) => void save({ parts: x })} options={[{ value: "three", label: "Separate events" }, { value: "one", label: "One event in parts" }]} />}
        <ul className="looks">{e.three ? e.expects.map((p) => <li key={p}><Art src={src(p)} title={`${e.name}, ${p}`} /><strong>{e.name} - {p}</strong></li>) : <li><Art src={src()} title={e.name} /><strong>{e.name}</strong><span className="muted">Plays {listed(e.expects.map((_, n) => `Pt. ${n + 1}`))} in a row</span></li>}</ul></section>}
      {manage && e.files.length > 0 && <section><h2>{e.files.length === 1 ? "Current File" : "Current Files"}</h2>{e.files.map((f) => <div className="sport-file" key={f.hash + f.part}><p className="release">{f.title}</p><p className="muted">{f.part && `${partName(e, f.part)}. `}{gb(f.size)} on {f.service}, linked {moment(f.linkedAt)}{f.manual ? ", chosen by hand" : ""}</p>
        <details><summary>Score Facts: {f.score} points</summary><Points points={f.points} score={f.score} /></details></div>)}</section>}
      {e.programId && !e.archived && <section><h2>Confidence</h2><p><Confidence id={e.programId} low={e.score} /></p>
        {over && !e.counted && e.until * 1000 > Date.now() && <p>{parts ? "The main card" : "A cached file"} has until {moment(e.until)} to turn up. If it does, {e.program} {up === e.score ? `stays at ${up}` : `goes up to ${up}`}. If not, it {down === e.score ? `stays at ${down}` : `goes down to ${down}`}.</p>}
        {!over && <p className="muted">Confidence is {level(e.score)}. {game ? "The recording" : "It"} usually turns up within 3 days, if it does at all.</p>}</section>}
      {open === "results" && <Dialog read title={`Search Results for ${e.name}`} onClose={() => setOpen(undefined)}>
        {results.error && <Problem>{results.error}</Problem>}{results.data && (results.data.length ? <Releases results={results.data.map((r) => ({ ...r, covers: r.part ? partName(e, r.part) : undefined }))} using={e.files.map((f) => f.hash)} manage busy={act.busy || working} onUse={setUse} /> : <p className="muted">The last search found nothing for this event.</p>)}</Dialog>}
      {open === "history" && <Dialog read title={`History of ${e.name}`} onClose={() => setOpen(undefined)}><Log entries={e.history} me={me} go={go} /></Dialog>}
      {use && <Confirm title="Use this release?" plain text={`${use.title}. The current file stays until the new one has been read successfully.`} action="Use this release" onConfirm={async () => { await search(use.hash); setOpen(undefined); }} onClose={() => setUse(undefined)} />}
      {open === "remove" && <Confirm title={`Remove ${e.name}?`} text="Cachearr deletes its links, picture and details, and doesn't look for it again. Nothing is deleted from your debrid account." action="Remove event" onConfirm={async () => { await api("DELETE", path); await reload(); }} onClose={() => setOpen(undefined)} />}
    </>
  );
}

type Show = { title: string; league: string; leagueId: string; program: string; low: number; high: number; seasons: { number: number; events: SportEvent[] }[] };
const some = 25; // events of a season before the rest are asked for

export function SportShow({ go }: { me: User; go: (p: string) => void }) {
  const title = new URLSearchParams(location.search).get("title") ?? "";
  const { data: x, error } = useApi<Show>(`/api/sports/show?title=${encodeURIComponent(title)}`, "sports");
  useEffect(() => { document.title = `${title} · Cachearr`; }, [title]);
  const back = <a className="back" href="/sports" onClick={follow("/sports", go)}>Back to Sports</a>;
  if (!x) return error ? <>{back}<Problem>{error}</Problem></> : null;
  const all = x.seasons.flatMap((s) => s.events), n = (s: string[]) => all.filter((e) => s.includes(e.status)).length;
  const next = all.filter((e) => e.status === "waiting").sort((a, b) => a.ends - b.ends)[0];
  const sum = { ready: n(["available"]), looking: n(["wanted", "working"]), coming: n(["waiting"]) };
  return (
    <>
      {back}
      <div className="movie">
        <div>{all[0] && <Art src={art("show", all[0].id)} title={x.title} />}</div>
        <div><h1>{x.title}</h1><p><span className={`status ${sum.looking ? "warning" : sum.ready ? "ok" : "unknown"}`}>{counted(sum)}</span></p>
          <dl className="facts"><div><dt>League</dt><dd><a href={leaguePath(x.leagueId)} onClick={follow(leaguePath(x.leagueId), go)}>{x.league}</a></dd></div><div><dt>Confidence</dt><dd><Confidence id={x.program} low={x.low} high={x.high} /></dd></div>{next && <div><dt>Next</dt><dd>{longDay(dayOf(next))}</dd></div>}</dl>
          <div className="buttons"><button onClick={() => go(leaguePath(x.leagueId))}>League settings</button></div></div>
      </div>
      <section><h2>Seasons</h2><ul className="seasons">{x.seasons.map((s, k) => <Season key={s.number} s={s} first={k === Math.max(0, x.seasons.findIndex((y) => y.events.some((e) => e.status !== "waiting")))} go={go} />)}</ul></section>
    </>
  );
}

function Season({ s, first, go }: { s: Show["seasons"][number]; first: boolean; go: (p: string) => void }) {
  const [open, setOpen] = useState(first), [most, setMost] = useState(some);
  // What has aired comes first, the latest at the top. Then what comes next.
  const list = [...s.events.filter((e) => e.status !== "waiting").sort((a, b) => b.ends - a.ends), ...s.events.filter((e) => e.status === "waiting").sort((a, b) => a.ends - b.ends)];
  const ready = s.events.filter((e) => e.status === "available").length, coming = s.events.filter((e) => e.status === "waiting").length;
  return (
    <li className="season"><h3><button aria-expanded={open} onClick={() => setOpen(!open)}><span>{s.number}</span><span className={`status ${ready ? "ok" : "unknown"}`}>{ready} of {s.events.length} ready{coming ? `, ${coming} coming` : ""}</span></button></h3>
      {open && <div className="season-body"><ul className="rows">{list.slice(0, most).map((e) => { const [word, tone] = stateOf(e), to = `/sports/events/${e.id}`; return <li key={e.id}><span className="what"><a href={to} onClick={follow(to, go)}>{e.name}</a><span className="muted">{longDay(dayOf(e))}</span></span><span className={`status ${tone}`}>{word}</span></li>; })}</ul>
        {s.events.length > most && <button onClick={() => setMost(most + 100)}>Show {Math.min(100, s.events.length - most)} more</button>}</div>}</li>
  );
}
