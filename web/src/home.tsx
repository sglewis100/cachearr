import { useState } from "react";
import { api, useApi, type HomeBlock } from "./api";
import { Problem, useAction } from "./ui";

const blocks: Record<string, [string, string]> = {
  playing: ["Now Playing", "What's playing on your media servers. Shown to people who can manage the library."],
  coming: ["Coming Up", "The next episodes of your shows."],
  services: ["Service Health", "Whether each service works. Shown to admins."],
  library: ["Library Statistics", "Counts and charts for movies and TV shows."],
  viewing: ["Your Viewing", "How much you watched lately. It appears once you turn on your watch history in My Profile, under Tracking."],
};

// Blocks to turn on and off, and to move.
export function Blocks({ list, mine, busy, onChange }: { list: HomeBlock[]; mine?: boolean; busy: boolean; onChange: (l: HomeBlock[]) => void }) {
  const move = (from: number, by: number) => { const next = [...list]; next.splice(from + by, 0, ...next.splice(from, 1)); onChange(next); };
  return (
    <ol className="rows arrange">{list.map((b, n) => {
      const [name, text] = blocks[b.id] ?? [b.id, ""];
      const about = mine ? text.replace(/ Shown to .*/, "") : text; // they only get the ones they may see
      return (
        <li key={b.id}>
          <label className="check"><input type="checkbox" checked={b.on} disabled={busy} onChange={() => onChange(list.map((x) => (x === b ? { ...b, on: !b.on } : x)))} /><span><strong>{name}</strong><br /><span className="muted">{about}</span></span></label>
          <div className="buttons"><button disabled={busy || n === 0} aria-label={`Move ${name} up`} onClick={() => move(n, -1)}>Up</button><button disabled={busy || n === list.length - 1} aria-label={`Move ${name} down`} onClick={() => move(n, 1)}>Down</button></div>
        </li>
      );
    })}</ol>
  );
}

type Own = { blocks: HomeBlock[]; own: boolean };

// A person's own Home.
export function MyHome() {
  const { data, error, reload } = useApi<Own>("/api/me/home");
  const [mine, setMine] = useState<Own>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const now = mine ?? data;
  const save = async (blocks: HomeBlock[] | null) => {
    if (blocks) setMine({ blocks, own: true });
    setSaved(false);
    if (await act.run(async () => setMine(await api<Own>("PUT", "/api/me/home", { blocks })))) setSaved(true); else { setMine(undefined); void reload(); }
  };
  return (
    <section>
      <h2>Home</h2>
      <p className="muted">Choose what your Home shows, and in which order. Nobody else's changes. Anything that needs attention always stays at the top.</p>
      {error && <Problem>{error}</Problem>}
      {now && <Blocks mine list={now.blocks} busy={act.busy} onChange={(l) => void save(l)} />}
      {now?.own && <button disabled={act.busy} onClick={() => void save(null)}>Use the default</button>}
      <p role="status">{act.busy ? <><span className="spinner" aria-hidden="true" />Saving.</> : saved && "Saved."}</p>
      {act.error && <Problem>{act.error}</Problem>}
    </section>
  );
}
