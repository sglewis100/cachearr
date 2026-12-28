import { useMemo, useState } from "react";
import type { Activity } from "./api";
import { has } from "./filter";
import { Choice, Input, moment } from "./ui";
import { person, words } from "./words";

export const orders = [{ value: "down", label: "Descending (newest first)" }, { value: "up", label: "Ascending (oldest first)" }];

// What happened to a title, newest first as given, with a search and a sort.
export function Log({ entries }: { entries: Activity[] }) {
  const [text, setText] = useState("");
  const [order, setOrder] = useState("down");
  const list = useMemo(() => {
    const lines = entries.map((e) => ({ e, who: person(e.actor, e.actorName), what: words[e.action]?.(e) ?? e.action, when: moment(e.at) })).filter((x) => has(`${x.who} ${x.what} ${x.when}`, text));
    return order === "up" ? lines.reverse() : lines;
  }, [entries, text, order]);
  if (!entries.length) return <p className="muted">Nothing has happened yet.</p>;
  return (
    <div className="history">
      <div className="history-bar"><Input label="Search history" type="search" value={text} onChange={setText} /><Choice label="Sort" value={order} onChange={setOrder} options={orders} /></div>
      <p role="status" className="muted">{!list.length ? "No entries match." : list.length < entries.length ? `${list.length} of ${entries.length} entries` : entries.length === 1 ? "1 entry" : `${entries.length} entries`}</p>
      <ul className="rows">{list.map((x) => <li key={x.e.id}><span><strong>{x.who}</strong> {x.what}</span><time className="muted">{x.when}</time></li>)}</ul>
    </div>
  );
}
