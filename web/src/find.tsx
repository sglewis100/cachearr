import { useEffect, useState } from "react";
import { api, ApiError, message, type Point } from "./api";
import { age, anyFind, clash, type Lengths, type Matched, runs, sharing, shortNames, sift, tooOld, twiceText } from "./match";
import { WrongBackups } from "./wrong";
import { Check, Choice, Dialog, Input, moment, Problem, useAction } from "./ui";
import { gb, Points } from "./movies";

type Row = { key: number; title: string; indexer: string; size: number; score: number; points: Point[]; service: string; untried?: string; reason: string; covers: string; state: "cached" | "untried" | "own" | "unchecked" | "uncached"; usenet: boolean; seeders: number; posted: number; current: boolean; extent: string; seasons: number[]; checked: boolean; tried: { triedAt: number; why: string; until: number } | null };
type Opened = Lengths & { key: number; title: string; where: string; added: boolean; files: Matched[]; byNumber?: Matched[]; times: "ask" | "reading" | "ready" };
type Find = { id: string; words: string; working: "" | "search" | "open" | "times" | "use"; progress: string; error: string; results: Row[]; opened: Opened | null; done: { linked: number; failed: { name: string; reason: string }[]; wrong: number[] } | null };
type Season = { number: number; episodes: { number: number; title: string }[] };
type Kind = "movies" | "shows";
type Props = { kind: Kind; id: string; title: string; words: string; season?: number; seasons?: Season[]; disabled?: boolean; reload: () => Promise<unknown> };

const two = (n: number) => String(n).padStart(2, "0");
const code = (season: number, list: number[]) => `S${two(season)}${list.map((n) => `E${two(n)}`).join("")}`;

// A search where a person sees everything the indexers have, and says what each file is.
export function Interactive(p: Props) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button aria-haspopup="dialog" disabled={p.disabled} onClick={() => setOpen(true)}>Interactive search</button>
      {open && <Finder {...p} onClose={() => { setOpen(false); void p.reload(); }} />}
    </>
  );
}

function Finder({ kind, id, title, words: start, season = 0, seasons = [], reload, onClose }: Props & { onClose: () => void }) {
  const [words, setWords] = useState(start);
  const [find, setFind] = useState<Find>();
  const [lost, setLost] = useState("");
  const [last, setLast] = useState<number>();
  const act = useAction();
  const base = `/api/${kind}/${id}/find`, working = find?.working ?? "", reading = find?.opened?.times === "reading";
  // The search runs on the server, so this only follows along.
  useEffect(() => {
    if (!find || !working && !reading) return;
    let off = false;
    const t = setInterval(async () => {
      try {
        const f = await api<Find>("GET", `${base}/${find.id}`);
        if (off) return;
        setLost(""); setFind(f);
        if (f.done) void reload();
      } catch (e) { if (!off) { setLost(message(e)); if (e instanceof ApiError && e.status && e.status < 500) setFind({ ...find, working: "", opened: find.opened && { ...find.opened, times: "ready" } }); } }
    }, 1000);
    return () => { off = true; clearInterval(t); };
  }, [find?.id, working, reading]);
  const drop = (f?: Find) => { if (f) void api("DELETE", `${base}/${f.id}`).catch(() => undefined); };
  const search = async () => { drop(find); setLast(undefined); setLost(""); setFind(await api<Find>("POST", base, { words })); };
  const look = (r: Row) => act.run(async () => { setLast(r.key); setFind(await api<Find>("POST", `${base}/${find!.id}/open`, { key: r.key, season })); });
  const close = () => { drop(find); onClose(); };
  const status = <div role="status" className="progress">{working ? <p><span className="spinner" aria-hidden="true" />{find!.progress || "Working on it."}</p> : null}</div>;
  const trouble = act.error || lost || (!working && find?.error);
  if (find?.opened && !find.done) return (
    <Dialog key="match" title="Match the Files" onClose={close} wide>
      <Match key={find.opened.key} {...{ kind, seasons }} opened={find.opened} busy={!!working || act.busy} onTime={() => act.run(async () => setFind(await api<Find>("POST", `${base}/${find.id}/times`, { key: find.opened!.key, season })))} onBack={() => setFind({ ...find, opened: null, error: "" })}
        onUse={async (files, anyway) => setFind(await api<Find>("POST", `${base}/${find.id}/use`, { key: find.opened!.key, files, anyway }))} />
      {status}{trouble && <Problem>{trouble}</Problem>}
    </Dialog>
  );
  if (find?.done) return (
    <Dialog key="done" title="Match the Files" onClose={close} wide>
      <div role="status"><p><strong className={`status ${find.done.failed.length ? "warning" : "ok"}`}>{find.done.failed.length ? "Done, except for some files." : "Done."}</strong> {kind === "movies" ? "The movie is linked." : `Linked ${find.done.linked} ${find.done.linked === 1 ? "episode" : "episodes"}.`} Cachearr looks for backup copies by itself.</p></div>
      {find.done.failed.length > 0 && <ul className="rows">{find.done.failed.map((x) => <li key={x.name}><strong>{x.name}</strong><span className="problem">{x.reason}</span></li>)}</ul>}
      {find.done.wrong.length > 0 && <WrongBackups show={id} ids={find.done.wrong} />}
      <div className="buttons"><button className="primary" onClick={close}>Close</button><button onClick={() => setFind({ ...find, done: null })}>Back to the results</button></div>
    </Dialog>
  );
  return (
    <Dialog key="find" title={`Interactive Search for ${title}`} onClose={close} read>
      <form className="find-form" onSubmit={act.submit(search)}>
        <Input label="Search for" value={words} onChange={setWords} error={act.fields.words} help="These words go to every indexer as they are. Nothing is added or changed until you choose a release and confirm its files." />
        <button type="submit" className="primary" disabled={act.busy || !!working}>{working === "search" ? "Searching…" : "Search"}</button>
      </form>
      {status}
      {trouble && last === undefined && <Problem>{trouble}</Problem>}
      {find && working !== "search" && <List kind={kind} season={season} rows={find.results} busy={!!working || act.busy} pending={working === "open" ? last : undefined} failed={last} problem={trouble || ""} onLook={look} />}
    </Dialog>
  );
}

const marks: Record<Row["state"], string> = { cached: "ok", untried: "warning", own: "accent", unchecked: "unknown", uncached: "error" };
const where = (r: Row) => r.state === "cached" ? `Cached on ${r.service}` : r.state === "untried" ? `Not tried yet on ${r.untried}` : r.state === "own" ? (r.tried ? "Usenet, tried before" : r.checked ? "Usenet, checked" : "Usenet, not checked yet") : r.state === "unchecked" ? (r.usenet ? "Usenet, not looked up yet" : "Not checked yet") : "Not cached";
const tone = (r: Row) => r.state !== "own" ? marks[r.state] : r.tried ? "warning" : r.checked ? "ok" : marks.own;
const verb = (r: Row) => r.state !== "own" ? verbs[r.state] : r.tried ? "Try again" : r.checked ? "See files" : verbs.own;
const verbs: Record<Row["state"], string> = { cached: "See files", untried: "Try this", own: "Check this", unchecked: "Check this", uncached: "" };

function List({ kind, season, rows, busy, pending, failed, problem, onLook }: { kind: Kind; season: number; rows: Row[]; busy: boolean; pending?: number; failed?: number; problem: string; onLook: (r: Row) => void }) {
  const [f, setF] = useState(anyFind);
  const [most, setMost] = useState(50);
  const set = (k: keyof typeof f) => (v: string) => { setF({ ...f, [k]: v }); setMost(50); };
  const shown = sift(rows, f, season), now = Date.now() / 1000;
  if (!rows.length) return <p className="muted">The indexers found nothing. Try fewer words, or another name.</p>;
  return (
    <div className="found-releases">
      <div className="release-bar">
        <Input label="Search these results" type="search" most={250} value={f.text} onChange={set("text")} />
        <Choice label="Sort" value={f.order} onChange={set("order")} options={[{ value: "", label: "Best first" }, { value: "size", label: "Largest first" }, { value: "small", label: "Smallest first" }, { value: "new", label: "Newest first" }, { value: "name", label: "Name" }]} />
        <Choice label="Show" value={f.state} onChange={set("state")} options={[{ value: "", label: "Everything" }, { value: "cached", label: "Cached" }, { value: "untried", label: "Not tried yet" }, { value: "uncached", label: "Not cached" }]} />
        <Choice label="Type" value={f.type} onChange={set("type")} options={[{ value: "", label: "Any type" }, { value: "torrent", label: "Torrent only" }, { value: "usenet", label: "Usenet only" }]} />
        {kind === "shows" && <Choice label="Contains" value={f.contains} onChange={set("contains")} options={[{ value: "", label: "Anything" }, { value: "series", label: "Whole series" }, { value: "season", label: season ? `Whole season ${season}` : "Whole season" }, { value: "episodes", label: "Single episodes" }]} />}
        <Choice label="Quality" value={f.quality} onChange={set("quality")} options={[{ value: "", label: "Any quality" }, { value: "4k", label: "4K" }, { value: "1080p", label: "1080p" }, { value: "720p", label: "720p" }, { value: "other", label: "Other" }]} />
      </div>
      <p role="status" className="muted">{shown.length ? `${shown.length} of ${rows.length} ${rows.length === 1 ? "release" : "releases"}` : `None of the ${rows.length} releases match these filters.`}</p>
      {!shown.length && <div className="buttons"><button onClick={() => { setF({ ...anyFind, order: f.order }); setMost(50); }}>Show them all</button></div>}
      {shown.length > 0 && <ul className="releases">{shown.slice(0, most).map((r) => (
        <li key={r.key}>
          <div>
            <p className="release">{r.title}</p>
            <p><span className={`status ${tone(r)}`}>{where(r)}</span></p>
            <p className="muted">{[r.covers, gb(r.size), r.indexer, r.posted > 0 && `posted ${age(r.posted, now)} ago`, !r.usenet && r.seeders > 0 && `${r.seeders} ${r.seeders === 1 ? "seeder" : "seeders"}`].filter(Boolean).join(" · ")}</p>
            {r.usenet && tooOld(r.posted, now) && <p className="muted">This post is very old, so parts of it may be gone.</p>}
            {r.tried && !(failed === r.key && problem === r.tried.why) && <p className="muted">{r.tried.triedAt > 0 ? `Tried ${moment(r.tried.triedAt)}` : "It didn't work"}: {r.tried.why} {r.tried.until > 0 ? `Cachearr by itself leaves it alone until ${moment(r.tried.until)}.` : "Cachearr by itself won't try it again."}</p>}
            {r.reason && r.reason !== r.tried?.why && !(failed === r.key && problem === r.reason) && <p className="muted">Cachearr by itself would skip this one: {r.reason}</p>}
            {!r.reason && r.points.length > 0 && <details><summary>Why this score: {String(r.score).replace("-", "\u2212")}</summary><Points points={r.points} score={r.score} /></details>}
            {failed === r.key && problem && <Problem>{problem}</Problem>}
          </div>
          {pending === r.key ? <span className="muted"><span className="spinner" aria-hidden="true" />Looking…</span>
            : <div className="find-side">{r.current && <span className="status ok">In use</span>}{verb(r) && <button disabled={busy} aria-label={`${verb(r)}: ${r.title}`} onClick={() => onLook(r)}>{verb(r)}</button>}</div>}
        </li>
      ))}</ul>}
      {shown.length > most && <button onClick={() => setMost(most + 100)}>Show more</button>}
      <p className="help">“Try this” adds the release to that debrid service, because it can't say in advance what it has. “Check this” gets the post's NZB file, which counts toward your daily limit, and asks Decypharr whether it's complete.</p>
    </div>
  );
}

const Runs = ({ value }: { value?: { text: string; off: boolean } }) => value ? <span className={value.off ? "status warning wrap" : "muted"}>{value.off && <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 3v6M8 12.4v.2" /></svg>}{value.text}{value.off && ". It may be the wrong file."}</span> : null;

// Which part of an episode a file is, when several files are set to the same one.
export const PartOf = ({ value, most, onChange }: { value?: number; most: number; onChange: (n: number) => void }) => (
  <Choice label="Part" value={value ? String(value) : ""} onChange={(v) => onChange(Number(v))} options={[{ value: "", label: "Choose the part" }, ...Array.from({ length: Math.max(most, value ?? 0) }, (_, n) => ({ value: String(n + 1), label: `Part ${n + 1}` }))]} />
);

function Match({ kind, seasons, opened, busy, onTime, onBack, onUse }: { onTime: () => void; kind: Kind; seasons: Season[]; opened: Opened; busy: boolean; onBack: () => void; onUse: (files: Matched[], anyway: boolean) => Promise<void> }) {
  const [files, setFiles] = useState(opened.files);
  const [order, setOrder] = useState("releases");
  const act = useAction();
  const change = (n: number, x: Partial<Matched>) => setFiles(files.map((f, i) => (i === n ? { ...f, ...x } : f)));
  const taken = files.filter((f) => f.movie || f.episodes.length > 0), twice = clash(files), shared = sharing(files), count = kind === "movies" ? taken.length : new Set(taken.flatMap((f) => f.episodes.map((e) => `${f.season}/${e}`))).size;
  const all = seasons.flatMap((s) => s.episodes.map((e) => ({ value: `${s.number}/${e.number}`, label: `${code(s.number, [e.number])}${e.title ? ` ${e.title}` : ""}` })));
  const playing = act.fields.playing, short = shortNames(files.map((f) => f.name));
  const use = (anyway: boolean) => act.run(() => onUse(taken, anyway));
  // Lengths come in while a person is already choosing.
  const read = new Map(opened.files.map((f) => [f.name, f])), timed = files.map((f) => ({ ...f, seconds: read.get(f.name)?.seconds, unread: read.get(f.name)?.unread }));
  const known = timed.filter((f) => f.seconds || f.unread).length, left = files.length - known;
  return (
    <>
      <p className="release">{opened.title}</p>
      <p>{opened.added ? `It's on ${opened.where} now.` : `It's cached on ${opened.where}.`} {kind === "movies" ? "Choose the file that is the movie." : "Check which episode each file is. Cachearr filled in those it's sure of."} Nothing is linked until you confirm, and current files stay until the new ones have been read successfully.</p>
      {opened.byNumber && <Choice label="Fill in by" value={order} onChange={(v) => { setOrder(v); setFiles(v === "tmdb" ? opened.byNumber! : opened.files); }} options={[{ value: "releases", label: "The order other releases show" }, { value: "tmdb", label: "The files' own numbers" }]} help="Releases that name their episodes number this season in another order than your library. Changing this fills in every file again." />}
      <div className="search-line">
        {left > 0 && opened.times !== "reading" && <button type="button" disabled={busy || act.busy} onClick={onTime}>{known ? `Check the other ${left}` : "Check running times"}</button>}
        <p role="status" className="muted">{opened.times === "reading" ? <><span className="spinner" aria-hidden="true" />Reading how long each file runs, {known} of {files.length} so far. You can go on meanwhile.</>
          : opened.times === "ask" ? `Shows how long each file runs, to see whether it's the right one. It adds the release to your ${opened.where} account, if it isn't in one already.`
          : left > 0 ? `Read how long ${known} of ${files.length} files run.` : ""}</p>
      </div>
      <ul className="rows found match">{files.map((f, n) => {
        const now = f.episodes.length ? `${f.season}/${f.episodes.join("+")}` : "";
        const several = f.episodes.length > 1 ? [{ value: now, label: code(f.season, f.episodes) }] : [];
        return (
          <li key={f.name}><div className="found-file">
            <strong>{short[n]}</strong><span className="muted">{gb(f.size)}</span><Runs value={runs(timed[n]!, timed, opened)} />
            {kind === "movies" ? <Check label="This is the movie" checked={f.movie} onChange={(movie) => setFiles(files.map((x, i) => ({ ...x, movie: i === n && movie })))} />
              : <Choice label="Episode" value={now} onChange={(v) => { const [s, e] = v.split("/"); change(n, v ? { season: Number(s), episodes: e!.split("+").map(Number) } : { episodes: [] }); }} options={[{ value: "", label: "Leave this file out" }, ...several, ...all]} />}
            {f.episodes.length === 1 && [...shared.values()].some((l) => l.includes(f)) && <PartOf value={f.part} most={[...shared.values()].find((l) => l.includes(f))!.length} onChange={(part) => change(n, { part })} />}
          </div></li>
        );
      })}</ul>
      {twice && <Problem>{twiceText(twice)}</Problem>}
      {playing && <Problem>{playing}</Problem>}
      {(act.error || act.fields.files) && <Problem>{act.error || act.fields.files}</Problem>}
      <div className="buttons">
        <button className="primary" disabled={busy || act.busy || !count || !!twice} onClick={() => void use(!!playing)}>{playing ? "Replace it anyway" : kind === "movies" ? "Link this file" : count ? `Link ${count} ${count === 1 ? "episode" : "episodes"}` : "Link the episodes"}</button>
        <button disabled={busy} onClick={onBack}>Back to the results</button>
      </div>
    </>
  );
}
