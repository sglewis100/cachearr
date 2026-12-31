import { useMemo, useState } from "react";
import { useApi, type LibrarySettings } from "./api";
import { byDay, iso, monthDays, weekStart, type CalendarDate, type Entry } from "./calendar";
import { Choice, Dialog, follow, Problem } from "./ui";

const words = { ready: ["Ready", "ok"], missing: ["Looking", "warning"], waiting: ["Not out yet", "unknown"], stopped: ["No longer looking", "unknown"] } as const;
const room = 3; // titles on one day before the rest move to a pop-up

export function Calendar({ go }: { go: (p: string) => void }) {
  const [at, setAt] = useState(() => { const d = new Date(); return { year: d.getFullYear(), month: d.getMonth() }; });
  const [only, setOnly] = useState<"" | CalendarDate["kind"]>("");
  const [open, setOpen] = useState("");
  const start = weekStart(), days = useMemo(() => monthDays(at.year, at.month, start), [at, start]);
  const { data, error } = useApi<CalendarDate[]>(`/api/calendar?from=${days[0]!.day}&to=${days.at(-1)!.day}`, "movies shows sports"), sports = !!useApi<LibrarySettings>("/api/settings/library", "integrations").data?.sportsOn;
  const entries = useMemo(() => byDay(data ?? [], only), [data, only]);
  const today = iso(new Date()), full = (d: Date) => d.toLocaleDateString(undefined, { weekday: "long", month: "long", day: "numeric" });
  const step = (n: number) => { const d = new Date(at.year, at.month + n, 1); setAt({ year: d.getFullYear(), month: d.getMonth() }); };
  const here = days.filter((d) => !d.outside && entries.has(d.day)).length;
  const item = (e: Entry) => <li key={e.key}><a className={e.kind === "sport" ? "sport" : undefined} href={e.path} title={`${e.title}: ${e.line}`} onClick={follow(e.path, go)}><strong>{e.title}</strong><span>{e.line}</span><span className={`status ${words[e.status][1]}`}>{words[e.status][0]}</span></a></li>;
  return (
    <>
      <header className="head"><div><h1>Calendar</h1><p>{sports ? "Release dates of your movies, episodes as they air, and the sports you follow." : "Release dates of your movies, and episodes as they air."}</p></div></header>
      <div className="month-bar">
        <h2 aria-live="polite">{new Date(at.year, at.month, 1).toLocaleDateString(undefined, { month: "long", year: "numeric" })}</h2>
        <div className="buttons"><button aria-label="Previous month" onClick={() => step(-1)}>←</button><button onClick={() => { const d = new Date(); setAt({ year: d.getFullYear(), month: d.getMonth() }); }}>Today</button><button aria-label="Next month" onClick={() => step(1)}>→</button></div>
        <Choice label="Show" value={only} onChange={(v) => setOnly(v as typeof only)} options={[{ value: "", label: sports ? "All" : "Movies and TV shows" }, { value: "movie", label: "Movies" }, { value: "episode", label: "TV shows" }, ...(sports ? [{ value: "sport", label: "Sports" }] : [])]} />
      </div>
      {error && <Problem>{error}</Problem>}
      <div className="month">
        <div className="weekdays" aria-hidden="true">{days.slice(0, 7).map((d) => <span key={d.day}>{d.date.toLocaleDateString(undefined, { weekday: "short" })}</span>)}</div>
        <ol>{days.map((d) => {
          const list = entries.get(d.day) ?? [], more = list.length > room + 1 ? list.length - room : 0;
          return (
            <li key={d.day} className={[d.outside && "outside", d.day === today && "today", !list.length && "none"].filter(Boolean).join(" ") || undefined} aria-current={d.day === today ? "date" : undefined}>
              <time dateTime={d.day}><span className="short" aria-hidden="true">{d.date.getDate()}</span><span className="long">{full(d.date)}</span></time>
              {list.length > 0 && <ul>{(more ? list.slice(0, room) : list).map(item)}</ul>}
              {more > 0 && <button aria-haspopup="dialog" onClick={() => setOpen(d.day)}>{more} more</button>}
            </li>
          );
        })}</ol>
      </div>
      {data && !here && <p className="muted" role="status">Nothing comes out this month{only && ` among your ${{ movie: "movies", episode: "TV shows", sport: "sports" }[only]}`}.</p>}
      {open && <Dialog read title={full(new Date(open + "T00:00:00"))} onClose={() => setOpen("")}><ul className="day-list">{(entries.get(open) ?? []).map(item)}</ul></Dialog>}
    </>
  );
}
