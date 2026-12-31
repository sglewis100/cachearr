import { useEffect, useMemo, useState } from "react";
import { useApi, type LibrarySettings, type User } from "./api";
import { Browse } from "./browse";
import type { Entry, Kinds } from "./filter";
import { AddMovie, can, movieEntries, MovieState, Poster, SetupNote, type Movie } from "./movies";
import { Ask } from "./requests";
import { SeenMark, useSeen } from "./seen";
import { AddShow, showEntries, ShowState, type Listed } from "./shows";
import { SportCard, type Shelved } from "./sports";
import { follow, Problem } from "./ui";

// Each choice has an address of its own, so links and the Back button work. The menu opens the last one.
const kinds: { path: string; what: Kinds; name: string }[] = [{ path: "/movies", what: "movies", name: "Movies" }, { path: "/shows", what: "shows", name: "TV Shows" }, { path: "/library", what: "titles", name: "Both" }];
const withSports = [...kinds.slice(0, 2).map((k) => ({ path: k.path, name: k.name })), { path: "/sports", name: "Sports" }, { path: "/library", name: "All" }];
const key = "library-kind";
export const lastLibrary = () => { try { const p = localStorage.getItem(key); return withSports.some((k) => k.path === p) ? p! : "/library"; } catch { return "/library"; } };
export const keepLibrary = (path: string) => { try { localStorage.setItem(key, path); } catch { /* storage may be off */ } };

// Which part of the library to show. Sports are one of them once they're on.
export const LibraryKinds = ({ now, sports, go }: { now: string; sports: boolean; go: (p: string) => void }) => (
  <div className="segments library-kinds" role="radiogroup" aria-label="Show">{(sports ? withSports : kinds).map((k) => <label key={k.path}><input type="radio" name="library-kind" checked={k.path === now} onChange={() => { keepLibrary(k.path); go(k.path); }} /><span>{k.name}</span></label>)}</div>
);

const sportKey = (x: Shelved) => `sport ${x.kind} ${x.id}`;
const sportEntries = (list: Shelved[]): Entry[] => list.map((x) => {
  const has = [x.ready && "ready", x.looking && "missing", x.coming && "unreleased"].filter((s) => typeof s === "string");
  return { id: sportKey(x), title: x.title, names: [x.league], year: Number(x.day.slice(0, 4)), minutes: 0, genres: [], rating: "", votes: 0, status: x.ready ? "ready" : x.looking ? "missing" : "unreleased", has, added: x.added, addedBy: "" };
});

type Adding = { kind: "movie" | "show"; text: string };

export function Library({ path, me, go }: { path: string; me: User; go: (p: string) => void }) {
  const what = kinds.find((k) => k.path === path)?.what ?? "titles", both = what === "titles";
  const movies = useApi<Movie[]>(what === "shows" ? "" : "/api/movies", "movies");
  const shows = useApi<Listed[]>(what === "movies" ? "" : "/api/shows", "shows");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations").data;
  // What to search for, "" to start with nothing.
  const [adding, setAdding] = useState<Adding | undefined>(() => { const text = new URLSearchParams(location.search).get("add"); return text === null || both ? undefined : { kind: what === "movies" ? "movie" : "show", text }; });
  useEffect(() => { if (adding) history.replaceState(null, "", location.pathname); }, []);
  const [shown, setShown] = useState<string[]>();
  const manage = can(me, "library.manage"), ask = !manage && can(me, "requests.create"), seen = useSeen();
  const shelf = useApi<Shelved[]>(both && set?.sportsOn ? "/api/sports/shelf" : "", "sports");
  const entries = useMemo(() => [...movieEntries(movies.data ?? []), ...showEntries(shows.data ?? []), ...sportEntries(shelf.data ?? [])], [movies.data, shows.data, shelf.data]);
  const bySport = new Map(shelf.data?.map((x) => [sportKey(x), x]));
  const byMovie = new Map(movies.data?.map((m) => [m.id, m])), byShow = new Map(shows.data?.map((s) => [s.id, s]));
  const seenMovies = new Set(seen?.movies), seenShows = new Set(seen?.shows);
  const error = movies.error || shows.error || shelf.error, ready = (what === "shows" || !!movies.data) && (what === "movies" || !!shows.data) && (!both || !!set && (!set.sportsOn || !!shelf.data));
  const can1 = { movie: !!set && !set.missing.includes("TMDB"), show: !!set && !set.missingShows.includes("TMDB") };
  const types = (["movie", "show"] as const).filter((k) => both || what === `${k}s`);
  const missing = !set ? "" : what === "shows" ? set.missingShows : set.missing || (both ? set.missingShows : "");
  const add = (manage || ask) && <div className="buttons">{types.map((k) => <button key={k} className="primary" disabled={!can1[k]} onClick={() => setAdding({ kind: k, text: "" })}>{ask ? `Request a ${k}` : `Add ${k}`}</button>)}</div>;
  const finds = manage || ask ? types.filter((k) => can1[k]).map((k) => ({ label: both ? `Search for a ${k} to ${ask ? "request" : "add"}` : `Search and ${ask ? "request" : "add"}`, run: (text: string) => setAdding({ kind: k, text }) })) : [];
  const nothing = { movies: ["No movies yet", "Add one, and Cachearr will find the best copy that's already cached."], shows: ["No shows yet", "Add one, and Cachearr will find the best cached copy of each episode, then pick up new ones after they air."], titles: ["Nothing here yet", "Add a movie or show, and Cachearr will find the best copy that's already cached."] }[what];
  const close = () => setAdding(undefined);
  return (
    <>
      <header className="head"><div><h1>Library</h1></div>{entries.length > 0 && add}</header>
      {set && <LibraryKinds now={path} sports={set.sportsOn} go={go} />}
      {error && <Problem>{error}</Problem>}
      {!ready && !error && <p role="status"><span className="spinner" aria-hidden="true" />Getting the library.</p>}
      {manage && missing && <SetupNote me={me} missing={missing} what={both ? "titles" : what} go={go} />}
      {ready && !entries.length && <div className="empty"><h2>{nothing[0]}</h2><p>{manage ? nothing[1] : "They'll appear here once they've been added."}</p>{add}</div>}
      {ready && entries.length > 0 && <Browse what={what} entries={entries} onShown={setShown} manage={manage} finds={finds} />}
      <ul className="posters">
        {ready && shown?.map((id) => {
          const x = bySport.get(id);
          if (x) return <SportCard key={id} x={x} mark=" · Sports" go={go} />;
          const m = byMovie.get(id), s = m ? undefined : byShow.get(id), info = (m ?? s)?.info, to = m ? `/movies/${id}` : `/shows/${id}`;
          if (!info) return null;
          return (
            <li key={id}><a href={to} onClick={follow(to, go)}>
              <Poster info={info} size="w342" />{(m ? seenMovies : seenShows).has(id) && <SeenMark />}<strong>{info.title}</strong><span className="muted">{info.year || "Year unknown"}{both && (m ? " · Movie" : " · TV show")}</span>{m ? <MovieState m={m} /> : <ShowState s={s!} />}
            </a></li>
          );
        })}
      </ul>
      {adding && (ask ? <Ask kind={adding.kind} find={adding.text} go={go} onClose={close} /> : adding.kind === "movie" ? <AddMovie profile={set?.profile ?? "best4k"} find={adding.text} go={go} onClose={close} /> : <AddShow profile={set?.profile ?? "best4k"} find={adding.text} go={go} onClose={close} />)}
    </>
  );
}
