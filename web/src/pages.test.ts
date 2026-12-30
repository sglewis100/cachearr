import { expect, test } from "vitest";
import { best } from "./finder";
import { guess } from "./folder";
import { command } from "./keys";
import { grouped } from "./wanted";

const t = (title: string, year = 2000, names: string[] = []) => ({ path: `/movies/${title}${year}`, title, names, year, show: false });

test("the menu's search puts the title itself first", () => {
  const list = [t("Another Batman Story"), t("Batman Begins"), t("The Batman"), t("Batman", 1989), t("Amélie", 2001, ["Le Fabuleux Destin d'Amélie Poulain"])];
  expect(best(list, "batman").map((x) => x.title)).toEqual(["Batman", "The Batman", "Batman Begins", "Another Batman Story"]);
  expect(best(list, "amelie").map((x) => x.title)).toEqual(["Amélie"]);
  expect(best(list, "fabuleux")).toHaveLength(1);
  expect(best(list, "  ")).toEqual([]);
  expect(best(list, "batman", 2)).toHaveLength(2);
});

test("a folder's name becomes something to search for", () => {
  expect(guess("Big Buck Bunny (2008) {tmdb-10378}")).toBe("Big Buck Bunny");
  expect(guess("Somebody [1080p]")).toBe("Somebody");
  expect(guess("(500)")).toBe("(500)");
});

test("missing episodes go together under their show", () => {
  const m = { id: "a", title: "A", year: 1, season: 0, number: 0, working: false, note: "", searchedAt: 0, nextAt: 0 };
  const g = grouped([{ ...m, kind: "movie" }, { ...m, kind: "episode", id: "s", season: 1, number: 1 }, { ...m, kind: "episode", id: "s", season: 1, number: 2 }]);
  expect(g.map((x) => [x.key, x.list.length])).toEqual([["movies/a", 1], ["shows/s", 2]]);
});

test("the API guide's examples are whole commands", () => {
  const p = (name: string, type: string, must: boolean) => ({ name, type, must, say: "" });
  expect(command({ method: "GET", path: "/api/movies/{id}", group: "", say: "", reads: true }, "http://x")).toBe('curl -H "Authorization: Bearer YOUR_KEY" "http://x/api/movies/ID"');
  expect(command({ method: "POST", path: "/api/movies", group: "", say: "", reads: false, body: [p("tmdbId", "number", true), p("profile", "text", false)] }, "http://x")).toBe(`curl -X POST -H "Authorization: Bearer YOUR_KEY" -d '{"tmdbId":1}' "http://x/api/movies"`);
});
