import { iso } from "./calendar";

export type Sent = { name: string; state: "waiting" | "sent" | "unknown"; at: number; text: string; trouble?: string };
export type Viewing = { id: string; kind: "movie" | "episode" | "sport"; sport: string; title: string; year: number; season: number; number: number; episode: string; server: string; device: string; at: number; finished: boolean; byHand: boolean; measured: boolean; seconds: number; length: number; position: number; again: boolean; library: string; sends: Sent[] };
export type History = { on: boolean; items: Viewing[]; more: boolean; movies: number; episodes: number; events: number; seconds: number; shows: string[]; sports: string[]; servers: string[] };
export type Bar = { from: string; to: string; movieTime: number; episodeTime: number; movies: number; episodes: number; sportTime: number; sports: number };
export type Span = "days" | "weeks" | "months";

export const spans: { value: Span; label: string; each: string; average: string }[] = [
  { value: "days", label: "Last 7 days", each: "Hours each day", average: "Average a day" },
  { value: "weeks", label: "Last 4 weeks", each: "Hours each week", average: "Average a week" },
  { value: "months", label: "Last 12 months", each: "Hours each month", average: "Average a month" },
];

const two = (n: number) => String(n).padStart(2, "0");
export const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;

// "Night Gallery, S02E05" or "Charade (1963)".
export const called = (v: Pick<Viewing, "kind" | "title" | "year" | "season" | "number"> & { episode?: string }) => v.kind === "sport" ? v.episode || v.title : v.kind === "episode" ? `${v.title}, S${two(v.season)}E${two(v.number)}` : v.year ? `${v.title} (${v.year})` : v.title;

// A total, such as "9.9 h". Below an hour, minutes say more.
export function hours(seconds: number) {
  if (seconds > 0 && seconds < 3570) return `${Math.max(1, Math.round(seconds / 60))} min`;
  return `${(seconds / 3600).toFixed(1).replace(/\.0$/, "")} h`;
}

// One title's time, such as "1 h 53 min".
export function runs(seconds: number) {
  const m = Math.max(1, Math.round(seconds / 60)), h = Math.floor(m / 60);
  return !h ? `${m} min` : m % 60 ? `${h} h ${m % 60} min` : `${h} h`;
}

// What a day, week or month adds up to.
export const inBar = (b: Bar) => b.movieTime || b.episodeTime || b.sportTime || b.movies || b.episodes || b.sports ? `${plural(b.movies, "movie")} (${hours(b.movieTime)}), ${plural(b.episodes, "episode")} (${hours(b.episodeTime)})${b.sports || b.sportTime ? `, ${plural(b.sports, "sports event")} (${hours(b.sportTime)})` : ""}` : "nothing watched";

// The top of a chart in hours and the step between its lines, so that there are two to four of them.
export function scale(most: number) {
  const h = most / 3600;
  const step = [0.25, 0.5, 1, 2, 5, 10, 20, 50, 100, 200].find((s) => h <= s * 4) ?? 500;
  return { step, top: Math.max(2, Math.ceil(h / step - 1e-9)) * step };
}

// The first and last day a span covers, the same way the server counts them.
export function daysOf(span: Span, now = new Date()): [string, string] {
  const [y, m, d] = [now.getFullYear(), now.getMonth(), now.getDate()];
  return [iso(span === "months" ? new Date(y, m - 11, 1) : new Date(y, m, d - (span === "weeks" ? 27 : 6))), iso(now)];
}

export type Filter = { q: string; when: "" | "today" | Span | "own"; from: string; to: string; kind: string; show: string; sport: string; server: string };
export const any: Filter = { q: "", when: "", from: "", to: "", kind: "", show: "", sport: "", server: "" };

// Filters are in the page's address, so that Home can link to some, and going back shows the same.
export function readFilter(search: string): Filter {
  const p = new URLSearchParams(search), f = { ...any };
  for (const k of Object.keys(any) as (keyof Filter)[]) (f as Record<string, string>)[k] = p.get(k) ?? "";
  if (!["", "today", "days", "weeks", "months", "own"].includes(f.when)) f.when = "";
  if (!f.when && (f.from || f.to)) f.when = "own";
  return f;
}

const query = (o: Record<string, string>) => { const s = new URLSearchParams(Object.entries(o).filter(([, v]) => v)).toString(); return s && "?" + s; };
export const address = (f: Partial<Filter>) => "/history" + query(f as Record<string, string>);

// What to ask the server for.
export function asked(f: Filter, now = new Date()) {
  const { when, from, to, q, ...rest } = f;
  const [a, b] = when === "own" ? [from, to] : when === "today" ? [iso(now), iso(now)] : when ? daysOf(when, now) : ["", ""];
  return "/api/me/viewings" + query({ ...rest, q: q.trim(), from: a, to: b });
}

// In groups by day, in the order given. Some have no date, because the media server didn't have one.
export function byDay(list: Viewing[]): { day: string; items: Viewing[] }[] {
  const out: { day: string; items: Viewing[] }[] = [];
  for (const v of list) {
    const day = v.at ? iso(new Date(v.at * 1000)) : "";
    if (out.at(-1)?.day !== day) out.push({ day, items: [] });
    out.at(-1)!.items.push(v);
  }
  return out;
}

// How something that wasn't finished, or only marked, differs from the rest.
export const remark = (v: Viewing) => v.byHand ? (v.at ? "marked by hand" : "") : !v.finished ? (v.length > 0 && v.position > 0 ? `stopped at ${Math.min(99, Math.round((v.position / v.length) * 100))}%` : "not finished") : v.again ? "watched again" : "";
