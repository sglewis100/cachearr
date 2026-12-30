import { useEffect, useRef, useState } from "react";
import { api, message, useApi, type Activity as Item, type User } from "./api";
import { Choice, Input, moment, Problem, useAction } from "./ui";
import { Line } from "./log";
import { can } from "./movies";
import { actionsOf, activityKinds, former, searchWords } from "./words";

const none = { text: "", who: "", kind: "", when: "", from: "", to: "" };
const seconds = (local: string) => (local ? Math.floor(new Date(local).getTime() / 1000) || 0 : 0);

// What the server is asked for. Times typed here are to the minute, so the last one counts in full.
const query = (f: typeof none, before = 0) => ({
  before, actor: f.who, actions: f.kind ? actionsOf(f.kind) : [], words: searchWords(f.text),
  from: f.when === "own" ? seconds(f.from) : f.when ? Math.floor(Date.now() / 1000) - Number(f.when) * 3600 : 0, to: f.when === "own" && f.to ? seconds(f.to) + 59 : 0,
});

export function Activity({ me, go }: { me: User; go: (p: string) => void }) {
  const people = useApi<{ username: string; name: string; deleted?: boolean }[]>("/api/activity/people");
  const [f, setF] = useState(none);
  const [list, setList] = useState<Item[]>();
  const [end, setEnd] = useState(false);
  const [error, setError] = useState("");
  const turn = useRef(0);
  const act = useAction();
  const set = (x: Partial<typeof none>) => setF({ ...f, ...x });
  const wrong = f.when === "own" && !!f.from && !!f.to && seconds(f.from) > seconds(f.to);
  const find = (before?: number) => api<Item[]>("POST", "/api/activity/search", query(f, before));
  useEffect(() => {
    const n = ++turn.current;
    if (wrong) return;
    const t = setTimeout(async () => {
      try { const l = await find(); if (n === turn.current) { setList(l); setEnd(l.length < 50); setError(""); } } catch (e) { if (n === turn.current) setError(message(e)); }
    }, list ? 250 : 0);
    return () => clearTimeout(t);
  }, [f]);
  const filtered = JSON.stringify(f) !== JSON.stringify(none);
  return (
    <>
      <header className="head"><div><h1>Activity</h1><p>A permanent record of what people and Cachearr have done.</p></div></header>
      <section className="browse" aria-label="Search and filter activity">
        <div className="filters">
          <Input label="Search" type="search" most={250} value={f.text} onChange={(text) => set({ text })} />
          <Choice label="Who" value={f.who} onChange={(who) => set({ who })} options={[{ value: "", label: "Everyone" }, ...(people.data ?? []).map((p) => ({ value: p.username, label: former(p.username, p.name, !!p.deleted) }))]} />
          <Choice label="Type" value={f.kind} onChange={(kind) => set({ kind })} options={[{ value: "", label: "Everything" }, ...activityKinds.map((k) => ({ value: k, label: k }))]} />
          <Choice label="When" value={f.when} onChange={(when) => set({ when })} options={[{ value: "", label: "Any time" }, { value: "1", label: "Last hour" }, { value: "24", label: "Last 24 hours" }, { value: "168", label: "Last 7 days" }, { value: "720", label: "Last 30 days" }, { value: "own", label: "Between two times" }]} />
        </div>
        {f.when === "own" && <div className="times narrow"><Input label="From" type="datetime-local" value={f.from} onChange={(from) => set({ from })} /><Input label="Until" type="datetime-local" value={f.to} onChange={(to) => set({ to })} error={wrong ? "This is before the start." : undefined} /></div>}
        {filtered && list && <div className="browse-count"><p role="status" className="muted">{list.length ? `${end ? list.length : `Latest ${list.length}`} matching ${list.length === 1 ? "entry" : "entries"}` : "Nothing matches."}</p><button onClick={() => setF(none)}>Clear filters</button></div>}
      </section>
      {(error || people.error) && <Problem>{error || people.error}</Problem>}
      {!!list?.length && <ul className="rows">{list.map((e) => <li key={e.id}><Line e={e} users={can(me, "users.manage")} titles go={go} /><time className="muted">{moment(e.at)}</time></li>)}</ul>}
      {act.error && <Problem>{act.error}</Problem>}
      {!end && list && <button className="after" disabled={act.busy} onClick={() => act.run(async () => {
        const n = turn.current, next = await find(list.at(-1)!.id);
        if (n === turn.current) { setList([...list, ...next]); setEnd(next.length < 50); }
      })}>Show older</button>}
    </>
  );
}
