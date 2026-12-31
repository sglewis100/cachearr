// What's in the menu. Pages that belong together share one item, and show as tabs there. Each keeps the address
// it always had.
export type Page = { path: string; name: string; need: string; within?: string }; // within: a tab there, not in the menu

export const pages: Page[] = [
  { path: "/", name: "Home", need: "" },
  { path: "/library", name: "Library", need: "library.view" },
  { path: "/movies", name: "Library", need: "library.view", within: "/library" },
  { path: "/shows", name: "Library", need: "library.view", within: "/library" },
  { path: "/sports", name: "Library", need: "library.view", within: "/library" },
  { path: "/lists", name: "Lists", need: "library.view" },
  { path: "/calendar", name: "Calendar", need: "library.view" },
  { path: "/requests", name: "Requests", need: "requests.create" },
  { path: "/wanted", name: "Wanted", need: "library.view", within: "/requests" },
  { path: "/history", name: "Watch History", need: "" },
  { path: "/admin", name: "Admin", need: "library.manage" },
  { path: "/notifications", name: "Notifications", need: "", within: "/admin" },
  { path: "/files", name: "File Health", need: "library.manage", within: "/admin" },
  { path: "/blacklist", name: "Blacklist", need: "blacklist.manage", within: "/admin" },
  { path: "/activity", name: "Activity", need: "system.manage", within: "/admin" },
  { path: "/tasks", name: "Tasks", need: "system.manage", within: "/admin" },
  { path: "/settings/services", name: "Services", need: "integrations.manage", within: "/settings" },
  { path: "/settings/users", name: "Users", need: "users.manage", within: "/settings" },
  { path: "/settings", name: "Settings", need: "system.manage" },
  { path: "/profile/api", name: "API Guide", need: "", within: "/profile" },
  { path: "/profile", name: "My Profile", need: "" },
];

export const allowedFor = (permissions: string[] = []) => pages.filter((p) => !p.need || permissions.includes(p.need));

// In the menu, a page whose group someone can't open stands on its own.
export const menuOf = (allowed: Page[]) => allowed.filter((p) => !p.within || !allowed.some((o) => o.path === p.within));

// The tabs of the group a page is in, if it's one that's shown that way. The group's own page comes first if it has something of its own.
export function tabsOf(allowed: Page[], page?: Page): { of: Page; tabs: Page[] } | undefined {
  const of = allowed.find((p) => p.path === (page?.within ?? page?.path));
  if (!of || (of.path !== "/admin" && of.path !== "/requests")) return undefined;
  const inside = allowed.filter((p) => p.within === of.path);
  return { of, tabs: of.path === "/admin" ? inside : [of, ...inside] };
}
