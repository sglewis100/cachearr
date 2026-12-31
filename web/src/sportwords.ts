import type { Point } from "./api";
import { iso } from "./calendar";

export type SportFile = { part: string; service: string; hash: string; title: string; size: number; score: number; points: Point[]; manual: boolean; linkedAt: number };
export type SportEvent = {
  id: string; leagueId: string; league: string; sport: string; programId: string; program: string; name: string; day: string; starts: number; ends: number; venue: string; home: string; away: string;
  status: "skipped" | "waiting" | "wanted" | "working" | "available" | "stopped"; note: string; byHand: number; always: boolean; alwaysProgram: boolean; profile: string; parts: string; expects: string[]; files: SportFile[];
  score: number; counted: number; appears: "movie" | "show"; hasResult: boolean; searchedAt: number; nextAt: number; misses: number; pictures: boolean; added: number; archived: boolean;
};
export type Program = { id: string; league: string; name: string; heading: string; own: boolean; rule: string; weekly: boolean; action: Action; always: boolean; appears: "movie" | "show"; parts: string; cards: boolean; score: number; ready: number; events: number; example: string };
export type Action = "grab" | "teams" | "optional" | "skip";
export type Team = { id: string; name: string; kind: "team" | "fighter" };
export type League = {
  id: string; name: string; sport: string; country: string; olympic: boolean; onlyTeams: boolean; every: boolean; playoffs: boolean; who: string; mixed: boolean; medals: boolean; begin: string; profile: string; length: string; highlights: boolean;
  keep: number; lost: number; feed: string; readAt: number; note: string; teams: Team[]; programs: Program[]; ready: number; looking: number; next: SportEvent | null; low: number; high: number;
};
export type Move = { name: string; day: string; found: boolean; score: number };
export type Why = { id: string; name: string; league: string; leagueId: string; low: number; high: number; start: number; off: boolean; moves: Move[]; next: SportEvent | null; programs: Why[] };

export const level = (n: number) => (n <= 0 ? "none" : n < 4 ? "low" : n < 8 ? "medium" : "high");
export const scoreText = (low: number, high: number) => (low === high ? `${low} of 10, ${level(low)}` : `${low} to ${high}, by program`);
export const tells: Record<string, string> = {
  none: "No cached file is expected. Cachearr still looks.", low: "A cached file is unlikely within 3 days. You may miss most events.",
  medium: "It could go either way. Some events turn up within 3 days, some don't.", high: "A cached file almost always turns up within 3 days.",
};

// Each of these events with what it did to the score. Shown is what's left of a longer list, so the first one
// says what it led to.
export const moved = (list: Move[], start: number) => list.map((m, n) => {
  const before = n ? list[n - 1]!.score : m.found ? m.score - 1 : m.score + 1;
  const same = n ? before === m.score : (m.found && m.score === 10 && start === 10) || (!m.found && m.score === 0 && start === 0);
  return { ...m, text: same ? `stays at ${m.score}` : `${m.found ? "up" : "down"} to ${m.score}` };
});

const states: Record<SportEvent["status"], [string, string]> = { available: ["Ready", "ok"], working: ["Working on it", "accent"], wanted: ["Looking", "warning"], waiting: ["Not aired yet", "unknown"], stopped: ["No longer looking", "unknown"], skipped: ["Not wanted", "unknown"] };

// The parts an event still lacks. The whole card in one file has them all.
export const lacking = (e: Pick<SportEvent, "expects" | "files">) => (e.files.some((f) => f.part === "Full event") ? [] : e.expects.filter((p) => p && !e.files.some((f) => f.part === p)));
export function stateOf(e: Pick<SportEvent, "status" | "expects" | "files">): [string, string] {
  return e.status === "available" && e.expects.length > 1 && lacking(e).length > 0 ? ["Partly ready", "warning"] : states[e.status];
}

const at = (s: number) => new Date(s * 1000);
// The day an event starts where the person is. Without a time, it's the day it's listed on.
export const dayOf = (e: Pick<SportEvent, "day" | "starts">) => (e.starts ? iso(at(e.starts)) : e.day);
export const clock = (e: Pick<SportEvent, "starts">) => (e.starts ? at(e.starts).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" }) : "");
export function longDay(day: string, now = new Date()) {
  const d = new Date(day + "T00:00:00"), far = d.getFullYear() !== now.getFullYear();
  const text = d.toLocaleDateString(undefined, { weekday: "long", month: "long", day: "numeric", year: far ? "numeric" : undefined });
  const near = [["Yesterday", -1], ["Today", 0], ["Tomorrow", 1]].find(([, n]) => iso(new Date(now.getFullYear(), now.getMonth(), now.getDate() + (n as number))) === day);
  return near ? `${near[0]}, ${d.toLocaleDateString(undefined, { month: "long", day: "numeric" })}` : text;
}
export const shortDay = (day: string) => new Date(day + "T00:00:00").toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" });

export function inDays(list: SportEvent[]): { day: string; events: SportEvent[] }[] {
  const out: { day: string; events: SportEvent[] }[] = [];
  for (const e of list) {
    const day = dayOf(e);
    if (out.at(-1)?.day !== day) out.push({ day, events: [] });
    out.at(-1)!.events.push(e);
  }
  return out;
}

// What of a league someone gets, in a line.
// What a score is, in the user's own words.
export const aboutScores = "Confidence estimates how likely Cachearr is to find an event, from 0 to 10. It goes up by 1 when a file turns up within 3 days of the event, and down by 1 when none does. It's only for your reference: Cachearr always tries to get everything you've asked for.";

export function gets(l: Pick<League, "olympic" | "who" | "medals" | "onlyTeams" | "teams" | "every" | "playoffs" | "programs">) {
  if (l.olympic) return `${{ all: "Men's and women's", men: "Men's", women: "Women's" }[l.who] ?? "All"} ${l.medals ? "medal rounds" : "events"}, at every Games`;
  const on = l.programs.filter((p) => p.action === "grab"), names = l.teams.map((t) => t.name).join(", "), byTeam = l.programs.some((p) => p.action === "teams");
  if (l.onlyTeams) return names || "No teams yet";
  if (l.every) return "Every game";
  if (byTeam) {
    const playoffs = l.playoffs && l.programs.some((p) => (p.action === "teams" || p.action === "grab") && /playoff|finals/i.test(p.name));
    return names ? names + (playoffs ? ", and every playoff game" : "") : playoffs ? "Every playoff game" : on.length ? `${on.length} ${on.length === 1 ? "program" : "programs"}` : "Nothing yet. Choose teams to follow.";
  }
  if (!on.length) return "Nothing yet";
  return on.length > 3 ? `${on.length} programs` : on.map((p) => p.name).join(", ");
}

export const actions: Record<Action, string> = { grab: "Grab", teams: "Followed teams only", optional: "Off for now", skip: "Never" };
export const lengths = [{ value: "full", label: "Full event" }, { value: "condensed", label: "Condensed, without the breaks" }, { value: "both", label: "Both, as two entries" }];
export const starts = [{ value: "future", label: "Future events only" }, { value: "last30", label: "Last 30 days, and all future events" }];

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
// The RegEx for names that have all the words clicked, in their order. A word counts only as a whole.
export function ruleFor(name: string, on: ReadonlySet<number>) {
  const edge = (c: string | undefined) => (/[a-z0-9]/i.test(c ?? "") ? "\\b" : "");
  return name.split(/\s+/).filter((_, n) => on.has(n)).map((w) => w.replace(/[:,;.]+$/, "") || w).map((w) => edge(w[0]) + escape(w) + edge(w.at(-1))).join(".*");
}

export type OfLeague = { sport: string; league: string; leagueId: string };

// bySport puts titles under their league, with the leagues of one sport next to each other.
export function bySport<T extends OfLeague>(list: T[]) {
  const groups = new Map<string, OfLeague & { items: T[] }>();
  for (const x of list) {
    const g = groups.get(x.leagueId);
    if (g) g.items.push(x);
    else groups.set(x.leagueId, { sport: x.sport, league: x.league, leagueId: x.leagueId, items: [x] });
  }
  return [...groups.values()].sort((a, b) => a.sport.localeCompare(b.sport) || a.league.localeCompare(b.league));
}

export type Picked = { sport: string; league: string };
// picked drops a sport or a league that isn't there, and a league of another sport.
export function picked(list: OfLeague[], p: Picked): Picked {
  const sport = list.some((x) => x.sport === p.sport) ? p.sport : "";
  return { sport, league: list.some((x) => x.leagueId === p.league && (!sport || x.sport === sport)) ? p.league : "" };
}
export const inSport = (x: OfLeague, p: Picked) => (!p.sport || x.sport === p.sport) && (!p.league || x.leagueId === p.league);
