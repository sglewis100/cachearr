import { expect, test } from "vitest";
import { deed, everyTitle, festival, lacking, sift, standing, type Rights, type Title } from "./titles";

const t = (x: Partial<Title> = {}): Title => ({ kind: "movie", tmdbId: 1, title: "Amélie", year: 2001, poster: "", genres: ["Comedy"], ...x });
const adds: Rights = { may: "add", approve: true, left: -1, until: 0 }, asks: Rights = { ...adds, may: "request", approve: false }, looks: Rights = { ...asks, may: "" };

test("a title has one button, for what this person can do", () => {
  expect(deed(t({ id: "X", request: { id: "r", mine: true } }), adds)).toBe("open");
  expect(deed(t({ id: "X" }), looks)).toBe("open");
  expect(deed(t(), adds)).toBe("add");
  expect(deed(t(), asks)).toBe("request");
  expect(deed(t({ declined: true }), asks)).toBe("request");
  expect(deed(t({ request: { id: "r", mine: true } }), asks)).toBe("remove");
  expect(deed(t({ request: { id: "r", mine: false } }), adds)).toBe("approve");
  expect(deed(t(), looks)).toBe("");
  expect(deed(t({ tmdbId: 0 }), adds)).toBe("");
});

test("the line under it says how it stands", () => {
  expect(standing(t({ id: "X", state: "some" }))?.[0]).toBe("Partly ready");
  expect(standing(t({ declined: true }))?.[0]).toBe("Declined");
  expect(standing(t({ state: "unreleased", request: { id: "r", mine: true } }))?.[0]).toBe("Waiting for approval");
  expect(standing(t())).toBeUndefined();
});

test("lists can be narrowed down", () => {
  const list = [t(), t({ title: "Heat", year: 1995, genres: ["Crime"], id: "X" }), t({ title: "Someday", year: 0, genres: null })];
  const names = (f: object) => sift(list, { ...everyTitle, ...f }).map((x) => x.title);
  expect(names({})).toHaveLength(3);
  expect(names({ text: "amelie" })).toEqual(["Amélie"]);
  expect(names({ genre: "Crime" })).toEqual(["Heat"]);
  expect(names({ from: "1996" })).toEqual(["Amélie"]);
  expect(names({ to: "2000" })).toEqual(["Heat"]);
  expect(names({ absent: true })).toEqual(["Amélie", "Someday"]);
});

test("a collection is completed with what isn't here or asked for", () => {
  expect(lacking([t(), t({ id: "X" }), t({ request: { id: "r", mine: false } }), t({ tmdbId: 0 })])).toHaveLength(1);
});

test("a festival's prizes go together", () => {
  const won = (name: string) => ({ name, items: [t({ won: true })] });
  const f = festival([won("Golden Lion"), won("Best Actor"), won("Best Actress"), won("Best Screenplay"), { name: "In Competition", items: [t(), t()] }]);
  expect(f.prizes.map((p) => p.prize)).toEqual(["Golden Lion", "Best Actor", "Best Actress", "Best Screenplay"]);
  expect(f.rest.map((c) => c.name)).toEqual(["In Competition"]);
  expect(festival([won("Best Picture")]).rest).toHaveLength(1);
});
