import { useEffect, useState } from "react";
import { api, message, useApi, type LibrarySettings } from "./api";
import { Choice, Confirm, follow, Input, moment, Problem } from "./ui";
import { address, any, asked, byDay, called, hours, inBar, plural, readFilter, remark, runs, scale, spans, type Bar, type Filter, type History, type Span, type Viewing } from "./viewing";
import { listed, when } from "./words";

const at = (day: string, o: Intl.DateTimeFormatOptions) => new Date(day + "T00:00:00").toLocaleDateString(undefined, o);
const clock = (s: number) => new Date(s * 1000).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });
const Swatch = ({ kind }: { kind: Viewing["kind"] }) => <span className={`swatch ${{ movie: "film", episode: "tv", sport: "play" }[kind]}`} aria-hidden="true" />;

export function sentText(s: Viewing["sends"][number]): [string, string] {
  if (s.state === "sent") return [`Sent ${when(s.at)}`, "ok"];
  if (s.state === "unknown") return [s.text || "It doesn't have this title", "unknown"];
  return s.trouble ? [`${s.trouble} Cachearr tries again soon.`, "warning"] : ["Waiting to be sent", "unknown"];
}

export function RemoveViewing({ v, onDone, onClose }: { v: Viewing; onDone: () => Promise<unknown>; onClose: () => void }) {
  return <Confirm title={`Remove ${called(v)} from your history?`} text="It no longer counts in your viewing. Removing it here doesn't remove it from your trackers or your media server." action="Remove from history" onClose={onClose}
    onConfirm={async () => { await api("DELETE", `/api/me/viewings/${v.id}`); await onDone(); }} />;
}

function Details({ v, go, onRemove }: { v: Viewing; go: (p: string) => void; onRemove: () => void }) {
  const { data: before } = useApi<{ at: number; server: string; byHand: boolean }[]>(v.finished ? `/api/me/viewings/${v.id}/before` : "", "viewing");
  const day = v.at ? moment(v.at) : "The media server didn't say when";
  const to = v.library && "/" + v.library.replace(/^sports\//, "sports/events/") + (v.kind === "episode" ? `?episode=${v.season}x${v.number}` : "");
  const rows: [string, string, string?][] = [
    [v.byHand && v.at ? "Marked by hand" : v.byHand ? "Watched" : v.finished ? "Finished" : "Stopped", day],
    ...(v.kind === "episode" && v.episode ? [["Episode", v.episode] as [string, string]] : []),
    ...(v.byHand ? [] : [[v.measured ? "Watched for" : v.finished ? "Running time" : "Watched for", v.seconds > 0 ? `${v.measured || v.finished ? "" : "About "}${runs(v.seconds)}` : v.length > 0 && v.finished ? runs(v.length) : "Not known"] as [string, string]]),
    ...(!v.finished && v.length > 0 ? [["Got to", `${runs(v.position)} of ${runs(v.length)}`] as [string, string]] : []),
    ["Server", v.server],
    ...(v.device ? [["Device", v.device] as [string, string]] : []),
    ...(before?.length ? [["Before this", before.map((b) => `${b.at ? moment(b.at) : "At an unknown time"}, ${b.byHand && b.at ? "marked by hand" : `on ${b.server}`}`).join("; ")] as [string, string]] : []),
    ...v.sends.map((s): [string, string, string] => [s.name, ...sentText(s)]),
  ];
  return (
    <div className="viewing-more">
      <dl>{rows.map(([k, x, tone], n) => <div key={k + n}><dt>{k}</dt><dd>{tone ? <span className={`status ${tone}`}>{x}</span> : x}</dd></div>)}</dl>
      <div className="buttons">{to && <button onClick={() => go(to)}>{{ movie: "Open movie", episode: "Open show", sport: "Open event" }[v.kind]}</button>}<button onClick={onRemove}>Remove from history</button></div>
      <p className="muted">{v.kind === "sport" ? "Sports stay in Cachearr. They're never sent to your trackers." : "Removing it here doesn't remove it from your trackers."}</p>
    </div>
  );
}

function Row({ v, go, onRemove }: { v: Viewing; go: (p: string) => void; onRemove: () => void }) {
  const [open, setOpen] = useState(false);
  const note = remark(v);
  return (
    <li>
      <button className="viewing" aria-expanded={open} onClick={() => setOpen(!open)}>
        <span><Swatch kind={v.kind} />{called(v)}{note && <span className="muted"> {note}</span>}</span>
        <span className="muted">{v.server}{v.at > 0 && `, ${clock(v.at)}`}</span>
      </button>
      {open && <Details v={v} go={go} onRemove={onRemove} />}
    </li>
  );
}

export function WatchHistory({ go }: { go: (p: string) => void }) {
  const [f, setF] = useState(() => readFilter(location.search));
  const [q, setQ] = useState(f.q); // what the list shows, a moment after typing
  useEffect(() => { const t = setTimeout(() => setQ(f.q), 250); return () => clearTimeout(t); }, [f.q]);
  const path = asked({ ...f, q });
  const { data, error, reload } = useApi<History>(path, "viewing");
  const sports = !!useApi<LibrarySettings>("/api/settings/library", "integrations").data?.sportsOn;
  const [older, setOlder] = useState<{ path: string; items: Viewing[]; more: boolean }>();
  const [busy, setBusy] = useState(false), [failed, setFailed] = useState("");
  const [removing, setRemoving] = useState<Viewing>();
  const set = (x: Partial<Filter>) => { const next = { ...f, ...x }; setF(next); history.replaceState(null, "", address(next)); };
  const rest = older?.path === path ? older : undefined;
  const seen = new Set(data?.items.map((v) => v.id));
  const items = [...(data?.items ?? []), ...(rest?.items.filter((v) => !seen.has(v.id)) ?? [])], more = rest ? rest.more : data?.more;
  const filtered = Object.values(f).some(Boolean);
  const next = async () => {
    setBusy(true); setFailed("");
    try {
      const h = await api<History>("GET", `${path}${path.includes("?") ? "&" : "?"}skip=${items.length}`);
      setOlder({ path, items: [...(rest?.items ?? []), ...h.items], more: h.more });
    } catch (e) { setFailed(message(e)); } finally { setBusy(false); }
  };
  const drop = async () => { if (rest && removing) setOlder({ ...rest, items: rest.items.filter((v) => v.id !== removing.id) }); await reload(); };
  const pick = (all: string, list: string[], now: string) => [{ value: "", label: all }, ...[...new Set(now ? [...list, now] : list)].map((x) => ({ value: x, label: x }))];
  return (
    <>
      <header className="head"><div><h1>Watch History</h1><p>Everything you've watched on the media servers linked to you. Only you can see this.</p></div></header>
      {error && <Problem>{error}</Problem>}
      {data && !data.on && <section className="setup"><h2>Your watch history is off</h2><p>{data.items.length || filtered ? "Nothing new is added. " : ""}Turn it on in My Profile, under Tracking.</p><button onClick={() => go("/profile/tracking")}>Open Tracking</button></section>}
      {data?.on && !items.length && !filtered && <div className="empty"><h2>Nothing here yet</h2><p>What you watch appears here a little later, once an admin has linked your accounts on the media servers.</p><button onClick={() => go("/profile/tracking")}>Open Tracking</button></div>}
      {data && (items.length > 0 || filtered) && <>
        <section className="browse" aria-label="Search and filter your watch history">
          <div className="filters">
            <Input label="Search your history" type="search" value={f.q} onChange={(x) => set({ q: x })} />
            <Choice label="When" value={f.when} onChange={(x) => set({ when: x as Filter["when"], from: "", to: "" })} options={[{ value: "", label: "Any time" }, { value: "today", label: "Today" }, ...spans, { value: "own", label: "Days I choose" }]} />
            {f.when === "own" && <><Input label="From" type="date" value={f.from} onChange={(from) => set({ from })} /><Input label="Until" type="date" value={f.to} onChange={(to) => set({ to })} /></>}
            <Choice label="Kind" value={f.kind} onChange={(kind) => set({ kind, show: "", sport: "" })} options={[{ value: "", label: sports ? "All" : "Movies and TV" }, { value: "movie", label: "Movies" }, { value: "episode", label: "TV shows" }, ...(sports ? [{ value: "sport", label: "Sports" }] : [])]} />
            {(!f.kind || f.kind === "episode") && <Choice label="Show" value={f.show} onChange={(show) => set({ show, sport: "" })} options={pick("Every show", data.shows, f.show)} />}
            {sports && (!f.kind || f.kind === "sport") && <Choice label="Sport" value={f.sport} onChange={(sport) => set({ sport, show: "" })} options={pick("Every sport", data.sports, f.sport)} />}
            <Choice label="Server" value={f.server} onChange={(server) => set({ server })} options={pick("Every server", data.servers, f.server)} />
          </div>
          <div className="browse-count">
            {filtered && <button onClick={() => set(any)}>Clear filters</button>}
            <p role="status" className="muted">{items.length ? `${plural(data.movies, "movie")}, ${plural(data.episodes, "episode")}, ${sports || data.events ? `${plural(data.events, "sports event")}, ` : ""}about ${hours(data.seconds)}` : "Nothing matches."}</p>
          </div>
        </section>
        {byDay(items).map((g) => (
          <section className="viewing-day" key={g.day}>
            <h2>{g.day ? at(g.day, { weekday: "long", year: g.day.slice(0, 4) === String(new Date().getFullYear()) ? undefined : "numeric", month: "long", day: "numeric" }) : "Date Unknown"}</h2>
            <ul className="viewings">{g.items.map((v) => <Row key={v.id} v={v} go={go} onRemove={() => setRemoving(v)} />)}</ul>
          </section>
        ))}
        {more && <button disabled={busy} onClick={() => void next()}>{busy ? "Loading…" : "Show more"}</button>}
        {failed && <Problem>{failed}</Problem>}
      </>}
      {removing && <RemoveViewing v={removing} onDone={drop} onClose={() => setRemoving(undefined)} />}
    </>
  );
}

type Chart = { on: boolean; linked: boolean; span: Span; bars: Bar[]; shows: { name: string; count: number }[]; servers: { name: string; count: number }[]; places: string[] };

// What someone watched lately, on Home. It's only there for people who keep a history.
export function YourViewing({ go }: { go: (p: string) => void }) {
  const [span, setSpan] = useState<Span>("days");
  const { data, error } = useApi<Chart>(`/api/me/viewing?span=${span}`, "viewing");
  const [on, setOn] = useState<number>();
  if (error) return <Problem>{error}</Problem>;
  if (!data?.on) return null;
  const about = spans.find((s) => s.value === data.span)!, bars = data.bars;
  const played = bars.some((b) => b.sports || b.sportTime);
  const sum = (k: "movieTime" | "episodeTime" | "sportTime" | "movies" | "episodes" | "sports") => bars.reduce((n, b) => n + b[k], 0);
  const time = sum("movieTime") + sum("episodeTime") + sum("sportTime"), { top, step } = scale(Math.max(...bars.flatMap((b) => [b.movieTime, b.episodeTime, b.sportTime])));
  const name = (b: Bar) => data.span === "days" ? at(b.from, { weekday: "long", month: "short", day: "numeric" }) : data.span === "weeks" ? `${at(b.from, { month: "short", day: "numeric" })} to ${at(b.to, { month: "short", day: "numeric" })}` : at(b.from, { month: "long", year: "numeric" });
  const short = (b: Bar) => at(b.from, data.span === "days" ? { weekday: "short" } : data.span === "weeks" ? { month: "short", day: "numeric" } : { month: "short" });
  const link = (f: Partial<Filter>) => { const to = address(f); return { href: to, onClick: follow(to, go) }; };
  const near = on === undefined ? undefined : bars[on];
  const list = (title: string, rows: Chart["shows"], one: string, f: (name: string) => Partial<Filter>) => rows.length > 0 && (
    <div><h3>{title}</h3><ul className="rows counts">{rows.map((r) => <li key={r.name}><a {...link({ ...f(r.name), when: data.span })}><span>{r.name}</span><span className="muted">{plural(r.count, one)}</span></a></li>)}</ul></div>
  );
  return (
    <section className="your-viewing">
      <div className="viewing-head"><div><h2>Your Viewing</h2><p className="muted">{data.linked ? `From ${listed(data.places)}. Choose anything to see it in Watch History. Only you can see this.` : "No media server account is linked to you yet. Ask an admin."}</p></div>
        <Choice label="Time" value={span} onChange={(x) => { setSpan(x as Span); setOn(undefined); }} options={spans} /></div>
      <ul className="tiles">
        <li><a {...link({ when: data.span })}><span className="muted">Total, about</span><strong>{hours(time)}</strong></a></li>
        <li><a {...link({ when: data.span, kind: "movie" })}><span className="muted">Movies</span><strong>{sum("movies")}</strong><span className="muted">{hours(sum("movieTime"))}</span></a></li>
        <li><a {...link({ when: data.span, kind: "episode" })}><span className="muted">Episodes</span><strong>{sum("episodes")}</strong><span className="muted">{hours(sum("episodeTime"))}</span></a></li>
        {played && <li><a {...link({ when: data.span, kind: "sport" })}><span className="muted">Sports</span><strong>{sum("sports")}</strong><span className="muted">{hours(sum("sportTime"))}</span></a></li>}
        <li><div><span className="muted">{about.average}</span><strong>{hours(time / bars.length)}</strong></div></li>
      </ul>
      <figure className="viewing-chart" onPointerLeave={() => setOn(undefined)}>
        <figcaption><span>{about.each}</span><span><Swatch kind="movie" />Movies <Swatch kind="episode" />TV shows{played && <> <Swatch kind="sport" />Sports</>}</span></figcaption>
        <div className="columns">
          {Array.from({ length: Math.round(top / step) + 1 }, (_, n) => <span key={n} aria-hidden="true" className="level" style={{ bottom: `${((n * step) / top) * 100}%` }}><span>{n * step} h</span></span>)}
          <ol>{bars.map((b, n) => (
            <li key={b.from} className={n === on ? "on" : undefined} onPointerEnter={() => setOn(n)}>
              {(["movie", "episode", "sport"] as const).map((k) => { const t = b[`${k}Time`], c = { movie: b.movies, episode: b.episodes, sport: b.sports }[k]; return (t > 0 || c > 0) && <a key={k} {...link({ kind: k, when: "own", from: b.from, to: b.to })} onFocus={() => setOn(n)} className={{ movie: "film", episode: "tv", sport: "play" }[k]} style={{ height: `${(t / 3600 / top) * 100}%` }} aria-label={`${name(b)}: ${plural(c, k === "sport" ? "sports event" : k)}, ${hours(t)}`} />; })}
            </li>
          ))}</ol>
        </div>
        <div className="column-names" aria-hidden="true">{bars.map((b) => <span key={b.from}>{short(b)}</span>)}</div>
        <p className="muted" aria-hidden="true">{near ? `${name(near)}: ${inBar(near)}` : "Point at a bar for its numbers."}</p>
      </figure>
      <div className="viewing-lists">
        {list("Most Watched Shows", data.shows, "episode", (show) => ({ show }))}
        {list("Where You Watched", data.servers, "title", (server) => ({ server }))}
      </div>
    </section>
  );
}
