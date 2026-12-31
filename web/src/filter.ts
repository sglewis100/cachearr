// Searching, filtering and sorting for movies and TV shows.
export type Entry = {
  id: string; title: string; names: string[]; year: number; minutes: number; genres: string[];
  rating: string; votes: number; status: "ready" | "missing" | "unreleased" | "unwanted"; added: number; addedBy: string;
  broken?: boolean; better?: boolean;
  has?: string[]; // for shows, whose episodes can be in several states at once
  files?: { service: string; resolution: number; score: number }[]; // for shows
  file?: { service: string; resolution: number; hdr: boolean; size: number; score: number; manual: boolean; broken?: boolean; better?: boolean };
};
export const none = { text: "", status: "", sort: "title", genres: [] as string[], from: "", to: "", length: "", quality: "", hdr: "", size: "", service: "", chosen: "", by: "", rating: "", score: "" };
export type Filter = typeof none;

// Accents and punctuation don't matter, so "wall e" finds WALL·E and "amelie" finds Amélie.
export const plain = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase().replace(/['’]/g, "").replace(/[^\p{L}\p{N}]+/gu, " ").trim();

// has reports whether a text holds every word searched for.
export const has = (text: string, search: string) => { const t = plain(text); return plain(search).split(" ").every((w) => t.includes(w)); };

// inOrder sorts seasons, with the specials always last.
export const inOrder = <T extends { number: number }>(list: T[], order: string) =>
  [...list].sort((a, b) => Number(!a.number) - Number(!b.number) || (order === "up" ? a.number - b.number : b.number - a.number));

const minutes: Record<string, [number, number]> = { short: [1, 90], medium: [90, 120], long: [120, 150], epic: [150, Infinity] };
const bytes: Record<string, [number, number]> = { small: [0, 5e9], medium: [5e9, 20e9], large: [20e9, 50e9], huge: [50e9, Infinity] };
const within = (n: number, r?: [number, number]) => !r || (n >= r[0] && n < r[1]);
export const scores: Record<string, [number, number]> = { high: [80, Infinity], middle: [60, 80], low: [-Infinity, 60] };
export const quality = (n: number) => (n >= 2160 ? "4k" : n >= 1080 ? "1080p" : "lower");

export function matches(e: Entry, f: Filter): boolean {
  const all = plain([e.title, ...e.names, e.year || "", ...e.genres].join(" "));
  const joined = all.replaceAll(" ", "");
  const words = plain(f.text).split(" ").filter(Boolean);
  if (!words.every((w) => all.includes(w)) && !(words.length && joined.includes(words.join("")))) return false;
  if (f.status === "broken" ? !e.broken : f.status === "better" ? !e.better : f.status && !(e.has ?? [e.status]).includes(f.status)) return false;
  if (f.genres.length && !f.genres.some((g) => e.genres.includes(g))) return false;
  if (Number(f.from) && e.year < Number(f.from)) return false;
  if (Number(f.to) && (!e.year || e.year > Number(f.to))) return false;
  if (f.length && !within(e.minutes, minutes[f.length])) return false;
  if (f.rating && e.rating !== f.rating) return false;
  if (f.by && e.addedBy !== f.by) return false;
  const file = e.file;
  if ((f.quality || f.service || f.score) && !(e.files ?? (file ? [file] : [])).some((x) =>
    (!f.quality || quality(x.resolution) === f.quality) && (!f.service || x.service === f.service) && within(x.score, scores[f.score]))) return false;
  if (!file) return !(f.hdr || f.size || f.chosen);
  return (!f.hdr || file.hdr === (f.hdr === "yes")) && within(file.size, bytes[f.size]) && (!f.chosen || file.manual === (f.chosen === "hand"));
}

// "The Matrix" sorts under M.
const name = (e: Entry) => e.title.replace(/^(the|an?)\s+/i, "");
const byName = (a: Entry, b: Entry) => name(a).localeCompare(name(b), undefined, { numeric: true, sensitivity: "base" }) || a.year - b.year;
const orders: Record<string, (a: Entry, b: Entry) => number> = {
  title: byName, added: (a, b) => b.added - a.added, newest: (a, b) => b.year - a.year, oldest: (a, b) => (a.year || Infinity) - (b.year || Infinity) || 0,
  liked: (a, b) => b.votes - a.votes,
  size: (a, b) => (b.file?.size ?? -1) - (a.file?.size ?? -1), score: (a, b) => (a.file?.score ?? Infinity) - (b.file?.score ?? Infinity) || 0,
};

export const apply = (list: Entry[], f: Filter) => list.filter((e) => matches(e, f)).sort((a, b) => (orders[f.sort] ?? byName)(a, b) || byName(a, b));
// How many of the filters behind the Filters button are in use.
export const extras = (f: Filter) => f.genres.length + [f.from || f.to, f.length, f.quality, f.hdr, f.size, f.service, f.chosen, f.by, f.rating, f.score].filter(Boolean).length;

// What's being looked at: movies, shows, or both.
export type Kinds = "movies" | "shows" | "titles";

// fit drops the choices that these titles don't have, because nobody could see why nothing matches.
export function fit(f: Filter, what: Kinds, manage: boolean, list: Entry[]): Filter {
  const out = { ...f, genres: f.genres.filter((g) => list.some((e) => e.genres.includes(g))) }, files = what === "movies" && manage;
  if (what !== "movies") out.length = out.hdr = "";
  if (!files) out.size = out.chosen = "";
  if (!files && (out.sort === "size" || out.sort === "score")) out.sort = none.sort;
  if (!manage) { out.score = ""; if (out.status === "better") out.status = ""; }
  if (!list.some((e) => e.rating === out.rating)) out.rating = "";
  if (!list.some((e) => e.addedBy === out.by)) out.by = "";
  if (!list.some((e) => (e.files ?? (e.file ? [e.file] : [])).some((x) => x.service === out.service))) out.service = "";
  return out;
}

// A link to a list can carry filters, such as /movies?status=ready.
export function asked(query: string): Filter | undefined {
  const q = new URLSearchParams(query), f: Filter = { ...none };
  let some = false;
  for (const k of Object.keys(none) as (keyof Filter)[]) {
    const v = q.get(k);
    if (v && k !== "genres") { f[k] = v; some = true; }
  }
  return some ? f : undefined;
}

// The status chosen in the library. Movies, TV shows and sports share it until the browser tab is closed.
export function keptStatus(text: string | null, known: string[]) {
  try { const s = (JSON.parse(text ?? "{}") as Partial<Filter>).status ?? ""; return known.includes(s) ? s : ""; } catch { return ""; }
}
export function withStatus(text: string | null, status: string) {
  try { return JSON.stringify({ ...none, ...JSON.parse(text ?? "{}"), status }); } catch { return JSON.stringify({ ...none, status }); }
}

// Searching the requests people made.
export type Asked = { kind: string; tmdbId: number; title: string; year: number; username: string; name: string; mine?: boolean; status: string; state: string };
export const anyRequest = { text: "", who: "", state: "" };
export const justMe = "@me"; // no username can be this
const by = (r: Asked, who: string) => !who || (who === justMe ? !!r.mine : r.username === who);
export const findRequests = <R extends Asked>(list: R[], f: typeof anyRequest) => list.filter((r) =>
  by(r, f.who) && (!f.state || (r.status === "approved" ? r.state : r.status) === f.state) && has(`${r.title} ${r.year || ""} ${r.username} ${r.name} ${r.kind === "show" ? "tv show" : "movie"}`, f.text));

// One request for each title that's waiting. Approving it settles everyone's requests for it.
export const waitingTitles = <R extends Asked>(list: R[], who: string) => {
  const seen = new Set<string>();
  return list.filter((r) => r.status === "pending" && by(r, who) && !seen.has(r.kind + r.tmdbId) && !!seen.add(r.kind + r.tmdbId));
};

// Filtering what a search found.
export type Pickable = { title: string; indexer: string; service: string; untried?: string; reason: string; covers?: string };
export const anyRelease = { text: "", provider: "", state: "good", quality: "" };
export const lines = (title: string) => (/\b(2160p|4k|uhd)\b/i.test(title) ? "4k" : /\b1080[pi]\b/i.test(title) ? "1080p" : /\b720p\b/i.test(title) ? "720p" : "other");
const waiting = (r: Pickable) => r.untried?.split(" or ") ?? [];

// Every debrid service that has one of the releases, or may have it.
export const providers = (list: Pickable[]) => [...new Set(list.flatMap((r) => [r.service, ...waiting(r)]).filter(Boolean))].sort();

export function pick<R extends Pickable>(list: R[], f: typeof anyRelease): R[] {
  const states: Record<string, (r: R) => boolean> = {
    good: (r) => !r.reason, cached: (r) => !r.reason && !!r.service, untried: (r) => !r.reason && !r.service && !!r.untried,
    uncached: (r) => !r.reason && !r.service && !r.untried, rejected: (r) => !!r.reason, all: () => true,
  };
  return list.filter((r) => states[f.state]!(r) && (!f.provider || r.service === f.provider || waiting(r).includes(f.provider)) && (!f.quality || lines(r.title) === f.quality) && has(`${r.title} ${r.indexer} ${r.covers ?? ""}`, f.text));
}

export type News = { id: number; kind: string; title: string; text: string; by?: string; link: string; at: number; read: boolean; waits?: { name: string; at: number }[] };
export const anyNews = { text: "", kind: "", state: "" };

// Every word has to be somewhere in the title or the text.
export function findNews(list: News[], f: typeof anyNews) {
  const words = f.text.toLowerCase().split(/\s+/).filter(Boolean);
  return list.filter((n) => (!f.kind || n.kind === f.kind) && (!f.state || n.read === (f.state === "read")) && words.every((w) => `${n.title} ${n.text} ${n.by ?? ""}`.toLowerCase().includes(w)));
}

// A title in Sonarr or Radarr. Only a new one can be chosen.
export type Managed = { id: number; title: string; year: number; monitored: boolean; quality: string; genres: string[]; tags: string[]; files: number; episodes: number; size: number; resolution: number; added: number; inLibrary: string; unknown: boolean; state: "new" | "here" | "queued" | "unknown" };
export const anyManaged = { text: "", state: "new", monitored: "", files: "", resolution: "", quality: "", genre: "", tag: "", from: "", to: "", sort: "" };

const managedOrders: Record<string, (a: Managed, b: Managed) => number> = {
  added: (a, b) => b.added - a.added, newest: (a, b) => b.year - a.year, oldest: (a, b) => (a.year || 9999) - (b.year || 9999), size: (a, b) => b.size - a.size,
};

export function findManaged(list: Managed[], f: typeof anyManaged) {
  const files = (t: Managed) => (!t.files ? "none" : t.files >= t.episodes ? "all" : "some");
  const title = (a: Managed, b: Managed) => a.title.replace(/^(the|an?) /i, "").localeCompare(b.title.replace(/^(the|an?) /i, ""));
  return list.filter((t) => (!f.state || t.state === f.state) && (!f.monitored || t.monitored === (f.monitored === "yes")) && (!f.files || files(t) === f.files)
    && (!f.resolution || (t.files > 0 && quality(t.resolution) === f.resolution)) && (!f.quality || t.quality === f.quality) && (!f.genre || t.genres.includes(f.genre)) && (!f.tag || t.tags.includes(f.tag))
    && (!f.from || t.year >= Number(f.from)) && (!f.to || (t.year > 0 && t.year <= Number(f.to))) && has(`${t.title} ${t.year}`, f.text))
    .sort((a, b) => managedOrders[f.sort]?.(a, b) || title(a, b));
}
