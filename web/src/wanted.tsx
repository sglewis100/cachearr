import { useMemo, useState } from "react";
import { api, useApi, type User } from "./api";
import { has } from "./filter";
import { NextLook } from "./health";
import { can, date } from "./movies";
import { code } from "./shows";
import { Choice, follow, Input, moment, Problem, useAction } from "./ui";

export type Missing = { kind: "movie" | "episode"; id: string; title: string; year: number; season: number; number: number; name?: string; aired?: string; working: boolean; note: string; searchedAt: number; nextAt: number };
type Group = { key: string; show: boolean; id: string; title: string; year: number; list: Missing[] };

// One entry for each movie, and one for each show with all of its missing episodes.
export function grouped(list: Missing[]): Group[] {
  const out = new Map<string, Group>();
  for (const m of list) {
    const key = `${m.kind === "movie" ? "movies" : "shows"}/${m.id}`;
    if (!out.has(key)) out.set(key, { key, show: m.kind === "episode", id: m.id, title: m.title, year: m.year, list: [] });
    out.get(key)!.list.push(m);
  }
  return [...out.values()];
}

const page = 50;

export function Wanted({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error, reload } = useApi<Missing[]>("/api/wanted", "movies shows");
  const [text, setText] = useState("");
  const [kind, setKind] = useState("");
  const [shown, setShown] = useState(page);
  const [asked, setAsked] = useState<Record<string, { title: string; count: number; searched: number }>>({}); // searches started here
  const all = useMemo(() => grouped(data ?? []), [data]);
  const list = all.filter((g) => (!kind || g.show === (kind === "shows")) && (has(`${g.title} ${g.year}`, text) || g.list.some((m) => has(`${g.title} ${m.name ?? ""} ${m.note}`, text))));
  const movies = all.filter((g) => !g.show).length, episodes = (data?.length ?? 0) - movies;
  const found = data ? Object.entries(asked).filter(([key]) => !all.some((g) => g.key === key)) : [];
  const count = [movies && `${movies} ${movies === 1 ? "movie" : "movies"}`, episodes && `${episodes} ${episodes === 1 ? "episode" : "episodes"} of ${all.length - movies} ${all.length - movies === 1 ? "show" : "shows"}`].filter(Boolean).join(" and ");
  return (
    <>
      <header className="head"><div><h1>Wanted</h1><p>What's out and wanted, but has no file yet. Cachearr keeps looking for it by itself.</p></div></header>
      {error && <Problem>{error}</Problem>}
      {data?.length === 0 && <div className="empty"><h2>Nothing is missing</h2><p>Titles that aren't out yet are in the Calendar.</p></div>}
      {!!data?.length && <section className="browse" aria-label="Search and filter what's missing"><div className="filters">
        <Input label="Search" type="search" value={text} onChange={(t) => { setText(t); setShown(page); }} />
        <Choice label="Show" value={kind} onChange={(k) => { setKind(k); setShown(page); }} options={[{ value: "", label: "Movies and TV shows" }, { value: "movies", label: "Movies" }, { value: "shows", label: "TV shows" }]} />
      </div></section>}
      {!!data?.length && <p role="status" className="muted">{list.length ? `${count} missing${list.length < all.length ? `. ${list.length} of ${all.length} titles match.` : "."}` : "Nothing matches."}</p>}
      <div role="status">{found.map(([key, x]) => <p key={key}><strong className="status ok">Found.</strong> <a href={`/${key}`} onClick={follow(`/${key}`, go)}>{x.title}</a> has everything now.</p>)}</div>
      <ul className="rows wanted">{list.slice(0, shown).map((g) => <Title key={g.key} g={g} asked={asked[g.key]} manage={can(me, "library.manage")} go={go} reload={reload} onAsk={() => setAsked({ ...asked, [g.key]: { title: g.title, count: g.list.length, searched: Math.max(...g.list.map((m) => m.searchedAt)) } })} />)}</ul>
      {shown < list.length && <button className="after" onClick={() => setShown(shown + page)}>Show more</button>}
    </>
  );
}

function Title({ g, asked, manage, go, reload, onAsk }: { g: Group; asked?: { count: number; searched: number }; manage: boolean; go: (p: string) => void; reload: () => Promise<unknown>; onAsk: () => void }) {
  const act = useAction();
  const first = g.list[0]!, one = g.list.length === 1, working = g.list.find((m) => m.working), path = `/${g.key}`;
  const searched = Math.max(...g.list.map((m) => m.searchedAt)), next = Math.min(...g.list.map((m) => m.nextAt)), over = asked && !working && !act.busy && searched !== asked.searched;
  const search = () => act.run(async () => { onAsk(); await api("POST", `/api/${g.key}/search`, {}); await reload(); });
  const reasons = new Set(g.list.map((m) => m.note));
  const episode = (m: Missing) => `${path}?episode=${m.season}x${m.number}`;
  return (
    <li><div className="wanted-title">
      <div className="search-line">
        <span><a href={path} onClick={follow(path, go)}><strong>{g.title}</strong></a> <span className="muted">{g.year || ""}</span>
          {g.show && one && <> <a className="quiet" href={episode(first)} onClick={follow(episode(first), go)}>{code(first)}{first.name && `: ${first.name}`}</a></>}
          {g.show && !one && <span className="muted"> · {g.list.length} episodes</span>}</span>
        {manage && <button disabled={act.busy || !!working} onClick={search} aria-label={`Search for ${g.title} now`}>{act.busy || working ? "Searching…" : "Search now"}</button>}
      </div>
      <div role="status">{working ? <p><span className="spinner" aria-hidden="true" />{working.note || "Searching."}</p> : <>
        {over && <p><strong className="status warning">Search finished.</strong> {asked.count > g.list.length ? `Found ${asked.count - g.list.length} of ${asked.count}.` : "Still missing."}</p>}
        {reasons.size === 1 && (first.note || !searched) && <p>{first.note || "Not searched for yet."}</p>}
      </>}</div>
      {!working && <NextLook at={next || 1} soon="within a few minutes" />}
      {searched > 0 && !working && <p className="muted">Last searched {moment(searched)}.</p>}
      {act.error && <Problem>{act.error}</Problem>}
      {g.show && !one && <details><summary>Show the episodes</summary><ul className="rows">{g.list.map((m) => (
        <li key={code(m)}><span><a href={episode(m)} onClick={follow(episode(m), go)}>{code(m)}{m.name && `: ${m.name}`}</a> <span className="muted">{m.aired && date(m.aired)}</span>{reasons.size > 1 && <><br /><span className="muted">{m.note || (m.searchedAt ? "Not found yet." : "Not searched for yet.")}</span></>}</span></li>))}</ul></details>}
    </div></li>
  );
}
