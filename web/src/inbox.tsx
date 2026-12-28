import { useState } from "react";
import { api, useApi } from "./api";
import { anyNews, findNews, type News } from "./filter";
import type { NoticeKind } from "./notices";
import { Choice, follow, Input, moment, Problem, useAction } from "./ui";

export function useUnread() {
  return useApi<{ count: number }>("/api/inbox/unread", "notices users").data?.count ?? 0;
}

const page = 50;

// Everything someone may know about, whatever they chose to be sent.
export function Notifications({ go }: { go: (p: string) => void }) {
  const { data, error, reload } = useApi<{ kinds: NoticeKind[]; items: News[] }>("/api/inbox", "notices");
  const [f, setF] = useState(anyNews);
  const [picked, setPicked] = useState<ReadonlySet<number>>(new Set());
  const [shown, setShown] = useState(page);
  const act = useAction();
  const items = data?.items ?? [], found = findNews(items, f), filtered = !!f.text.trim() || !!f.kind || !!f.state;
  const chosen = found.filter((n) => picked.has(n.id)), all = found.length > 0 && chosen.length === found.length;
  const filter = (x: Partial<typeof anyNews>) => { setF({ ...f, ...x }); setShown(page); };
  const pick = (id: number, on: boolean) => { const next = new Set(picked); if (on) next.add(id); else next.delete(id); setPicked(next); };
  const mark = (ids: number[]) => act.run(async () => { await api("POST", "/api/inbox/read", { ids }); await reload(); });
  const labels = new Map(data?.kinds.map((k) => [k.id, k.label]));
  return (
    <>
      <header className="head"><div><h1>Notifications</h1><p>Everything from the last 90 days, including what you've chosen not to be sent. Choose what's sent to you in My Profile.</p></div></header>
      {error && <Problem>{error}</Problem>}
      {data && !items.length && <div className="empty"><h2>No notifications yet</h2><p>News about your library and requests will appear here.</p></div>}
      {items.length > 0 && <>
        <section className="browse" aria-label="Search and filter notifications">
          <div className="filters">
            <Input label="Search notifications" type="search" value={f.text} onChange={(text) => filter({ text })} />
            <Choice label="About" value={f.kind} onChange={(kind) => filter({ kind })} options={[{ value: "", label: "Everything" }, ...data!.kinds.filter((k) => items.some((n) => n.kind === k.id)).map((k) => ({ value: k.id, label: k.label }))]} />
            <Choice label="Status" value={f.state} onChange={(state) => filter({ state })} options={[{ value: "", label: "All" }, { value: "unread", label: "Unread" }, { value: "read", label: "Read" }]} />
          </div>
          <div className="browse-count">
            <button disabled={!found.length} onClick={() => setPicked(all ? new Set() : new Set(found.map((n) => n.id)))}>{all ? "Deselect all" : "Select all"}</button>
            <button className="primary" disabled={act.busy || !chosen.some((n) => !n.read)} onClick={() => void mark(chosen.filter((n) => !n.read).map((n) => n.id)).then((ok) => { if (ok) setPicked(new Set()); })}>Mark as read</button>
            {filtered && <button onClick={() => { setF(anyNews); setShown(page); }}>Clear filters</button>}
            <p role="status" className="muted">{act.busy ? <><span className="spinner" aria-hidden="true" />Marking as read.</> : chosen.length ? `${chosen.length} selected` : !found.length ? "No notifications match." : filtered ? `${found.length} of ${items.length} notifications` : `${items.filter((n) => !n.read).length} unread`}</p>
          </div>
          {act.error && <Problem>{act.error}</Problem>}
        </section>
        <ul className="rows inbox">{found.slice(0, shown).map((n) => (
          <li key={n.id} className={n.read ? undefined : "unread"}>
            <input type="checkbox" checked={picked.has(n.id)} aria-label={`Select ${n.title}`} onChange={(e) => pick(n.id, e.target.checked)} />
            <div>
              <a href={n.link || "/"} onClick={(e) => { if (!n.read) void mark([n.id]); follow(n.link || "/", go)(e); }}>{n.title}</a>{!n.read && <span className="hidden">, unread</span>}
              {n.text && <p className="muted">{n.text}</p>}
              {n.by && <p className="muted">{n.by}</p>}
              {n.waits?.map((w) => <p key={w.name}><small>Waiting to be sent to {w.name}, {moment(w.at)}.</small></p>)}
              <p className="muted"><small>{labels.get(n.kind)}</small></p>
            </div>
            <time className="muted" dateTime={new Date(n.at * 1000).toISOString()}>{moment(n.at)}</time>
          </li>
        ))}</ul>
        {found.length > shown && <button onClick={() => setShown(shown + page)}>Show more</button>}
      </>}
    </>
  );
}
