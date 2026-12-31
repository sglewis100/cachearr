import { Fragment, useEffect, useMemo, useState } from "react";
import { api, useApi, type Profile, type User } from "./api";
import { Confidence, Meter, Reasons } from "./confidence";
import { can } from "./movies";
import { has } from "./filter";
import { art, PictureButton, Segments, type Listing } from "./sports";
import { aboutScores, actions, inDays, stateOf, lengths, longDay, dayOf, ruleFor, starts, type Action, type League, type Program, type SportEvent, type Team, type Why } from "./sportwords";
import { Check, Choice, Confirm, Dialog, follow, Input, moment, Problem, useAction } from "./ui";
import { same, SaveLine, useUnsaved } from "./unsaved";

const choices = (list: Action[]) => list.map((a) => ({ value: a, label: actions[a] }));
const isGames = (l: League) => l.teams.some((t) => t.kind === "team") || l.programs.some((p) => p.action === "teams" || /^(Regular (season|games)|Playoffs)$/.test(p.name));

export function LeaguePage({ id, me, go }: { id: string; me: User; go: (p: string) => void }) {
  const { data: l, error, reload } = useApi<League>(`/api/sports/leagues/${encodeURIComponent(id)}`, "sports");
  const [tab, setTab] = useState("grab"), [leaving, setLeaving] = useState(false), [past, setPast] = useState(false), act = useAction();
  useEffect(() => { if (l) document.title = `${l.name} · Cachearr`; }, [l?.name]);
  const back = <a className="back" href="/sports/following" onClick={follow("/sports/following", go)}>Back to Following</a>;
  if (!l) return error ? <>{back}<Problem>{error}</Problem></> : null;
  const manage = can(me, "library.manage"), games = isGames(l);
  return (
    <>
      {back}
      <header className="head"><div><h1>{l.name}</h1><p>{[l.sport, l.country, `${l.ready.toLocaleString()} ${l.ready === 1 ? (games ? "game" : "event") : games ? "games" : "events"} ready`].filter(Boolean).join(" · ")}</p></div>
        <div className="stack tight"><strong>Confidence</strong><Confidence id={l.id} low={l.low} high={l.high} /></div></header>
      {l.note && <p className="status warning">{l.note}</p>}
      {!l.readAt && !l.note && <p role="status"><span className="spinner" aria-hidden="true" />Reading its schedule. This can take a minute.</p>}
      {l.next && <p>Next: <a href={`/sports/events/${l.next.id}`} onClick={follow(`/sports/events/${l.next.id}`, go)}>{l.next.name}</a>, {longDay(dayOf(l.next))}</p>}
      <div className="library-kinds league-parts"><Segments label="Part of this page" value={tab} onChange={setTab} options={[{ value: "grab", label: "What to Grab" }, ...(manage ? [{ value: "options", label: "Options" }] : []), { value: "record", label: "Confidence" }]} /></div>
      {tab === "grab" && <>
        {(games || l.onlyTeams || l.sport === "Combat") && <Teams {...{ l, games, manage, reload }} />}
        {!l.onlyTeams && <Programs {...{ l, games, manage, reload, go }} />}
        {l.onlyTeams && manage && <section><div><button aria-haspopup="dialog" onClick={() => setPast(true)}>Past events</button></div></section>}
        {past && <PastEvents l={l} go={go} onClose={() => setPast(false)} />}
      </>}
      {tab === "options" && manage && <Options key={l.id} {...{ l, games, reload }} />}
      {tab === "record" && <Record l={l} />}
      {manage && <section><h2>Schedule</h2><p className="muted">{l.readAt ? `Last read ${moment(l.readAt)}. Cachearr reads it again every few hours.` : "Not read yet."}</p>
        <div className="buttons"><button disabled={act.busy} onClick={() => void act.run(async () => { await api("POST", `/api/sports/leagues/${id}/refresh`); await reload(); })}>Read it now</button><button className="danger" onClick={() => setLeaving(true)}>Stop following</button></div>{act.error && <Problem>{act.error}</Problem>}</section>}
      {leaving && <Confirm title={`Stop following ${l.name}?`} text={`Cachearr stops looking for its events${l.ready ? `, and deletes the links of the ${l.ready.toLocaleString()} it has` : ""}. Its scores start over if you follow it again. Nothing is deleted from your debrid account.`} action="Stop following"
        onConfirm={async () => { await api("DELETE", `/api/sports/leagues/${encodeURIComponent(id)}`); go("/sports/following"); }} onClose={() => setLeaving(false)} />}
    </>
  );
}

type Part = { l: League; games: boolean; manage: boolean; reload: () => Promise<unknown> };

function Teams({ l, games, manage, reload }: Part) {
  const fights = l.sport === "Combat", all = useApi<{ teams: Team[] }>(manage && !fights ? `/api/sports/choices?kind=league&id=${encodeURIComponent(l.id)}` : "");
  const act = useAction(), [name, setName] = useState(""), [leaving, setLeaving] = useState<Team>(), what = fights ? "fighter" : "team";
  const add = (t: Team) => act.run(async () => { await api("POST", `/api/sports/leagues/${l.id}/teams`, t); setName(""); await reload(); });
  const drop = async (t: Team) => { await api("DELETE", `/api/sports/leagues/${l.id}?team=${encodeURIComponent(t.id)}`); await reload(); };
  const rest = all.data?.teams.filter((t) => !l.teams.some((x) => x.id === t.id)) ?? [];
  if (fights && !l.teams.length && !l.onlyTeams) return null; // the whole league is followed
  return (
    <section><h2>{fights ? "Fighters You Follow" : "Teams You Follow"}</h2>
      {l.teams.length ? <ul className="chips">{l.teams.map((t) => <li key={t.id}>{t.name}{manage && !(l.onlyTeams && l.teams.length === 1) && <button aria-label={`Stop following ${t.name}`} disabled={act.busy} onClick={() => setLeaving(t)}>Remove</button>}</li>)}</ul>
        : <p className="muted">{l.every ? "You get every game." : "No teams yet, so regular games are skipped."}</p>}
      {manage && (fights ? <form className="search-line" onSubmit={(e) => { e.preventDefault(); if (name.trim()) void add({ id: "", name: name.trim(), kind: "fighter" }); }}><Input label="Add a fighter" value={name} onChange={setName} error={act.fields.team} help="Their full name, as it appears in the title of a fight." /><button disabled={act.busy}>Add</button></form>
        : <div className="narrow"><Choice label={`Add a ${what}`} value="" onChange={(id) => { const t = rest.find((x) => x.id === id); if (t) void add(t); }} options={[{ value: "", label: all.data ? "Choose a team" : "Getting the teams" }, ...rest.map((t) => ({ value: t.id, label: t.name }))]} /></div>)}
      {(act.error || (!fights && act.fields.team) || all.error) && <Problem>{act.error || act.fields.team || all.error}</Problem>}
      {games && <Broadcast {...{ l, games, manage, reload }} />}
      {leaving && <Confirm title={`Stop following ${leaving.name}?`} text="Games that only this team is in are no longer looked for. Files you already have stay." action="Stop following" onConfirm={() => drop(leaving)} onClose={() => setLeaving(undefined)} />}
    </section>
  );
}

const options = (l: League) => ({ profile: l.profile, length: l.length, highlights: l.highlights, keep: l.keep, lost: l.lost, feed: l.feed || "home", every: l.every, playoffs: l.playoffs, begin: "" });

function Broadcast({ l, manage, reload }: Part) {
  const act = useAction();
  return <div className="stack broadcast"><h3>Which Broadcast</h3>
    {manage && <div className="narrow"><Choice label="When both teams have one, prefer" value={l.feed || "home"} onChange={(feed) => void act.run(async () => { await api("PUT", `/api/sports/leagues/${l.id}`, { ...options(l), feed }); await reload(); })} options={[{ value: "home", label: "The home team's" }, { value: "away", label: "The away team's" }]} /></div>}
    <p className="overview">A team you follow always comes first: a game away from home still gets that team's own broadcast. If the one you'd like isn't out there, Cachearr takes what is. English comes first.</p>{act.error && <Problem>{act.error}</Problem>}</div>;
}

const settings = (p: Program) => ({ name: p.name, rule: p.rule, weekly: p.weekly, action: p.action, always: p.always, appears: p.appears, parts: p.parts });

function Programs({ l, games, manage, reload, go }: Part & { go: (p: string) => void }) {
  const [open, setOpen] = useState<Program>(), [adding, setAdding] = useState<Program | true>(), [past, setPast] = useState(false), [saved, setSaved] = useState(false);
  const act = useAction();
  const groups = useMemo(() => { const m = new Map<string, Program[]>(); for (const p of l.programs) m.set(p.heading, [...(m.get(p.heading) ?? []), p]); return [...m]; }, [l.programs]);
  const some: Action[] = games ? ["teams", "grab", "optional", "skip"] : ["grab", "optional", "skip"];
  const labels = choices(some).map((o) => (games && o.value === "grab" ? { ...o, label: "Grab all" } : o));
  const put = (list: Program[], x: Partial<Program>) => { setSaved(false); void act.run(async () => { for (const p of list) await api("PUT", `/api/sports/programs/${p.id}`, { ...settings(p), ...x }); setSaved(true); await reload(); }); };
  const pick = (label: string, list: Program[]) => { const now = list.every((p) => p.action === list[0]!.action) ? list[0]!.action : ""; return <select aria-label={label} value={now} disabled={act.busy} onChange={(e) => put(list, { action: e.target.value as Action })}>{!now && <option value="">Mixed</option>}{(labels.some((o) => o.value === now) || !now ? labels : choices([now, ...some])).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}</select>; };
  const table = (list: Program[]) => (
    <div className="scroll"><table className="sport-table programs"><thead><tr><th scope="col" style={{ width: "29%" }}>{games ? "Games" : "Program"}</th><th scope="col" style={{ width: "25%" }}>Confidence</th><th scope="col" style={{ width: "8%" }}>Ready</th><th scope="col" style={{ width: "18%" }}>Old events too</th><th scope="col" style={{ width: "20%" }}>What to do</th></tr></thead>
      <tbody>{list.map((p) => <tr key={p.id}><th scope="row">{manage ? <button className="linklike" aria-haspopup="dialog" onClick={() => setOpen(p)}>{p.name}</button> : <strong>{p.name}</strong>}<span className="muted">{p.example || "No events yet"}</span></th><td className="c"><Confidence id={p.id} low={p.score} /></td><td className="n">{p.ready.toLocaleString()}</td>
        <td className="a">{manage ? <Check label="Always search" checked={p.always} disabled={act.busy} onChange={(always) => put([p], { always })} /> : p.always ? "Always searched" : ""}</td><td className="w">{manage ? pick(`What to do with ${p.name}`, [p]) : actions[p.action]}</td></tr>)}</tbody></table></div>
  );
  if (!l.programs.length) return <section><h2>What to Grab</h2><p className="muted">{l.readAt ? "Its schedule has no events yet." : "The programs appear once the schedule has been read."}</p></section>;
  return (
    <section><h2>What to Grab</h2>
      <div className="between"><p className="muted">Cachearr sorted these by name. {manage && "Change any of them, or add your own. Choose a name for more options."}</p>{manage && <div className="buttons"><button aria-haspopup="dialog" onClick={() => setAdding(true)}>Define a program</button><button aria-haspopup="dialog" onClick={() => setPast(true)}>Past events</button></div>}</div>
      <p role="status" aria-live="polite">{act.busy ? <><span className="spinner" aria-hidden="true" />Saving.</> : saved && <span className="status ok">Saved</span>}</p>{act.error && <Problem>{act.error}</Problem>}
      <div className="stack">{groups.map(([name, list]) => {
        const small = groups.length === 1 || list.length <= 6;
        return <div className="program-group" key={name}>{(name || groups.length > 1) && <div className="between"><div><h3>{name || "Programs"}</h3><p className="muted">{list.length === 1 ? "1 program" : `${list.length} programs`}, {list.reduce((n, p) => n + p.ready, 0).toLocaleString()} ready</p></div>{manage && list.length > 1 && pick(`What to do with ${name || "all programs"}`, list)}</div>}
          {small ? table(list) : <details><summary>Show all {list.length}</summary>{table(list)}</details>}</div>;
      })}</div>
      <p className="muted">Always search keeps a program's older events too{l.sport === "Combat" && ", except those in the Archives"}. Without it, Cachearr stops replacing a lost file {l.lost > 0 ? `${l.lost} days after the event` : "some time after the event, as chosen in Settings"}.</p>
      {open && <ProgramDialog p={l.programs.find((p) => p.id === open.id) ?? open} busy={act.busy} error={act.error} onPut={(x) => put([open], x)} onEdit={() => { setAdding(open); setOpen(undefined); }} reload={reload} onClose={() => setOpen(undefined)} />}
      {past && <PastEvents l={l} go={go} onClose={() => setPast(false)} />}
      {adding && <Builder l={l} p={adding === true ? undefined : adding} onDone={reload} onClose={() => setAdding(undefined)} />}
    </section>
  );
}

function ProgramDialog({ p, busy, error, onPut, onEdit, reload, onClose }: { p: Program; busy: boolean; error: string; onPut: (x: Partial<Program>) => void; onEdit: () => void; reload: () => Promise<unknown>; onClose: () => void }) {
  const [turn, setTurn] = useState<Program["appears"]>(), [drop, setDrop] = useState(false), [logo, setLogo] = useState(0), [own, setOwn] = useState(false);
  return (
    <Dialog wide title={p.name} onClose={onClose}>
      <div className="stack">
        <p className="muted">{p.events.toLocaleString()} {p.events === 1 ? "event" : "events"} in the schedule, {p.ready.toLocaleString()} ready.</p>
        <Choice label="Appears in your media server as" value={turn ?? p.appears} onChange={(x) => setTurn(x === p.appears ? undefined : x as Program["appears"])} options={[{ value: "movie", label: "Movies, one for each event" }, { value: "show", label: "A TV show" }]} />
        {turn && <div className="doubt"><p><strong>Its files move to another folder.</strong> Your media server sees them as new, so what you've watched of {p.ready === 1 ? "it" : "them"} there may show as unwatched. Your history in Cachearr stays.</p><div className="buttons"><button disabled={busy} className="primary" onClick={() => { onPut({ appears: turn }); setTurn(undefined); }}>Change it</button><button onClick={() => setTurn(undefined)}>Cancel</button></div></div>}
        {p.cards && <Choice label="Fight cards appear as" value={p.parts} onChange={(parts) => onPut({ parts })} options={[{ value: "", label: "As chosen in Settings" }, { value: "three", label: "Separate events" }, { value: "one", label: "One event in parts" }]} />}
        <div><h3>Logo</h3><p className="muted">Used where an event has no picture of its own.</p><div className="logo-line"><img key={logo} src={art("logo", p.id, `?v=${logo}`)} alt="" onError={(e) => { e.currentTarget.hidden = true; }} /><PictureButton id={p.id} own={own} label="logo" onDone={() => { setLogo(Date.now()); setOwn(true); void reload(); }} /></div></div>
      </div>
      {error && <Problem>{error}</Problem>}
      <div className="buttons"><button className="primary" onClick={onClose}>Close</button>{p.own && <><button onClick={onEdit}>Change its words</button><button className="danger" onClick={() => setDrop(true)}>Delete program</button></>}</div>
      {drop && <Confirm title={`Delete ${p.name}?`} text="Its events go back to the programs Cachearr would have put them in. Files stay if those programs are on." action="Delete program" onConfirm={async () => { await api("DELETE", `/api/sports/programs/${p.id}`); await reload(); onClose(); }} onClose={() => setDrop(false)} />}
    </Dialog>
  );
}

// What's over already, 50 at a time, so one event can be had without following everything from back then.
function PastEvents({ l, go, onClose }: { l: League; go: (p: string) => void; onClose: () => void }) {
  const [pages, setPages] = useState(1), [text, setText] = useState(""), [q, setQ] = useState(""), act = useAction(), old = `/sports/archives?league=${encodeURIComponent(l.id)}`;
  useEffect(() => { const t = setTimeout(() => { setQ(text.trim()); setPages(1); }, 250); return () => clearTimeout(t); }, [text]);
  const { data, error } = useApi<Listing>(`/api/sports/events?${new URLSearchParams({ view: "past", league: l.id, q, pages: String(pages) })}`, "sports");
  const get = (e: SportEvent) => act.run(() => api("POST", `/api/sports/events/${e.id}/search`, { hash: "" }));
  return (
    <Dialog wide read title={`Past Events of ${l.name}`} onClose={onClose}>
      <div className="stack"><p className="muted">Choose Get for any event you want. Cachearr looks for that one only.{l.sport === "Combat" && <> Events from more than five years ago are in the <a href={old} onClick={follow(old, go)}>Archives</a>.</>}</p>
        <Input label="Find an event" type="search" value={text} onChange={setText} />
        {(error || act.error) && <Problem>{error || act.error}</Problem>}
        {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Loading.</p>}
        {data && inDays(data.events).map((d) => <Fragment key={d.day}><h3>{longDay(d.day)}{d.day.slice(0, 4) !== String(new Date().getFullYear()) ? "" : `, ${d.day.slice(0, 4)}`}</h3>
          <ul className="rows">{d.events.map((e) => { const to = `/sports/events/${e.id}`, [word, tone] = stateOf(e); return <li key={e.id}><div><a href={to} onClick={follow(to, go)}><strong>{e.name}</strong></a>{e.program && e.program !== l.name && <p className="muted">{e.program}</p>}<div role="status">{e.status === "working" ? <p><span className="spinner" aria-hidden="true" />{e.note || "Searching."}</p> : e.searchedAt > 0 && e.status !== "available" && e.note && <p>{e.note}</p>}</div></div>
            {e.status === "skipped" || e.status === "stopped" ? <div className="buttons"><button aria-label={`Get ${e.name}`} disabled={act.busy} onClick={() => get(e)}>{e.searchedAt > 0 ? "Try again" : "Get"}</button></div> : <span className={`status ${tone}`}>{word}</span>}</li>; })}</ul></Fragment>)}
        {data && (data.more ? <div><button onClick={() => setPages(pages + 1)}>More</button></div> : <p className="muted">{q ? !data.total && "Nothing here matches." : data.total ? "That's the oldest in this list." : "Nothing in its schedule is over yet."}</p>)}</div>
    </Dialog>
  );
}

// Makes a program of one's own: click the words its events share, and see at once which events match.
function Builder({ l, p, onDone, onClose }: { l: League; p?: Program; onDone: () => Promise<unknown>; onClose: () => void }) {
  const [first = "", out = ""] = p?.rule.split("\n") ?? [];
  const [name, setName] = useState(p?.name ?? ""), [leave, setLeave] = useState(out), [rx, setRx] = useState(first);
  const [sample, setSample] = useState(""), [on, setOn] = useState<ReadonlySet<number>>(new Set()), [weekly, setWeekly] = useState(p?.weekly ?? false), [appears, setAppears] = useState(p?.appears ?? "movie");
  const act = useAction(), all = useApi<{ names: { name: string; fits: boolean }[] }>(`/api/sports/leagues/${l.id}/try?rule=`);
  const real = sample || all.data?.names[0]?.name || "", regex = rx || ruleFor(real, on), rule = regex && regex + (leave.trim() ? `\n${leave.trim()}` : "");
  const [asked, setAsked] = useState(rule);
  useEffect(() => { const t = setTimeout(() => setAsked(rule), 250); return () => clearTimeout(t); }, [rule]);
  const hits = useApi<{ names: { name: string; fits: boolean }[]; count: number }>(asked ? `/api/sports/leagues/${l.id}/try?rule=${encodeURIComponent(asked)}` : "");
  const list = asked ? hits.data?.names : all.data?.names, count = asked ? hits.data?.count ?? 0 : 0;
  const send = () => act.run(async () => {
    const body = { ...(p ? settings(p) : { action: "grab", always: false, parts: "" }), name, rule, weekly, appears };
    await (p ? api("PUT", `/api/sports/programs/${p.id}`, body) : api("POST", `/api/sports/leagues/${l.id}/programs`, body));
    await onDone(); onClose();
  });
  const samples = [...new Set([real, ...(all.data?.names.map((x) => x.name) ?? [])])].filter(Boolean);
  return (
    <Dialog wide title={p ? `Change ${p.name}` : "Define a Program"} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); void send(); }}><div className="stack">
        <Input label="Name" value={name} onChange={setName} error={act.fields.name} autoFocus />
        <Choice label="Start from a real event" value={real} onChange={(x) => { setSample(x); setOn(new Set()); setRx(""); }} options={samples.map((x) => ({ value: x, label: x }))} />
        <div className="stack tight"><strong id="own-words">Click the words that every event of this program has</strong><div className="own-words" role="group" aria-labelledby="own-words">{real.split(/\s+/).filter(Boolean).map((w, n) => <button type="button" key={n} aria-pressed={!rx && on.has(n)} onClick={() => { const next = new Set(rx ? [] : on); if (next.has(n)) next.delete(n); else next.add(n); setOn(next); setRx(""); }}>{w}</button>)}</div></div>
        <Input label="Leave out events with these words" value={leave} onChange={setLeave} help="Separate them with commas." />
        <div className="two-columns">
          <Choice label="This program is" value={weekly ? "weekly" : "events"} onChange={(x) => { setWeekly(x === "weekly"); setAppears(x === "weekly" ? "show" : "movie"); }} options={[{ value: "events", label: "Events, a few times a year" }, { value: "weekly", label: "A show, week after week" }]} />
          <Choice label="Appears in your media server as" value={appears} onChange={(x) => setAppears(x as Program["appears"])} options={[{ value: "movie", label: "Movies" }, { value: "show", label: "A TV show" }]} />
        </div>
        <div><h3 role="status">{asked ? `${count.toLocaleString()} ${count === 1 ? "event matches" : "events match"}` : "Click a word to see what matches"}</h3>
          <ul className="rows trial">{list?.map((x, n) => <li key={n}><span>{x.name}</span><span className={`status ${x.fits ? "ok" : "unknown"}`}>{x.fits ? "Matches" : "Left out"}</span></li>)}</ul></div>
        <details open={!!first || undefined}><summary>Use a RegEx instead</summary><Input label="RegEx" value={regex} onChange={setRx} error={act.fields.rule || (asked && hits.error) || undefined} help="For names that words alone can't describe." /></details>
      </div>
      {act.error && <Problem>{act.error}</Problem>}
      <div className="buttons"><button type="submit" className="primary" disabled={act.busy || !rule}>{act.busy ? "Saving…" : p ? "Save" : "Save program"}</button><button type="button" onClick={onClose}>Cancel</button></div></form>
    </Dialog>
  );
}

// A quality, with the choice of whatever it's part of.
export function OwnQuality({ value, usual, onChange, error, disabled }: { value: string; usual: string; onChange: (v: string) => void; error?: string; disabled?: boolean }) {
  const { data } = useApi<Profile[]>("/api/profiles", "profiles");
  return <fieldset className="bare" disabled={disabled}><Choice label="Quality" value={value} onChange={onChange} error={error} options={[{ value: "", label: usual }, ...(data?.map((p) => ({ value: p.id, label: p.name })) ?? (value ? [{ value, label: "" }] : []))]} help={data?.find((p) => p.id === value)?.description} /></fieldset>;
}

function Options({ l, games, reload }: Omit<Part, "manage">) {
  const from = () => ({ ...options(l), keep: l.keep < 0 ? "" : String(l.keep), lost: l.lost < 0 ? "" : String(l.lost) });
  const [v, setV] = useState(from), [kept, setKept] = useState(from), [saved, setSaved] = useState(false);
  const act = useAction(), set = (x: Partial<typeof v>) => setV({ ...v, ...x }), dirty = !same(v, kept);
  const save = () => act.run(async () => { await api("PUT", `/api/sports/leagues/${encodeURIComponent(l.id)}`, { ...v, keep: v.keep === "" ? -1 : Number(v.keep), lost: v.lost === "" ? -1 : Number(v.lost) }); setV({ ...v, begin: "" }); setKept({ ...v, begin: "" }); setSaved(true); await reload(); });
  useUnsaved(dirty, save);
  return (
    <section><h2>Options</h2>
      <form className="stack" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <div className="two-columns">
          <Choice label="Start with" value={v.begin} onChange={(begin) => set({ begin })} error={act.fields.begin} options={[{ value: "", label: "No change" }, ...starts]} />
          <OwnQuality value={v.profile} usual="As chosen in Settings" onChange={(profile) => set({ profile })} error={act.fields.profile} />
          <Choice label="Length" value={v.length} onChange={(length) => set({ length })} options={lengths} error={act.fields.length} />
          <Input label="Remove after this many days" type="number" value={v.keep} onChange={(keep) => set({ keep })} error={act.fields.keep} help="0 keeps everything. Empty uses the number in Settings. Events marked Always search stay." />
          <Input label="Replace lost files for this many days" type="number" value={v.lost} onChange={(lost) => set({ lost })} error={act.fields.lost} help="Counted from the day of the event. Empty uses the number in Settings." />
        </div>
        {games && !l.onlyTeams && <div className="checks"><Check label="Get every game, whoever plays" checked={v.every} onChange={(every) => set({ every })} />{v.every && <p className="status warning">That can be thousands of games a season.</p>}<Check label="Get every playoff game, whoever plays" checked={v.playoffs} onChange={(playoffs) => set({ playoffs })} /></div>}
        <div><Check label="Also highlights" checked={v.highlights} onChange={(highlights) => set({ highlights })} /><p className="help">Short versions of the events you grab, kept beside the full ones. They never replace the full event or stop the search for it.</p></div>
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
    </section>
  );
}

function Record({ l }: { l: League }) {
  const on = l.programs.filter((p) => p.action === "grab" || p.action === "teams"), list = on.length ? on : l.programs;
  const [id, setId] = useState(list[0]?.id ?? "");
  const { data: w } = useApi<Why>(id ? `/api/sports/confidence/${id}` : "", "sports");
  if (!list.length) return <section><p className="muted">Scores appear once the schedule has been read.</p></section>;
  return (
    <section><div className="narrow"><Choice label="Program" value={id} onChange={setId} options={list.map((p) => ({ value: p.id, label: p.name }))} /></div>
      {w?.id === id && <><p className="conf"><Meter low={w.low} high={w.high} /></p><Reasons w={w} /></>}
      <p className="overview">{aboutScores}</p>
    </section>
  );
}

type Game = { key: string; season: "summer" | "winter"; sport: string; name: string; note: string; games: Record<string, number>; mixed: boolean; only: string; listed: boolean; on: boolean; who: string; with: boolean; medals: boolean; highlights: boolean };

export function Olympics({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error, reload } = useApi<Game[]>("/api/sports/olympics", "sports"), mine = useApi<League[]>("/api/sports", "sports");
  const [season, setSeason] = useState("summer"), [q, setQ] = useState(""), [stop, setStop] = useState<Game>(), act = useAction(), manage = can(me, "library.manage");
  useEffect(() => { document.title = "Olympics · Cachearr"; }, []);
  const year = season === "summer" ? "2028" : "2030", list = data?.filter((g) => g.season === season && year in g.games && has(`${g.sport} ${g.name}`, q)) ?? [];
  const put = (g: Game, x: Partial<Game>) => act.run(async () => { const y = { ...g, ...x }; await api("PUT", "/api/sports/olympics", { key: y.key, on: y.on, who: y.who, with: y.with, medals: y.medals, highlights: y.highlights }); await reload(); });
  const league = (g: Game) => mine.data?.find((l) => l.id === g.key);
  const n = data?.filter((g) => g.on).length ?? 0;
  return (
    <>
      <a className="back" href="/sports/following" onClick={follow("/sports/following", go)}>Back to Following</a>
      <header className="head"><div><h1>Olympics</h1><p>Subscribe to the sports you like. Cachearr gets them at every Games.</p></div></header>
      {error && <Problem>{error}</Problem>}{act.error && <Problem>{act.error}</Problem>}
      <div className="sport-bar"><Segments label="Games" value={season} onChange={setSeason} options={[{ value: "summer", label: "Summer" }, { value: "winter", label: "Winter" }]} /><Input label="Find a sport" type="search" value={q} onChange={setQ} /></div>
      <p><strong>{season === "summer" ? "Los Angeles 2028, July 14 to 30" : "French Alps 2030, February 1 to 17"}</strong> <span className="muted" role="status">{n === 1 ? "1 subscription" : `${n} subscriptions`}, summer and winter together.</span></p>
      <div className="scroll"><table className="sport-table olympics"><thead><tr><th scope="col" style={{ width: "44%" }}>Sport</th><th scope="col" style={{ width: "16%" }}>Medal events</th><th scope="col" style={{ width: "40%" }}>Your choice</th></tr></thead><tbody>{list.map((g) => {
        const l = league(g);
        return <tr key={g.key}><th scope="row"><strong>{g.name}</strong>{g.sport !== g.name && <span className="muted">{g.sport}</span>}{g.note && <span className="muted">{g.note}</span>}{l && g.on && <Confidence id={l.id} low={l.low} high={l.high} />}</th><td>{(g.games[year] ?? 0) > 0 ? `${g.games[year]} ${g.games[year] === 1 ? "medal" : "medals"}` : "Not decided yet"}</td>
          <td>{!g.listed ? <span className="muted">Not in the schedules yet</span> : !manage ? (g.on ? "Subscribed" : "") : <div className="stack tight"><Check label="Subscribe" checked={g.on} disabled={act.busy} onChange={(on) => (on ? void put(g, { on }) : setStop(g))} />
            {g.on && <>{!g.only && <select aria-label={`Men's or women's ${g.name}`} disabled={act.busy} value={g.who} onChange={(e) => void put(g, { who: e.target.value })}><option value="all">Men's and women's</option><option value="men">Men's only</option><option value="women">Women's only</option></select>}
              <select aria-label={`Events of ${g.name}`} disabled={act.busy} value={g.medals ? "medals" : "all"} onChange={(e) => void put(g, { medals: e.target.value === "medals" })}><option value="all">All events</option><option value="medals">Medal rounds only</option></select>
              {g.mixed && g.who !== "all" && <Check label="Include mixed events" checked={g.with} disabled={act.busy} onChange={(x) => void put(g, { with: x })} />}
              <Check label="Also highlights" checked={g.highlights} disabled={act.busy} onChange={(highlights) => void put(g, { highlights })} /></>}</div>}</td></tr>;
      })}</tbody></table></div>
      {data && !list.length && <p className="muted">Nothing matches.</p>}
      {stop && <Confirm title={`Stop getting ${stop.name}?`} text="Cachearr stops looking for its events, and deletes the links of those it has. Nothing is deleted from your debrid account." action="Stop getting it" onConfirm={async () => { await api("PUT", "/api/sports/olympics", { key: stop.key, on: false, who: stop.who, with: stop.with, medals: stop.medals, highlights: stop.highlights }); await reload(); }} onClose={() => setStop(undefined)} />}
    </>
  );
}
