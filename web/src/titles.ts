import type { Kind } from "./requests";

// A title on a list, with how it stands here.
export type Title = { kind: Kind; tmdbId: number; title: string; year: number; poster: string; genres: string[] | null; id?: string; state?: "ready" | "some" | "missing" | "unreleased" | "unwanted"; request?: { id: string; mine: boolean; get?: string }; declined?: boolean; who?: string; won?: boolean };
export type Rights = { may: "" | "add" | "request"; approve: boolean; left: number; until: number };
export type Deed = "open" | "add" | "request" | "remove" | "approve" | "";

export const deeds: Record<Exclude<Deed, "">, string> = { open: "Open", add: "Add", request: "Request", remove: "Remove request", approve: "Approve" };

// The one button a title has.
export function deed(t: Title, r: Rights): Deed {
  if (t.id) return "open";
  if (!t.tmdbId) return "";
  if (t.request) return t.request.mine ? "remove" : "approve"; // others' requests only come to those who may approve them
  return r.may;
}

// The small line under a title.
export function standing(t: Title): [string, string] | undefined {
  if (t.id) return ({ ready: ["Ready to watch", "ok"], some: ["Partly ready", "warning"], missing: ["Looking", "warning"], unreleased: ["Not released yet", "unknown"], unwanted: ["Not wanted", "unknown"] } as Record<string, [string, string]>)[t.state ?? ""];
  if (t.request) return ["Waiting for approval", "accent"];
  if (t.declined) return ["Declined", "error"];
  if (t.state === "unreleased") return ["Not released yet", "unknown"];
  return undefined;
}

export type Sieve = { text: string; genre: string; from: string; to: string; absent: boolean };
export const everyTitle: Sieve = { text: "", genre: "", from: "", to: "", absent: false };
const plain = (s: string) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

export function sift(list: Title[], f: Sieve) {
  const words = plain(f.text).split(/\s+/).filter(Boolean), from = Number(f.from) || 0, to = Number(f.to) || 9999;
  return list.filter((t) => words.every((w) => plain(t.title).includes(w)) && (!f.genre || t.genres?.includes(f.genre)) && (!f.absent || !t.id) && (!f.from && !f.to || t.year >= from && t.year <= to && t.year > 0));
}

// The titles of a collection that everything would be done with.
export const lacking = (list: Title[]) => list.filter((t) => t.tmdbId > 0 && !t.id && !t.request);

export type Category = { name: string; items: Title[] };

// A festival has many prizes with one winner each, which go together. What competed for them comes after.
export function festival(list: Category[]) {
  const one = list.filter((c) => c.items.every((t) => t.won)), rest = list.filter((c) => !one.includes(c));
  return one.length < 4 ? { prizes: [], rest: list } : { prizes: one.flatMap((c) => c.items.map((t) => ({ prize: c.name, t }))), rest };
}
