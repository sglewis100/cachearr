import { useEffect, useState } from "react";
import { api, useApi } from "./api";
import { pageName } from "./services";
import { follow, Head, Problem, useAction } from "./ui";
import { length, soon, when } from "./words";

export type Task = { id: string; now: boolean; every: number; when: string; running: boolean; at: number; state: "" | "ok" | "error"; text: string; page?: string; next: number };

// What each task is called and does, and for those without a button, where to see more.
const about: Record<string, [string, string, string?, string?]> = {
  services: ["Check services", "Tests every service you've connected."],
  files: ["Check files", "Reads some of your files to be sure they still play."],
  shows: ["Update shows", "Gets new episodes, dates and artwork."],
  movies: ["Update movies", "Renews movie details that are a month old."],
  sports: ["Update sports schedules", "Gets new events and dates for what you follow."],
  "wanted-events": ["Look for sports events", "Searches for events that are over and whose next try has come.", "Open Looking", "/sports/past?view=looking"],
  "sports-files": ["Check sports files", "Puts back links that disappeared, replaces lost files and removes old events."],
  viewing: ["Update watch history", "Reads what people watched on the media servers, and tells their trackers."],
  lists: ["Update lists", "Reads the lists that people look at, and finds collections for your titles."],
  renames: ["Finish renaming", "Renames files that waited because someone was watching."],
  cleanup: ["Clean up", "Clears old previews, sign-ins and finished task records."],
  "wanted-movies": ["Look for wanted movies", "Searches for movies whose next try has come.", "Open Wanted", "/wanted"],
  "wanted-episodes": ["Look for wanted episodes", "Searches for episodes whose next try has come.", "Open Wanted", "/wanted"],
  backups: ["Find backup copies", "Keeps a second copy ready on another service.", "Open File Health", "/files"],
  upgrades: ["Find upgrades", "Looks for something better for a few titles."],
  "app-backups": ["Back up Cachearr", "Follows each place's own schedule.", "Open App Backups", "/settings/backups"],
};

const drawn = { ok: "M3 8.5 6.5 12 13 4.5", error: "M4 4l8 8M12 4l-8 8" };

function Row({ t, go, reload }: { t: Task; go: (p: string) => void; reload: () => Promise<unknown> }) {
  const act = useAction();
  const [name, does, link, to] = about[t.id]!, busy = act.busy || t.running;
  const every = t.when || (t.id === "services" ? `${length(t.every * 3)}, or ${length(t.every)} while one is failing` : length(t.every));
  return (
    <tr>
      <td><strong>{name}</strong><span className="help">{does}</span></td>
      <td className={t.when ? undefined : "every"}>{every}</td>
      <td className="last"><div role="status">
        {busy ? <span className="res accent"><span className="spinner" aria-hidden="true" />Running now</span>
          : t.text ? <span className={`res ${t.state}`}>{t.state && <svg viewBox="0 0 16 16" aria-hidden="true"><path d={drawn[t.state]} /></svg>}{t.text}</span> : <span className="muted">Not run yet</span>}
        {!busy && t.state === "error" && t.page && <a href={t.page} onClick={follow(t.page, go)}>Open {pageName(t.page)}</a>}
        {act.error && <Problem>{act.error}</Problem>}</div></td>
      <td className="when last-run">{t.at > 0 && when(t.at)}</td>
      <td className="when next-run">{!busy && t.next > 0 && soon(t.next)}</td>
      <td className="act">{t.now ? <button disabled={busy} aria-label={`Run now: ${name}`} onClick={() => act.run(async () => { await api("POST", `/api/tasks/${t.id}/run`); await reload(); })}>{busy ? "Running…" : "Run now"}</button>
        : link && <a href={to} onClick={follow(to!, go)}>{link}</a>}</td>
    </tr>
  );
}

export function Tasks({ go }: { go: (p: string) => void }) {
  const { data, error, reload } = useApi<Task[]>("/api/tasks", "tasks integrations");
  const [, tick] = useState(0);
  useEffect(() => { const t = setInterval(() => tick((n) => n + 1), 15_000); return () => clearInterval(t); }, []); // the times move on
  const table = (label: string, list: Task[]) => (
    <table className="tasks" aria-label={label}>
      <thead><tr><th>Task</th><th>How often</th><th>Last result</th><th>Last run</th><th>Next run</th><th><span className="hidden">Action</span></th></tr></thead>
      <tbody>{list.map((t) => <Row key={t.id} t={t} go={go} reload={reload} />)}</tbody>
    </table>
  );
  const known = data?.filter((t) => about[t.id]);
  return (
    <>
      <Head title="Tasks" about="What Cachearr does in the background, and how it last went." />
      {error && <Problem>{error}</Problem>}
      {known && <>
        <section><h2>Run Any Time</h2>{table("Run any time", known.filter((t) => t.now))}</section>
        <section><h2>Run by Themselves</h2><p className="help">These search indexers or add to your debrid accounts, so Cachearr paces them.</p>{table("Run by themselves", known.filter((t) => !t.now))}</section>
      </>}
    </>
  );
}
