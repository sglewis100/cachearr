import { expect, test } from "vitest";
import { byDay, monthDays, type CalendarDate } from "./calendar";

const ep = (day: string, number: number, more: Partial<CalendarDate> = {}): CalendarDate => ({ day, kind: "episode", id: "S1", title: "Show", season: 2, number, name: "", status: "waiting", ...more });

test("a month's page holds whole weeks from the chosen first day", () => {
  const sunday = monthDays(2026, 11, 0); // December 2026 starts on a Tuesday
  expect([sunday.length, sunday[0]!.day, sunday[0]!.outside, sunday[2]!.day, sunday[2]!.outside, sunday.at(-1)!.day]).toEqual([35, "2026-11-29", true, "2026-12-01", false, "2027-01-02"]);
  expect(monthDays(2026, 11, 1)[0]!.day).toBe("2026-11-30");
  expect(monthDays(2026, 1, 0)).toHaveLength(28); // February fits exactly
  const spring = monthDays(2027, 2, 0).map((d) => d.day); // clocks change this month
  expect(new Set(spring).size).toBe(spring.length);
});

test("episodes and releases of one title share a line", () => {
  const movie = (release: CalendarDate["release"]): CalendarDate => ({ day: "2026-12-05", kind: "movie", id: "M1", title: "Film", release, season: 0, number: 0, status: "ready" });
  const days = byDay([ep("2026-12-01", 1, { name: "Pilot" }), ep("2026-12-02", 2, { status: "ready" }), ep("2026-12-02", 3, { status: "missing" }), ep("2026-12-03", 4), ep("2026-12-03", 6), ep("2026-12-04", 7, { name: "TBA" }), movie("digital"), movie("physical")], "");
  const show = (d: string) => days.get(d)!.map((e) => [e.path, e.line, e.status]);
  expect(show("2026-12-01")).toEqual([["/shows/S1?episode=2x1", "S02E01 - Pilot", "waiting"]]);
  expect(show("2026-12-02")).toEqual([["/shows/S1?episode=2x0", "S02E02 to E03", "missing"]]);
  expect(show("2026-12-03")).toEqual([["/shows/S1?episode=2x0", "2 episodes", "waiting"]]);
  expect(show("2026-12-04")).toEqual([["/shows/S1?episode=2x7", "S02E07", "waiting"]]);
  expect(show("2026-12-05")).toEqual([["/movies/M1", "Digital release, Physical release", "ready"]]);
  expect(byDay([ep("2026-12-01", 1), movie("digital")], "movie").size).toBe(1);
});
