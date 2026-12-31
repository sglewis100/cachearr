import { expect, test } from "vitest";
import { anyManaged, anyNews, asked, findManaged, findNews, type Managed, anyRelease, apply, extras, none, type Entry, has, inOrder, pick, providers, anyRequest, findRequests, justMe, waitingTitles, keptStatus, withStatus } from "./filter";

const entry = (title: string, x: Partial<Entry> = {}): Entry => ({ id: title, title, names: [], year: 2000, minutes: 100, genres: [], rating: "", votes: 0, status: "missing", added: 0, addedBy: "sam", ...x });
const file = { service: "TorBox", resolution: 2160, hdr: true, size: 54e9, score: 95, manual: false };
const list = [
  entry("X-Men", { genres: ["Action", "Science Fiction"], minutes: 104, status: "ready", file, added: 3 }),
  entry("The Matrix", { year: 1999, genres: ["Action"], minutes: 136, status: "ready", file: { ...file, resolution: 1080, hdr: false, size: 9e9, score: 70, manual: true }, added: 1 }),
  entry("Amélie", { year: 2001, names: ["Le Fabuleux Destin d'Amélie Poulain"], genres: ["Comedy"], minutes: 122, added: 2, addedBy: "alex" }),
  entry("Someday", { year: 0, minutes: 0, status: "unreleased" }),
];
const find = (f: Partial<typeof none>) => apply(list, { ...none, ...f }).map((e) => e.title);

test.each([
  ["amelie", ["Amélie"]], ["xmen", ["X-Men"]], ["x men", ["X-Men"]], ["fabuleux", ["Amélie"]], ["action 1999", ["The Matrix"]], ["comedy", ["Amélie"]], ["zzz", []],
])("search %s", (text, want) => expect(find({ text })).toEqual(want));

test.each<[Partial<typeof none>, string[]]>([
  [{ status: "ready" }, ["The Matrix", "X-Men"]], [{ status: "missing" }, ["Amélie"]], [{ status: "unreleased" }, ["Someday"]],
  [{ genres: ["Comedy", "Science Fiction"] }, ["Amélie", "X-Men"]], [{ from: "2000" }, ["Amélie", "X-Men"]], [{ to: "1999" }, ["The Matrix"]],
  [{ length: "medium" }, ["X-Men"]], [{ length: "short" }, []], [{ quality: "4k" }, ["X-Men"]], [{ hdr: "no" }, ["The Matrix"]], [{ size: "huge" }, ["X-Men"]],
  [{ rating: "R" }, []], [{ service: "TorBox" }, ["The Matrix", "X-Men"]], [{ chosen: "hand" }, ["The Matrix"]], [{ by: "alex" }, ["Amélie"]],
])("filter %j", (f, want) => expect(find(f)).toEqual(want));

test("sorting", () => {
  expect(find({})).toEqual(["Amélie", "The Matrix", "Someday", "X-Men"]);
  expect(find({ sort: "added" })[0]).toBe("X-Men");
  expect(find({ sort: "oldest" })).toEqual(["The Matrix", "X-Men", "Amélie", "Someday"]);
  expect(find({ sort: "size" })[0]).toBe("X-Men");
  expect(find({ sort: "score" }).slice(0, 2)).toEqual(["The Matrix", "X-Men"]);
});
test("counts filters in use", () => expect(extras({ ...none, text: "a", status: "ready", genres: ["A", "B"], from: "1990", to: "2000" })).toBe(3));

test("sorts seasons with the specials last", () => {
  const list = [0, 1, 2, 10].map((number) => ({ number }));
  expect(inOrder(list, "down").map((x) => x.number)).toEqual([10, 2, 1, 0]);
  expect(inOrder(list, "up").map((x) => x.number)).toEqual([1, 2, 10, 0]);
});

test("searches history by any of its words", () => {
  const line = "Cachearr linked Amélie Show. Season 2, episode 1: Amelie.S02E01.1080p on TorBox Dec 27";
  expect(["", "torbox linked", "s02e01 1080P", "AMELIE", "season 2 episode 1"].every((q) => has(line, q))).toBe(true);
  expect(has(line, "linked realdebrid")).toBe(false);
});

test("filters what a search found", () => {
  const r = (title: string, service = "", untried = "", reason = "") => ({ title, indexer: "Site", service, untried, reason });
  const list = [r("Film 2160p A", "TorBox"), r("Film 1080p B", "", "AllDebrid or Real-Debrid"), r("Film 720p C", "Real-Debrid"), r("Film 1080p D"), r("Film CAM", "TorBox", "", "This is a camera recording.")];
  const names = (f: Partial<typeof anyRelease>) => pick(list, { ...anyRelease, ...f }).map((x) => x.title.at(-1)).join("");
  expect(providers(list)).toEqual(["AllDebrid", "Real-Debrid", "TorBox"]);
  expect(names({})).toBe("ABCD");
  expect(names({ provider: "Real-Debrid" })).toBe("BC");
  expect(names({ provider: "TorBox" })).toBe("A");
  expect(names({ provider: "TorBox", state: "all" })).toBe("AM");
  expect([names({ state: "cached" }), names({ state: "untried" }), names({ state: "uncached" }), names({ state: "rejected" })]).toEqual(["AC", "B", "D", "M"]);
  expect([names({ quality: "4k" }), names({ quality: "1080p" }), names({ quality: "other", state: "all" })]).toEqual(["A", "BD", "M"]);
  expect(names({ text: "film b" })).toBe("B");
});

test("finds titles with a broken file, which also count as ready", () => {
  const list = [entry("A", { status: "ready", broken: true }), entry("B", { status: "ready" }), entry("C")];
  expect(apply(list, { ...none, status: "broken" }).map((e) => e.title)).toEqual(["A"]);
  expect(apply(list, { ...none, status: "ready" }).map((e) => e.title)).toEqual(["A", "B"]);
});

test("finds titles whose file could be better", () => {
  const list = [entry("A", { status: "ready", better: true }), entry("B", { status: "ready" })];
  expect(apply(list, { ...none, status: "better" }).map((e) => e.title)).toEqual(["A"]);
  expect(apply(list, { ...none, status: "ready" })).toHaveLength(2);
});

test("finds requests, and lists each waiting title once", () => {
  const r = (title: string, tmdbId: number, username: string, status: string, state = "", kind = "movie") => ({ title, tmdbId, username, name: username === "sam" ? "Sam Example" : "", status, state, kind, year: 2010 });
  const list = [r("Elf", 1, "sam", "pending"), r("Elf", 1, "kim", "pending"), r("Elf", 1, "kim", "pending", "", "show"), r("Up", 2, "sam", "approved", "ready"), r("Sintel", 3, "kim", "declined")];
  const found = (f: Partial<typeof anyRequest>) => findRequests(list, { ...anyRequest, ...f }).map((x) => x.title + x.username).join(" ");
  expect(found({ text: "example elf" })).toBe("Elfsam");
  expect(found({ who: "kim", state: "pending" })).toBe("Elfkim Elfkim");
  expect([found({ state: "ready" }), found({ state: "declined" }), found({ text: "2010 up" })]).toEqual(["Upsam", "Sintelkim", "Upsam"]);
  expect(waitingTitles(list, "").map((x) => x.username + x.kind)).toEqual(["sammovie", "kimshow"]);
  expect(waitingTitles(list, "kim")).toHaveLength(2);
  expect(findRequests([{ ...list[0]!, mine: true }, list[1]!], { ...anyRequest, who: justMe })).toHaveLength(1);
});

test("a show can have episodes in several states, and files of several kinds", () => {
  const list = [entry("A", { has: ["ready", "unreleased"], files: [{ service: "TorBox", resolution: 2160, score: 82 }, { service: "AllDebrid", resolution: 1080, score: 61 }] }), entry("B", { has: ["missing"], files: [] })];
  const found = (f: Partial<typeof none>) => apply(list, { ...none, ...f }).map((e) => e.title).join("");
  expect([found({ status: "ready" }), found({ status: "unreleased" }), found({ status: "missing" })]).toEqual(["A", "A", "B"]);
  expect([found({ quality: "4k", service: "TorBox" }), found({ quality: "4k", service: "AllDebrid" }), found({ score: "middle" }), found({ score: "low" })]).toEqual(["A", "", "A", ""]);
});

test("a link to a list can carry filters", () => {
  expect(asked("?status=ready")).toEqual({ ...none, status: "ready" });
  expect(asked("?service=TorBox&nonsense=1")?.service).toBe("TorBox");
  expect(asked("") ?? asked("?nonsense=1&genres=x")).toBeUndefined();
});

test("finds notifications by words, kind and whether they're read", () => {
  const n = (id: number, title: string, kind: string, read: boolean) => ({ id, title, kind, read, text: "Requested by Sam", link: "/", at: id });
  const list = [n(1, "Elf is ready to watch", "ready", false), n(2, "Elf has a better file", "upgraded", true), n(3, "Up is ready to watch", "ready", true)];
  const ids = (f: Partial<typeof anyNews>) => findNews(list, { ...anyNews, ...f }).map((x) => x.id);
  expect([ids({}), ids({ text: "sam ELF" }), ids({ kind: "ready" }), ids({ state: "unread" }), ids({ kind: "ready", state: "read" }), ids({ text: "dune" })]).toEqual([[1, 2, 3], [1, 2], [1, 3], [1], [3], []]);
});

test("finds titles from Sonarr and Radarr", () => {
  const t = (x: Partial<Managed>): Managed => ({ id: 1, title: "A", year: 2000, monitored: true, quality: "HD", genres: [], tags: [], files: 0, episodes: 0, size: 0, resolution: 0, added: 0, inLibrary: "", unknown: false, state: "new", ...x });
  const list = [t({ id: 1, title: "The Zebra", files: 3, episodes: 9, genres: ["Drama"] }), t({ id: 2, title: "An Apple", year: 2010, files: 9, episodes: 9, resolution: 2160, tags: ["kids"] }), t({ id: 3, title: "Moon", year: 0, monitored: false }), t({ id: 4, title: "Here", state: "here" })];
  const ids = (f: Partial<typeof anyManaged>) => findManaged(list, { ...anyManaged, ...f }).map((x) => x.id);
  expect(ids({})).toEqual([2, 3, 1]);
  expect(ids({ state: "" })).toEqual([2, 4, 3, 1]);
  expect([ids({ files: "some" }), ids({ files: "all" }), ids({ files: "none" })]).toEqual([[1], [2], [3]]);
  expect([ids({ monitored: "no" }), ids({ resolution: "4k" }), ids({ resolution: "lower" }), ids({ tag: "kids" }), ids({ genre: "Drama" })]).toEqual([[3], [2], [1], [2], [1]]);
  expect([ids({ from: "2005" }), ids({ to: "2005" }), ids({ text: "zebra 2000" })]).toEqual([[2], [1], [1]]);
  expect(ids({ sort: "newest" })).toEqual([2, 1, 3]);
});

test("sports share the status of movies and shows", () => {
  const saved = JSON.stringify({ ...none, status: "missing", genres: ["Drama"] });
  expect(keptStatus(saved, ["ready", "missing"])).toBe("missing");
  expect(keptStatus(withStatus(saved, "better"), ["ready", "missing"])).toBe("");
  expect(JSON.parse(withStatus(saved, "ready"))).toMatchObject({ status: "ready", genres: ["Drama"] });
  expect([keptStatus(null, ["ready"]), keptStatus("{", ["ready"]), JSON.parse(withStatus(null, "ready")).status]).toEqual(["", "", "ready"]);
});
