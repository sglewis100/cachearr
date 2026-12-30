import { expect, test } from "vitest";
import { actor, outcome, tally, upcoming, pace, clock, language, lengthNote, listed, counts, brightness, requestState, words, activityKind, activityKinds, actionsOf, searchWords, around, news, length, soon, when } from "./words";

const some = (n: number, season: number, status: string, airAt = 1) => Array.from({ length: n }, () => ({ season, status, airAt }));

test.each([
  [[...some(204, 1, "ready"), ...some(7, 0, "skipped")], "204 episodes ready (0 episodes missing, 7 specials missing)"],
  [[...some(3, 1, "ready"), ...some(1, 1, "missing"), ...some(2, 1, "unaired", 200)], "3 episodes ready (1 episode missing)"],
  [[...some(1, 2, "ready"), ...some(9, 1, "skipped"), ...some(2, 0, "ready"), ...some(1, 0, "missing"), ...some(4, 0, "skipped", 0)], "1 episode and 2 specials ready (0 episodes missing, 9 episodes not wanted, 1 special missing)"],
  [[...some(5, 9, "ready"), ...some(40, 8, "old")], "5 episodes ready (0 episodes missing, 40 older episodes not kept)"],
  [[...some(1, 2, "ready"), ...some(3, 1, "skipped", -40003200)], "1 episode ready (0 episodes missing, 3 episodes not wanted)"], // from 1968
])("counts a show %#", (list, want) => expect(tally(list, 100)).toBe(want));

test("says what airs next", () => {
  const e = { season: 2, number: 3, title: "The Man Arrives", aired: "2026-03-12" };
  expect(upcoming(e, new Date(2026, 2, 12, 23), "en-US")).toBe("Season 2, Episode 3 - The Man Arrives airs on Thursday, 3/12/2026");
  expect(upcoming({ ...e, title: "TBA" }, new Date(2026, 2, 13), "en-US")).toBe("Season 2, Episode 3 aired on Thursday, 3/12/2026");
});

test("says how a search of a whole show went", () => {
  const e = { note: "Nothing found yet." };
  expect(outcome(1, [])).toBe("Found the missing episode.");
  expect(outcome(4, [])).toBe("Found all 4 missing episodes.");
  expect(outcome(4, [e])).toBe("Found 3 of 4 missing episodes. Cachearr will keep looking for the rest.");
  expect(outcome(1, [e])).toBe("Nothing found yet. Cachearr will keep looking.");
});

test("counts broken files, and says how fast files are checked", () => {
  const e = (health: string) => ({ season: 1, status: "ready", airAt: 1, copy: { health } });
  expect(tally([e(""), e("broken"), e("wrong"), e("suspect")], 9)).toBe("4 episodes ready (2 with a broken file, 0 episodes missing)");
  expect(pace(214, 30)).toContain("about 8 files a day");
  expect(pace(1, 30)).toContain("about 1 file a day");
  expect(pace(5, 0)).toBe("");
});

test("describes a file in a preview", () => {
  expect([clock(5), clock(754.9), clock(3729)]).toEqual(["0:05", "12:34", "1:02:09"]);
  expect(language("")).toBe("");
  expect(language("not a language")).toBe("not a language");
  expect(lengthNote(44 * 60, 60)).toBe("");
  expect(lengthNote(3 * 60, 6)).toBe("");
  expect(lengthNote(6000, 0)).toBe("");
  expect(lengthNote(44 * 60, 104)).toContain("runs 44 min, but it should be about 104 min");
});

test("joins names", () => {
  expect([listed([]), listed(["A"]), listed(["A", "B"]), listed(["A", "B", "C"])]).toEqual(["", "A", "A and B", "A, B and C"]);
});

test("a show's card counts episodes and specials apart", () => {
  const s = { working: false, ready: 206, missing: 7, specialsReady: 2, specialsMissing: 7, broken: 0, searching: 0, specialsSearching: 0, next: null };
  expect(counts(s)).toEqual([["204 episodes ready, 0\u00a0missing", "ok"], ["2 specials ready, 7\u00a0missing", "warning"]]);
  expect(counts({ ...s, ready: 1, missing: 1, specialsReady: 0, specialsMissing: 0, broken: 1 })).toEqual([["1 broken", "error"], ["1 episode ready, 1\u00a0missing", "warning"]]);
  expect(counts({ ...s, ready: 0, missing: 0, specialsReady: 0, specialsMissing: 0, next: {} })).toEqual([["Not aired yet", "unknown"]]);
  expect(counts({ ...s, ready: 10, missing: 64, specialsReady: 0, specialsMissing: 0, working: true, searching: 12 })).toEqual([["Working on it", "accent"], ["10 episodes ready, 12\u00a0searching, 52\u00a0missing", "warning"]]);
  expect(counts({ ...s, working: true })[0]).toEqual(["Working on it", "accent"]);
  expect(counts({ ...s, ready: 0, missing: 0, specialsReady: 0, specialsMissing: 0, working: true })).toEqual([["Working on it", "accent"]]);
});

test("tells whether a logo needs a backing, ignoring what can't be seen", () => {
  expect(brightness([255, 255, 255, 255, 0, 0, 0, 0])).toBe("light");
  expect(brightness([0, 0, 0, 255, 255, 255, 255, 0])).toBe("dark");
  expect(brightness([255, 160, 0, 255])).toBe("");
  expect(brightness([0, 0, 0, 0])).toBe("");
});

test("request states", () => {
  const r = (status: string, state = "", kind = "movie") => requestState({ status, state, kind })[0];
  expect(r("pending")).toBe("Waiting for approval");
  expect(r("declined")).toBe("Declined");
  expect(r("approved", "looking")).toBe("Approved, looking for it");
  expect(r("approved", "ready", "show")).toBe("Episodes are ready to watch");
});

test("puts every activity in a kind, and leaves no kind empty", () => {
  expect(Object.keys(words).filter((a) => !activityKind(a))).toEqual([]);
  expect(activityKinds.filter((k) => !actionsOf(k).length)).toEqual([]);
  expect(activityKind("movie.server_told")).toBe("Services");
  expect(activityKind("user.requests_changed")).toBe("Users");
});

test("finds activity by how it reads", () => {
  expect(searchWords("Signed  elf")).toEqual([{ text: "signed", actions: ["user.signed_in", "user.signed_out"] }, { text: "elf", actions: [] }]);
});

test("cuts an entry around the name it's about", () => {
  const cut = (action: string, actor: string, subject: string, detail = "", subjectName = "", subjectId = "") => { const x = around({ id: 1, at: 0, action, actor, subject, detail, subjectName, subjectId }); return [x.before, x.name, x.after]; };
  expect(cut("show.wanted", "fay", "24", "Season 24")).toEqual(["chose to get Season 24 of ", "24", ""]);
  expect(cut("movie.linked", "Cachearr", "Elf", "Elf.2003")).toEqual(["linked ", "Elf", ": Elf.2003"]);
  expect(cut("user.details_changed", "ann", "sam", "name", "Sam", "1")).toEqual(["changed the name of ", "Sam (sam)", ""]);
  expect(cut("user.details_changed", "ann", "sam", "name", "Sam")).toEqual(["changed the name of ", "Sam (sam) (Deleted)", ""]);
  expect(cut("user.deleted", "ann", "sam")).toEqual(["removed the user ", "sam", ""]);
  expect(cut("user.details_changed", "sam", "sam", "name")).toEqual(["changed their name", "", ""]);
  expect(cut("user.signed_in", "sam", "")).toEqual(["signed in", "", ""]);
  expect(cut("movie.server_told", "Cachearr", "", "Silo")).toEqual(["told Silo about the change", "", ""]);
});

test("marks people who are gone, but never Cachearr itself", () => {
  const e = { id: 1, at: 0, action: "user.signed_in", subject: "", detail: "" };
  expect(actor({ ...e, actor: "Test" })).toBe("Test (Deleted)");
  expect(actor({ ...e, actor: "sam", actorName: "Sam", actorId: "1" })).toBe("Sam (sam)");
  expect(actor({ ...e, actor: "Cachearr" })).toBe("Cachearr");
});

test("what a metadata refresh brought", () => {
  expect(news({ changed: false, added: 0, updated: 0 })).toBe("Nothing had changed.");
  expect(news({ changed: true, added: 0, updated: 0 })).toBe("The details were updated.");
  expect(news({ changed: true, added: 1, updated: 2 })).toBe("1 new episode, 2 episodes updated.");
});

test("says when a task ran and when it runs next", () => {
  const now = new Date(2026, 11, 30, 9, 5), at = (h: number, m: number, d = 30) => new Date(2026, 11, d, h, m).getTime() / 1000;
  const text = (s: string) => s.replace(/\u202f/g, " ");
  expect([length(300), length(60), length(3600), length(21600)]).toEqual(["5 minutes", "1 minute", "1 hour", "6 hours"]);
  expect([when(at(8, 59), now), when(at(3, 0, 29), now)].map(text)).toEqual(["8:59 AM", "Dec 29, 3:00 AM"]);
  expect([soon(at(9, 5), now), soon(at(9, 6), now), soon(at(9, 15), now), soon(at(14, 44), now), soon(at(3, 0, 31), now)].map(text)).toEqual(["any moment", "in 1 minute", "in 10 minutes", "at 2:44 PM", "tomorrow, 3:00 AM"]);
});
