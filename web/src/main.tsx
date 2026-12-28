import { StrictMode, useEffect, useState, type MouseEvent } from "react";
import { createRoot } from "react-dom/client";
import { api, ApiError, message, signedOut, startLive, type Status, type User } from "./api";
import "./app.css";
import { Activity, Entry, Home, Personal } from "./pages";
import { MoviePage, Movies } from "./movies";
import { ShowPage, Shows } from "./shows";
import { FileHealth } from "./health";
import { Requests, usePending } from "./requests";
import { Settings } from "./settings";
import { Services } from "./services";
import { show, startAppearance } from "./skins";
import { Logo, Problem, useAction } from "./ui";
import { Users } from "./users";

startAppearance();

const pages = [
  { path: "/", name: "Home", need: "" },
  { path: "/movies", name: "Movies", need: "library.view" },
  { path: "/shows", name: "TV shows", need: "library.view" },
  { path: "/requests", name: "Requests", need: "requests.create" },
  { path: "/files", name: "File health", need: "library.manage" },
  { path: "/services", name: "Services", need: "integrations.manage" },
  { path: "/users", name: "Users", need: "users.manage" },
  { path: "/settings", name: "Settings", need: "system.manage" },
  { path: "/activity", name: "Activity", need: "system.manage" },
  { path: "/you", name: "Your settings", need: "" },
];

function App() {
  const [status, setStatus] = useState<Status>();
  const [me, setMe] = useState<User | null>();
  const [error, setError] = useState("");
  const [path, setPath] = useState(location.pathname);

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
    const out = () => setMe(null), back = () => setPath(location.pathname);
    signedOut.addEventListener("out", out);
    window.addEventListener("popstate", back);
    return () => { signedOut.removeEventListener("out", out); window.removeEventListener("popstate", back); };
  }, []);
  const id = me?.id;
  useEffect(() => (id ? startLive() : undefined), [id]);
  useEffect(() => {
    if (status) show({ mode: me?.mode || status.appearance.mode, skin: me?.skin || status.appearance.skin });
  }, [status, me?.mode, me?.skin]);

  if (error) return <main className="entry"><Logo /><Problem>{error}</Problem><button onClick={load}>Try again</button></main>;
  if (!status || me === undefined) return null;
  if (!me) return <Entry key={String(status.setupRequired)} setup={status.setupRequired} onDone={(u) => { setStatus({ ...status, setupRequired: false }); setMe(u); }} />;

  const go = (p: string) => { history.pushState(null, "", p); setPath(p); window.scrollTo(0, 0); };
  const allowed = pages.filter((p) => !p.need || me.permissions?.includes(p.need));
  const page = allowed.find((p) => p.path === path || ((p.path === "/movies" || p.path === "/shows") && path.startsWith(p.path + "/") && /^\/[a-z]+\/[A-Z0-9]+$/.test(path)));
  return <Shell {...{ me, status, setMe, setStatus, go, allowed, page, path }} />;
}

type ShellProps = { me: User; status: Status; setMe: (u: User | null) => void; setStatus: (s: Status) => void; go: (p: string) => void; allowed: typeof pages; page?: (typeof pages)[number]; path: string };
function Shell({ me, status, setMe, setStatus, go, allowed, page, path }: ShellProps) {
  const act = useAction();
  const pending = usePending(me);
  useEffect(() => { document.title = page ? `${page.name} · Cachearr` : "Cachearr"; }, [page, path]);
  const link = (p: string) => (e: MouseEvent) => { if (e.metaKey || e.ctrlKey || e.shiftKey || e.button) return; e.preventDefault(); go(p); };
  return (
    <div className="shell">
      <nav aria-label="Main">
        <a className="brand" href="/" onClick={link("/")}><Logo small />Cachearr</a>
        <ul>{allowed.map((p) => <li key={p.path}><a href={p.path} aria-current={p === page ? "page" : undefined} onClick={link(p.path)}>{p.name}{p.path === "/requests" && pending > 0 && <span className="badge"><span aria-hidden="true">{pending}</span><span className="hidden">, {pending} waiting</span></span>}</a></li>)}</ul>
        <div className="who"><span title={me.username}>{me.username}</span><button disabled={act.busy} onClick={() => act.run(async () => { await api("DELETE", "/api/session"); setMe(null); go("/"); })}>Sign out</button>{act.error && <Problem>{act.error}</Problem>}</div>
      </nav>
      <main>
        {!page && <div className="empty"><h1>Page not found</h1><p>It may have moved, or your account can't open it.</p><button onClick={() => go("/")}>Go home</button></div>}
        {page?.path === "/" && <Home me={me} go={go} />}
        {page?.path === "/movies" && (path === "/movies" ? <Movies me={me} go={go} /> : <MoviePage key={path} id={path.slice(8)} me={me} go={go} />)}
        {page?.path === "/shows" && (path === "/shows" ? <Shows me={me} go={go} /> : <ShowPage key={path} id={path.slice(7)} me={me} go={go} />)}
        {page?.path === "/files" && <FileHealth me={me} go={go} />}
        {page?.path === "/requests" && <Requests me={me} go={go} />}
        {page?.path === "/settings" && <Settings />}
        {page?.path === "/services" && <Services />}
        {page?.path === "/users" && <Users me={me} />}
        {page?.path === "/activity" && <Activity />}
        {page?.path === "/you" && <Personal me={me} status={status} onMe={setMe} onStatus={setStatus} />}
      </main>
    </div>
  );
}

createRoot(document.getElementById("root")!).render(<StrictMode><App /></StrictMode>);
