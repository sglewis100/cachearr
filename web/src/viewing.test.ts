import { expect, test } from "vitest";
import { address, any, asked, byDay, called, daysOf, hours, inBar, readFilter, remark, runs, scale, type Viewing } from "./viewing";

const now = new Date(2026, 11, 30, 21, 0);
const v: Viewing = { id: "1", kind: "episode", sport: "", title: "Night Gallery", year: 1969, season: 2, number: 5, episode: "", server: "Silo", device: "", at: now.getTime() / 1000, finished: true, byHand: false, measured: false, seconds: 0, length: 3000, position: 0, again: false, library: "", sends: [] };

test("names and times", () => {
  expect(called(v)).toBe("Night Gallery, S02E05");
  expect(called({ ...v, kind: "movie", title: "Charade", year: 1963 })).toBe("Charade (1963)");
  expect([0, 20, 1500, 3590, 5400, 35640].map(hours)).toEqual(["0 h", "1 min", "25 min", "1 h", "1.5 h", "9.9 h"]);
  expect([1500, 3600, 6780].map(runs)).toEqual(["25 min", "1 h", "1 h 53 min"]);
  expect(inBar({ from: "", to: "", movieTime: 5400, episodeTime: 3600, movies: 1, episodes: 2, sportTime: 0, sports: 0 })).toBe("1 movie (1.5 h), 2 episodes (1 h)");
  expect(inBar({ from: "", to: "", movieTime: 0, episodeTime: 0, movies: 0, episodes: 0, sportTime: 0, sports: 0 })).toBe("nothing watched");
});

test("a chart's lines", () => {
  expect([0, 1800, 7200, 9000, 100 * 3600].map(scale)).toEqual([{ step: 0.25, top: 0.5 }, { step: 0.25, top: 0.5 }, { step: 0.5, top: 2 }, { step: 1, top: 3 }, { step: 50, top: 100 }]);
});

test("filters keep their place in the address", () => {
  expect(daysOf("days", now)).toEqual(["2026-12-24", "2026-12-30"]);
  expect(daysOf("weeks", now)).toEqual(["2026-12-03", "2026-12-30"]);
  expect(daysOf("months", now)).toEqual(["2026-01-01", "2026-12-30"]);
  const to = address({ show: "Law & Order", when: "days" });
  expect(to).toBe("/history?show=Law+%26+Order&when=days");
  const f = readFilter(to.slice("/history".length));
  expect(f).toEqual({ ...any, show: "Law & Order", when: "days" });
  expect(asked(f, now)).toBe("/api/me/viewings?show=Law+%26+Order&from=2026-12-24&to=2026-12-30");
  expect(readFilter("?from=2026-12-29&to=2026-12-29&when=x").when).toBe("own");
  expect(asked({ ...any, from: "2026-01-01" }, now)).toBe("/api/me/viewings");
  expect(address({})).toBe("/history");
});

test("days and remarks", () => {
  expect(byDay([v, { ...v, id: "2" }, { ...v, id: "3", at: v.at - 86400 }, { ...v, id: "4", at: 0 }]).map((g) => [g.day, g.items.length])).toEqual([["2026-12-30", 2], ["2026-12-29", 1], ["", 1]]);
  expect([v, { ...v, again: true }, { ...v, byHand: true, again: true }, { ...v, finished: false, position: 1020 }, { ...v, finished: false }].map(remark)).toEqual(["", "watched again", "marked by hand", "stopped at 34%", "not finished"]);
});

test("sports in the history", () => {
  expect(called({ ...v, kind: "sport", title: "WWE Raw", episode: "WWE Raw #1704" })).toBe("WWE Raw #1704");
  expect(called({ ...v, kind: "sport", title: "UFC 331: Pereira vs Ankalaev", episode: "" })).toBe("UFC 331: Pereira vs Ankalaev");
});
