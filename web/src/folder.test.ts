import { expect, test } from "vitest";
import { sort } from "./folder";

test("puts what needs a decision apart from what's clear", () => {
  const f = (season: number, episode: number, state: "plays" | "broken" | "", has?: { same: boolean }) => ({ season, episodes: episode ? [episode] : [], state, has: has ? { path: "x", quality: "", score: 0, ...has } : null });
  const found = [f(1, 2, "plays"), f(1, 1, "plays"), f(1, 3, "plays", { same: false }), f(0, 0, "plays"), f(1, 4, "broken"), f(1, 5, "plays", { same: true })];
  expect(sort(found, [true, true, false, false, false, false].map((take) => ({ take })))).toEqual({ ready: [1, 0], choice: [3, 2], not: [4, 5] });
});
