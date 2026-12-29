import { has, lines } from "./filter";

// One file of a release, and what a person or Cachearr says it is.
export type Matched = { name: string; size: number; season: number; episodes: number[]; movie: boolean };

// Names without the folder they all share, which is usually the release's own name again.
export function shortNames(names: string[]): string[] {
  const top = names[0]?.split("/")[0] + "/";
  return names.every((n) => n.startsWith(top)) ? names.map((n) => n.slice(top.length)) : names;
}

// The first episode that two files are set to, if any.
export function clash(files: Matched[]): string {
  const seen = new Set<string>();
  for (const f of files) for (const n of f.episodes) {
    const k = `S${String(f.season).padStart(2, "0")}E${String(n).padStart(2, "0")}`;
    if (seen.has(k)) return k;
    seen.add(k);
  }
  return "";
}

const dayLength = 24 * 3600;
export function age(at: number, now: number): string {
  const days = Math.max(0, Math.floor((now - at) / dayLength)), of = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;
  return days < 1 ? "less than a day" : days < 60 ? of(days, "day") : days < 730 ? of(Math.floor(days / 30.4), "month") : of(Math.floor(days / 365.25), "year");
}

// Most Usenet providers keep posts for years, but fewer and fewer of the oldest are still complete.
export const tooOld = (at: number, now: number) => at > 0 && now - at > 8 * 365 * dayLength;

type Row = { title: string; indexer: string; covers: string; state: string; usenet: boolean; size: number; posted: number };
export const anyFind = { text: "", state: "", quality: "", order: "" };
export function sift<R extends Row>(rows: R[], f: typeof anyFind): R[] {
  const list = rows.filter((r) => (!f.state || (f.state === "usenet" ? r.usenet : r.state === f.state)) && (!f.quality || lines(r.title) === f.quality) && has(`${r.title} ${r.indexer} ${r.covers}`, f.text));
  const by: Record<string, (a: R, b: R) => number> = { size: (a, b) => b.size - a.size, small: (a, b) => a.size - b.size, new: (a, b) => b.posted - a.posted, name: (a, b) => a.title.localeCompare(b.title) };
  return by[f.order] ? list.sort(by[f.order]) : list;
}
