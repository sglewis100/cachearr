import { useMemo, useState } from "react";
import type { Activity, User } from "./api";
import { has } from "./filter";
import { can } from "./movies";
import { Choice, follow, Input, moment } from "./ui";
import { actor, around } from "./words";

export const orders = [{ value: "down", label: "Descending (newest first)" }, { value: "up", label: "Ascending (oldest first)" }];

// A name that leads to its page, or just the name if there is none.
export const Name = ({ text, path, go }: { text: string; path?: string | false; go: (p: string) => void }) => (text && path ? <a className="quiet" href={path} onClick={follow(path, go)}>{text}</a> : <>{text}</>);

// One entry. People lead to their settings for those who manage users, and titles to their page.
export function Line({ e, users, titles, go }: { e: Activity; users: boolean; titles: boolean; go: (p: string) => void }) {
  const { before, name, after } = around(e);
  return <span><strong><Name text={actor(e)} path={users && !!e.actorId && `/settings/users/${e.actorId}`} go={go} /></strong> {before}<Name text={name} path={e.action.startsWith("user.") ? users && !!e.subjectId && `/settings/users/${e.subjectId}` : titles && !!e.title && `/${e.title}${e.episode ? `?episode=${e.episode}` : ""}`} go={go} />{after}</span>;
}

// What happened to a title, newest first as given, with a search and a sort.
export function Log({ entries, me, go }: { entries: Activity[]; me: User; go: (p: string) => void }) {
  const [text, setText] = useState("");
  const [order, setOrder] = useState("down");
  const list = useMemo(() => {
    const lines = entries.map((e) => ({ e, who: actor(e), what: Object.values(around(e)).join(""), when: moment(e.at) })).filter((x) => has(`${x.who} ${x.what} ${x.when}`, text));
    return order === "up" ? lines.reverse() : lines;
  }, [entries, text, order]);
  if (!entries.length) return <p className="muted">Nothing has happened yet.</p>;
  return (
    <div className="history">
      <div className="history-bar"><Input label="Search history" type="search" most={250} value={text} onChange={setText} /><Choice label="Sort" value={order} onChange={setOrder} options={orders} /></div>
      <p role="status" className="muted">{!list.length ? "No entries match." : list.length < entries.length ? `${list.length} of ${entries.length} entries` : entries.length === 1 ? "1 entry" : `${entries.length} entries`}</p>
      <ul className="rows">{list.map((x) => <li key={x.e.id}><Line e={x.e} users={can(me, "users.manage")} titles={false} go={go} /><time className="muted">{x.when}</time></li>)}</ul>
    </div>
  );
}
