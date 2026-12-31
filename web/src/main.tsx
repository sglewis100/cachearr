import { StrictMode, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { useApi, api, ApiError, message, signedOut, startLive, type Status, type User } from "./api";
import "./app.css";
import { Activity } from "./activity";
import { Calendar } from "./calendarpage";
import { Entry, Home, Personal } from "./pages";
import { MoviePage, Movies } from "./movies";
import { ShowPage, Shows } from "./shows";
import { FileHealth } from "./health";
import { WatchHistory } from "./history";
import { Requests, usePending } from "./requests";
import { Lists } from "./lists";
import { Notifications, useUnread } from "./inbox";
import { Settings, SettingsTop } from "./settings";
import { Services } from "./services";
import { Wizard } from "./wizard";
import { setCustom, show, startAppearance, type Custom } from "./skins";
import { follow, Logo, Problem, reveal, useAction } from "./ui";
import { Blacklist } from "./blacklist";
import { Finder } from "./finder";
import { ApiGuide } from "./keys";
import { Wanted } from "./wanted";
import { Leaving, unsaved } from "./unsaved";
import { Users } from "./users";
import { Tasks } from "./tasks";

startAppearance();

const pages = [
  { path: "/", name: "Home", need: "" },
  { path: "/movies", name: "Movies", need: "library.view" },
  { path: "/shows", name: "TV Shows", need: "library.view" },
  { path: "/lists", name: "Lists", need: "library.view" },
  { path: "/calendar", name: "Calendar", need: "library.view" },
  { path: "/wanted", name: "Wanted", need: "library.view" },
  { path: "/requests", name: "Requests", need: "requests.create" },
  { path: "/history", name: "Watch History", need: "" },
  { path: "/notifications", name: "Notifications", need: "" },
  { path: "/files", name: "File Health", need: "library.manage" },
  { path: "/blacklist", name: "Blacklist", need: "blacklist.manage" },
  { path: "/settings/services", name: "Services", need: "integrations.manage", within: "/settings" },
  { path: "/settings/users", name: "Users", need: "users.manage", within: "/settings" },
  { path: "/settings", name: "Settings", need: "system.manage" },
  { path: "/tasks", name: "Tasks", need: "system.manage" },
  { path: "/activity", name: "Activity", need: "system.manage" },
  { path: "/profile/api", name: "API Guide", need: "", within: "/profile" },
  { path: "/profile", name: "My Profile", need: "" },
] as { path: string; name: string; need: string; within?: string }[]; // within: a tab there, not in the menu

function App() {
  const [status, setStatus] = useState<Status>();
  const [me, setMe] = useState<User | null>();
  const [error, setError] = useState("");
  const [path, setPath] = useState(location.pathname);
  const [leaving, setLeaving] = useState<() => void>(); // what to do once unsaved changes are dealt with
  const [visit, setVisit] = useState(0); // goes up with every link, so a page can open what its address names
  const here = useRef(path);
  here.current = path;

  const move = (p: string) => { history.pushState(null, "", p); setPath(p.split("?")[0]!); setVisit((n) => n + 1); window.scrollTo(0, 0); };
  const guard = (then: () => void) => (unsaved() ? setLeaving(() => then) : then());
  const load = async () => {
    setError("");
    try {
      const s = await api<Status>("GET", "/api/status");
      setStatus(s);
      setMe(s.setupRequired ? null : await api<User>("GET", "/api/me").catch((e) => { if (e instanceof ApiError && e.status === 401) return null; throw e; }));
    } catch (e) { setError(message(e)); }
  };
  useEffect(() => {
    void load();
    const out = () => setMe(null), back = () => {
      const to = location.pathname;
      if (!unsaved()) return setPath(to);
      history.pushState(null, "", here.current); // stay until the person decides
      setLeaving(() => () => move(to));
    };
    signedOut.addEventListener("out", out);
    window.addEventListener("popstate", back);
    return () => { signedOut.removeEventListener("out", out); window.removeEventListener("popstate", back); };
  }, []);
  const id = me?.id;
  const made = useApi<Custom[]>(id ? "/api/skins" : "", "skins").data;
  useEffect(() => { if (status) setCustom((id && made) || (status.skin ? [status.skin] : [])); }, [made, id, status?.skin]);
  useEffect(() => (id ? startLive() : undefined), [id]);
  useEffect(() => {
    if (status) show({ mode: me?.mode || status.appearance.mode, skin: me?.skin || status.appearance.skin });
  }, [status, me?.mode, me?.skin]);

  if (error) return <main className="entry"><Logo /><Problem>{error}</Problem><button onClick={load}>Try again</button></main>;
  if (!status || me === undefined) return null;
  if (!me) return <Entry key={String(status.setupRequired)} setup={status.setupRequired} onDone={(u) => { if (status.setupRequired) move("/wizard"); setStatus({ ...status, setupRequired: false }); setMe(u); }} />;

  const go = (p: string) => guard(() => move(p));
  const allowed = pages.filter((p) => !p.need || me.permissions?.includes(p.need));
  const one = /^\/(movies|shows|settings\/users)\/[A-Z0-9]+$/.test(path); // the page of one title or person
  const page = allowed.find((p) => p.path === path) ?? allowed.find((p) => (one || ["/settings", "/settings/services", "/profile", "/lists"].includes(p.path)) && path.startsWith(p.path + "/"));
  if (path === "/wizard" && me.permissions?.includes("system.manage")) return <Wizard go={go} />;
  return <><Shell {...{ me, status, setMe, setStatus, go, guard, allowed, page, path, visit }} />{leaving && <Leaving onStay={() => setLeaving(undefined)} onLeave={() => { setLeaving(undefined); leaving(); }} />}</>;
}

type ShellProps = { me: User; status: Status; setMe: (u: User | null) => void; setStatus: (s: Status) => void; go: (p: string) => void; guard: (then: () => void) => void; allowed: typeof pages; page?: (typeof pages)[number]; path: string; visit: number };
function Shell({ me, status, setMe, setStatus, go, guard, allowed, page, path, visit }: ShellProps) {
  const act = useAction();
  const badges: Record<string, [number, string]> = { "/requests": [usePending(me), "waiting"], "/notifications": [useUnread(), "unread"] };
  const menu = useRef<HTMLUListElement>(null);
  useEffect(() => reveal(menu.current), [page]);
  useEffect(() => { document.title = page ? `${page.name} · Cachearr` : "Cachearr"; }, [page, path]);
  const link = (p: string) => follow(p, go);
  return (
    <div className="shell">
      <nav aria-label="Main">
        <a className="brand" href="/" onClick={link("/")}><Logo small />Cachearr</a>
        {me.permissions?.includes("library.view") && <Finder me={me} go={go} />}
        <ul ref={menu}>{allowed.filter((p) => !p.within).map((p) => { const [n, what] = badges[p.path] ?? [0, ""]; return <li key={p.path}><a href={p.path} aria-current={p === page || p.path === page?.within ? "page" : undefined} onClick={link(p.path)}>{p.name}{n > 0 && <span className="badge"><span aria-hidden="true">{n > 99 ? "99+" : n}</span><span className="hidden">, {n} {what}</span></span>}</a></li>; })}</ul>
        <div className="who"><span title={me.username}>{me.username}</span><small>{/^\d/.test(status.version) ? `Version ${status.version}` : status.version}</small><button disabled={act.busy} onClick={() => guard(() => void act.run(async () => { await api("DELETE", "/api/session"); setMe(null);
          // Load the page again, so the sign-in form is always the current version and password managers see a new page.
          setTimeout(() => location.assign("/")); }))}>Sign Out</button>{act.error && <Problem>{act.error}</Problem>}</div>
      </nav>
      <main>
        {!page && <div className="empty"><h1>Page not found</h1><p>It may have moved, or your account can't open it.</p><button onClick={() => go("/")}>Go home</button></div>}
        {page?.path === "/" && <Home me={me} go={go} />}
        {page?.path === "/movies" && (path === "/movies" ? <Movies key={visit} me={me} go={go} /> : <MoviePage key={path} id={path.slice(8)} me={me} go={go} />)}
        {page?.path === "/shows" && (path === "/shows" ? <Shows key={visit} me={me} go={go} /> : <ShowPage key={`${path} ${visit}`} id={path.slice(7)} me={me} go={go} />)}
        {page?.path === "/lists" && <Lists path={path} me={me} go={go} />}
        {page?.path === "/calendar" && <Calendar go={go} />}
        {page?.path === "/files" && <FileHealth me={me} go={go} />}
        {page?.path === "/wanted" && <Wanted me={me} go={go} />}
        {page?.path === "/blacklist" && <Blacklist go={go} />}
        {page?.path === "/profile/api" && <ApiGuide go={go} />}
        {page?.path === "/history" && <WatchHistory key={visit} go={go} />}
        {page?.path === "/notifications" && <Notifications go={go} />}
        {(page?.path === "/settings" || page?.within === "/settings") && <SettingsTop path={path} go={go} />}
        {page?.path === "/requests" && <Requests me={me} go={go} />}
        {page?.path === "/settings" && <Settings path={path} status={status} onStatus={setStatus} go={go} />}
        {page?.path === "/settings/services" && <Services me={me} path={path} go={go} />}
        {page?.path === "/settings/users" && <Users me={me} path={path} go={go} />}
        {page?.path === "/tasks" && <Tasks go={go} />}
        {page?.path === "/activity" && <Activity me={me} go={go} />}
        {page?.path === "/profile" && <Personal me={me} path={path} status={status} onMe={setMe} go={go} />}
      </main>
    </div>
  );
}

createRoot(document.getElementById("root")!).render(<StrictMode><App /></StrictMode>);
