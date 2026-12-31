export type CalendarDate = { day: string; kind: "movie" | "episode" | "sport"; id: string; title: string; release?: "cinema" | "digital" | "physical"; season: number; number: number; name?: string; airAt?: number; status: "ready" | "missing" | "waiting" | "stopped" };
export type Entry = { key: string; path: string; title: string; line: string; kind: CalendarDate["kind"]; status: CalendarDate["status"] };

const two = (n: number) => String(n).padStart(2, "0");
export const iso = (d: Date) => `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;

// The first day of the week, as JavaScript counts: 0 is Sunday.
export function weekStart(locale?: string) {
  try {
    const l = new Intl.Locale(locale ?? navigator.language) as Intl.Locale & { getWeekInfo?: () => { firstDay: number }; weekInfo?: { firstDay: number } };
    return ((l.getWeekInfo?.() ?? l.weekInfo)?.firstDay ?? 7) % 7;
  } catch { return 0; }
}

// Every day on a month's page: whole weeks, so a few days of the months around it too.
export function monthDays(year: number, month: number, start: number) {
  const first = new Date(year, month, 1), lead = (first.getDay() - start + 7) % 7;
  const weeks = Math.ceil((lead + new Date(year, month + 1, 0).getDate()) / 7);
  return Array.from({ length: weeks * 7 }, (_, n) => { const d = new Date(year, month, 1 - lead + n); return { day: iso(d), date: d, outside: d.getMonth() !== first.getMonth() }; });
}

const releases = { cinema: "In cinemas", digital: "Digital release", physical: "Physical release" };
const plain = /^(tba|tbd|episode \d+)?$/i;

function line(list: CalendarDate[]) {
  const a = list[0]!, b = list[list.length - 1]!;
  if (a.kind === "movie") return list.length === 1 ? releases[a.release!] : list.map((d) => releases[d.release!]).join(", ");
  if (a.kind === "sport") return a.airAt ? `${a.name}, ${new Date(a.airAt * 1000).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" })}` : a.name ?? "";
  const code = `S${two(a.season)}E${two(a.number)}`;
  if (list.length === 1) return plain.test(a.name?.trim() ?? "") ? code : `${code} - ${a.name!.trim()}`;
  if (list.every((d, n) => d.season === a.season && d.number === a.number + n)) return `${code} to E${two(b.number)}`;
  return `${list.length} episodes`;
}

// Where a line leads: to the episode, to the season of several, or to the title.
function page(list: CalendarDate[]) {
  const a = list[0]!;
  if (a.kind === "movie") return `/movies/${a.id}`;
  if (a.kind === "sport") return `/sports/events/${a.id}`;
  return `/shows/${a.id}${list.every((d) => d.season === a.season) ? `?episode=${a.season}x${list.length === 1 ? a.number : 0}` : ""}`;
}

// What to show on each day. A show's episodes on one day share a line, and so do a movie's releases.
export function byDay(list: CalendarDate[], only: "" | CalendarDate["kind"]) {
  const groups = new Map<string, CalendarDate[]>();
  for (const d of list) {
    if (only && d.kind !== only) continue;
    const key = `${d.day} ${d.kind} ${d.id}`;
    groups.set(key, [...(groups.get(key) ?? []), d]);
  }
  const days = new Map<string, Entry[]>();
  for (const [key, g] of groups) {
    const a = g[0]!, some = (s: CalendarDate["status"]) => g.some((d) => d.status === s);
    days.set(a.day, [...(days.get(a.day) ?? []), { key, path: page(g), title: a.title, line: line(g), kind: a.kind, status: some("missing") ? "missing" : some("waiting") ? "waiting" : some("stopped") ? "stopped" : "ready" }]);
  }
  return days;
}
