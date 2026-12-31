import { expect, test } from "vitest";
import { byDay } from "./calendar";
import { bySport, gets, inDays, inSport, picked, lacking, longDay, moved, ruleFor, scoreText, stateOf, type Program, type SportEvent } from "./sportwords";

const file = (part: string) => ({ part, service: "TorBox", hash: "", title: "", size: 1, score: 80, points: [], manual: false, linkedAt: 0 });

test("scores say how likely a file is", () => {
  expect([scoreText(0, 0), scoreText(3, 3), scoreText(7, 7), scoreText(10, 10), scoreText(4, 10)]).toEqual(["0 of 10, none", "3 of 10, low", "7 of 10, medium", "10 of 10, high", "4 to 10, by program"]);
});

test("what each event did to a score", () => {
  const m = (found: boolean, score: number) => ({ name: "", day: "2026-12-01", found, score });
  expect(moved([m(true, 9), m(true, 10), m(true, 10), m(false, 9)], 8).map((x) => x.text)).toEqual(["up to 9", "up to 10", "stays at 10", "down to 9"]);
  expect(moved([m(false, 0), m(false, 0)], 0).map((x) => x.text)).toEqual(["stays at 0", "stays at 0"]);
});

test("a fight card is ready once all its parts are", () => {
  const expects = ["Early Prelims", "Prelims", "Main Card"], e = (...parts: string[]) => ({ status: "available" as const, expects, files: parts.map(file) });
  expect(stateOf(e("Prelims"))).toEqual(["Partly ready", "warning"]);
  expect(lacking(e("Prelims"))).toEqual(["Early Prelims", "Main Card"]);
  expect(stateOf(e(...expects))[0]).toBe("Ready");
  expect(stateOf(e("Full event"))[0]).toBe("Ready");
  expect(stateOf({ status: "available", expects: [""], files: [file("")] })[0]).toBe("Ready");
});

test("clicked words make a rule", () => {
  const fits = (rule: string, name: string) => new RegExp(rule, "i").test(name);
  const one = ruleFor("WWE WrestleMania 42 Sunday", new Set([1]));
  expect([fits(one, "WWE WrestleMania XL"), fits(one, "WWE Raw #1753")]).toEqual([true, false]);
  const two = ruleFor("WWE Royal Rumble 2026", new Set([1, 2]));
  expect([fits(two, "WWE Royal Rumble 2025"), fits(two, "WWE Rumble Royal")]).toEqual([true, false]);
  expect(fits(ruleFor("WWE Raw #1753", new Set([1])), "WWE Drawn")).toBe(false);
  expect(fits(ruleFor("Q&A (Live) C++: Part", new Set([0, 1, 2])), "Q&A (Live) C++ again")).toBe(true);
  expect(ruleFor("WWE Raw", new Set())).toBe("");
});

test("events are grouped by the day they start here", () => {
  const e = (id: string, day: string, starts = 0) => ({ id, day, starts }) as SportEvent;
  const at = new Date(2026, 11, 30, 20).getTime() / 1000;
  expect(inDays([e("a", "2026-12-31", at), e("b", "2026-12-30"), e("c", "2026-12-29")]).map((d) => [d.day, d.events.length])).toEqual([["2026-12-30", 2], ["2026-12-29", 1]]);
  expect(longDay("2026-12-31", new Date(2026, 11, 31))).toMatch(/^Today, /);
});

test("what someone gets of a league", () => {
  const p = (name: string, action: Program["action"]) => ({ name, action }) as Program, l = { olympic: false, who: "all", medals: false, onlyTeams: false, teams: [], every: false, playoffs: true, programs: [] as Program[] };
  expect(gets({ ...l, programs: [p("Regular season", "teams"), p("Playoffs", "grab")], teams: [{ id: "1", name: "Philadelphia Eagles", kind: "team" }] })).toBe("Philadelphia Eagles, and every playoff game");
  expect(gets({ ...l, programs: [p("Regular games", "teams")] })).toBe("Nothing yet. Choose teams to follow.");
  expect(gets({ ...l, programs: [p("Raw", "grab"), p("NXT", "skip")] })).toBe("Raw");
  expect(gets({ ...l, olympic: true, who: "women", medals: true })).toBe("Women's medal rounds, at every Games");
});

test("sports in the calendar", () => {
  const list = byDay([{ day: "2026-12-30", kind: "sport", id: "E1", title: "UFC 335", name: "UFC", season: 0, number: 0, status: "stopped" }], "sport").get("2026-12-30")!;
  expect(list[0]).toMatchObject({ path: "/sports/events/E1", line: "UFC", status: "stopped" });
});

test("titles by sport and league", () => {
  const of = (sport: string, league: string) => ({ sport, league, leagueId: league.toLowerCase() });
  const list = [of("Soccer", "Premier League"), of("Combat", "WWE"), of("Combat", "UFC"), of("Combat", "WWE")];
  expect(bySport(list).map((g) => [g.league, g.items.length])).toEqual([["UFC", 1], ["WWE", 2], ["Premier League", 1]]);
  const n = (sport: string, league: string) => list.filter((x) => inSport(x, picked(list, { sport, league }))).length;
  expect([n("", ""), n("Combat", ""), n("Combat", "wwe"), n("", "wwe")]).toEqual([4, 3, 2, 2]);
  expect(picked(list, { sport: "Soccer", league: "wwe" })).toEqual({ sport: "Soccer", league: "" });
  expect(picked(list, { sport: "Golf", league: "pga" })).toEqual({ sport: "", league: "" });
});
