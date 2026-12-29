import { expect, test } from "vitest";
import { age, anyFind, clash, sharing, shortNames, sift, tooOld } from "./match";

const file = (season: number, ...episodes: number[]) => ({ name: "x", size: 1, season, episodes, movie: false });
test("finds two files for one episode", () => {
  expect(clash([file(1, 1, 2), file(1, 3), file(2, 1), file(1), file(1)])).toBe("");
  expect(clash([file(1, 1, 2), file(1, 2)])).toBe("S01E02");
});

test("leaves out a folder that every file shares", () => {
  expect(shortNames(["A/1.mkv", "A/b/2.mkv"])).toEqual(["1.mkv", "b/2.mkv"]);
  expect(shortNames(["A/1.mkv", "2.mkv"])).toEqual(["A/1.mkv", "2.mkv"]);
  expect(shortNames([])).toEqual([]);
});

const day = 86400, now = 20000 * day;
test.each([[0.5, "less than a day"], [1, "1 day"], [45, "45 days"], [100, "3 months"], [3000, "8 years"]])("age %s", (n, want) => expect(age(now - n * day, now)).toBe(want));
test("warns about old posts, not about those without a date", () => {
  expect([tooOld(0, now), tooOld(now - 100 * day, now), tooOld(now - 4000 * day, now)]).toEqual([false, false, true]);
});

test("filters and sorts what an interactive search found", () => {
  const row = (title: string, state: string, size: number, posted: number, usenet = false) => ({ title, state, size, posted, usenet, indexer: "I", covers: "" });
  const rows = [row("B 1080p", "cached", 5, 1), row("A 2160p", "own", 9, 3, true), row("C", "cached", 7, 2, true)];
  const names = (f: Partial<typeof anyFind>) => sift(rows, { ...anyFind, ...f }).map((r) => r.title[0]).join("");
  expect([names({}), names({ state: "cached" }), names({ type: "usenet" }), names({ quality: "4k" }), names({ order: "size" }), names({ order: "small" }), names({ order: "new" }), names({ order: "name" }), names({ text: "c" })])
    .toEqual(["BAC", "BC", "AC", "A", "ACB", "BCA", "ACB", "ABC", "C"]);
});

test("what a release contains", () => {
  const row = (title: string, extent: string, seasons: number[] = []) => ({ title, extent, seasons, state: "cached", size: 1, posted: 1, usenet: false, indexer: "I", covers: "" });
  const rows = [row("A", "series", [1, 2]), row("B", "season", [2]), row("C", "episodes"), row("D", "")];
  const names = (contains: string, season = 0, type = "") => sift(rows, { ...anyFind, contains, type }, season).map((r) => r.title).join("");
  expect([names(""), names("series"), names("season"), names("season", 1), names("episodes"), names("season", 0, "torrent"), names("season", 0, "usenet")]).toEqual(["ABCD", "A", "AB", "A", "C", "AB", ""]);
});

test("files that are parts of one episode", () => {
  const f = (episodes: number[], part?: number) => ({ season: 2, episodes, part });
  expect(clash([f([19], 1), f([19], 2), f([20])])).toBe("");
  expect(clash([f([19]), f([19], 2)])).toBe("S02E19");
  expect(clash([f([19], 1), f([19], 1)])).toBe("S02E19");
  expect(clash([f([19], 1), f([19, 20], 2)])).toBe("S02E19");
  expect([...sharing([f([19], 1), f([19], 2), f([20])]).keys()]).toEqual(["S02E19"]);
});
