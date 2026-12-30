import { has, lines } from "./filter";

// One file of a release, and what a person or Cachearr says it is.
export type Matched = { name: string; size: number; season: number; episodes: number[]; part?: number; movie: boolean; seconds?: number; unread?: boolean };

// How long the files of a release should run, by season/number, and by an empty name for a movie.
export type Lengths = { minutes: Record<string, number>; usual?: Record<string, number> };

// What a file's length says about what it's set to. Files that are parts of one episode count together.
export function runs(f: Matched, files: Matched[], l: Lengths): { text: string; off: boolean } | undefined {
  if (f.unread) return { text: "Its length couldn't be read. You can still link it.", off: false };
  if (!f.seconds) return undefined;
  const min = (s: number) => Math.max(1, Math.round(s / 60)), text = `${min(f.seconds)} min`;
  const parts = f.episodes.length === 1 ? files.filter((x) => x.season === f.season && x.episodes.length === 1 && x.episodes[0] === f.episodes[0]) : [f];
  const list = f.movie ? [l.minutes[""] ?? 0] : f.episodes.map((e) => l.minutes[`${f.season}/${e}`] ?? 0), should = list.length && list.every((m) => m > 0) ? list.reduce((a, b) => a + b, 0) : 0;
  if (!should) return { text, off: false };
  if (parts.some((x) => !x.seconds)) return { text: `${text}. The parts together should be about ${should} min.`, off: false };
  const total = parts.reduce((n, x) => n + x.seconds!, 0), ratio = total / 60 / should, usual = (l.usual?.[f.season] ?? 0) / 100;
  const off = should >= 5 && total >= 60 && (ratio <= 0.6 || ratio >= 1.6) && !(!f.movie && usual > 0 && ratio / usual > 0.8 && ratio / usual < 1.25);
  return { text: parts.length > 1 ? `${text}. The parts are ${min(total)} min together, and should be about ${should}.` : `${text}, should be about ${should}`, off };
}

// Names without the folder they all share, which is usually the release's own name again.
export function shortNames(names: string[]): string[] {
  const top = names[0]?.split("/")[0] + "/";
  return names.every((n) => n.startsWith(top)) ? names.map((n) => n.slice(top.length)) : names;
}

type Placed = Pick<Matched, "season" | "episodes" | "part">;
const spots = (f: Placed) => f.episodes.map((n) => `S${String(f.season).padStart(2, "0")}E${String(n).padStart(2, "0")}`);

// The files that share an episode with another one, which can only be right if each is a part of it.
export function sharing<F extends Placed>(files: F[]): Map<string, F[]> {
  const by = new Map<string, F[]>();
  for (const f of files) for (const k of spots(f)) by.set(k, [...(by.get(k) ?? []), f]);
  return new Map([...by].filter(([, l]) => l.length > 1));
}

// The first episode that several files are set to without being its parts 1, 2 and so on.
export function clash(files: Placed[]): string {
  for (const [k, l] of sharing(files)) if (l.some((f) => f.episodes.length > 1) || l.map((f) => f.part ?? 0).sort((a, b) => a - b).some((p, n) => p !== n + 1)) return k;
  return "";
}

export const twiceText = (k: string) => `Several files are set to ${k}. Keep one, or say which part of the episode each file is.`;

const dayLength = 24 * 3600;
export function age(at: number, now: number): string {
  const days = Math.max(0, Math.floor((now - at) / dayLength)), of = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;
  return days < 1 ? "less than a day" : days < 60 ? of(days, "day") : days < 730 ? of(Math.floor(days / 30.4), "month") : of(Math.floor(days / 365.25), "year");
}

// Most Usenet providers keep posts for years, but fewer and fewer of the oldest are still complete.
export const tooOld = (at: number, now: number) => at > 0 && now - at > 8 * 365 * dayLength;

type Row = { title: string; indexer: string; covers: string; state: string; usenet: boolean; size: number; posted: number; extent?: string; seasons?: number[] };
export const anyFind = { text: "", state: "", type: "", contains: "", quality: "", order: "" };
// Whether a release has what was asked for: a whole series holds whole seasons too. With a season, it has to be that one.
const contains = (r: Row, what: string, season: number) => what === "season" ? (r.extent === "series" || r.extent === "season") && (!season || !!r.seasons?.includes(season)) : r.extent === what;
export function sift<R extends Row>(rows: R[], f: typeof anyFind, season = 0): R[] {
  const list = rows.filter((r) => (!f.state || r.state === f.state) && (!f.type || (f.type === "usenet") === r.usenet) && (!f.contains || contains(r, f.contains, season)) && (!f.quality || lines(r.title) === f.quality) && has(`${r.title} ${r.indexer} ${r.covers}`, f.text));
  const by: Record<string, (a: R, b: R) => number> = { size: (a, b) => b.size - a.size, small: (a, b) => a.size - b.size, new: (a, b) => b.posted - a.posted, name: (a, b) => a.title.localeCompare(b.title) };
  return by[f.order] ? list.sort(by[f.order]) : list;
}
