import { expect, test } from "vitest";
import { allowedFor, menuOf, pages, tabsOf } from "./menu";

const readonly = ["library.view"], limited = [...readonly, "requests.create"], full = [...limited, "requests.approve", "library.manage", "blacklist.manage"];
const admin = [...full, "users.manage", "integrations.manage", "system.manage"];
const names = (p: string[]) => menuOf(allowedFor(p)).map((x) => x.name);
const tabs = (p: string[], path: string) => { const a = allowedFor(p); return tabsOf(a, a.find((x) => x.path === path))?.tabs.map((x) => x.name); };

test("the menu for each role", () => {
  expect(names(admin)).toEqual(["Home", "Library", "Lists", "Calendar", "Requests", "Watch History", "Admin", "Settings", "My Profile"]);
  expect(names(full)).toEqual(["Home", "Library", "Lists", "Calendar", "Requests", "Watch History", "Admin", "My Profile"]);
  expect(names(limited)).toEqual(["Home", "Library", "Lists", "Calendar", "Requests", "Watch History", "Notifications", "My Profile"]);
  expect(names(readonly)).toEqual(["Home", "Library", "Lists", "Calendar", "Wanted", "Watch History", "Notifications", "My Profile"]);
});

test("the tabs for each role", () => {
  expect(tabs(admin, "/files")).toEqual(["Notifications", "File Health", "Blacklist", "Activity", "Tasks"]);
  expect(tabs(full, "/notifications")).toEqual(["Notifications", "File Health", "Blacklist"]);
  expect(tabs(limited, "/wanted")).toEqual(["Requests", "Wanted"]);
  for (const [p, path] of [[limited, "/notifications"], [readonly, "/wanted"], [admin, "/movies"], [admin, "/settings/users"], [admin, "/"]] as const) expect(tabs([...p], path)).toBeUndefined();
});

test("every address from before is still there", () => {
  for (const p of ["/movies", "/shows", "/lists", "/calendar", "/wanted", "/requests", "/history", "/notifications", "/files", "/blacklist", "/tasks", "/activity"]) expect(pages.some((x) => x.path === p)).toBe(true);
});
