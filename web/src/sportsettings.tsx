import { useState, useEffect } from "react";
import { api, useApi } from "./api";
import { Segments } from "./sports";
import { guides } from "./guides";
import { Rich } from "./instructions";
import { lengths, starts } from "./sportwords";
import { Check, Choice, Input, Problem, useAction } from "./ui";
import { same, SaveLine, useUnsaved } from "./unsaved";

type Saved = { begin: string; lost: number; keep: number; length: string; scores: boolean; parts: string };
// How to add the sports library on each media server. What to turn off is the same as for movies and shows.
const servers: [string, string, [string, string][]][] = [
  ["plex", "two libraries, because Plex can't mix movies and shows", [["Libraries", "Add a movie library for **FOLDER/Events** and a TV library for **FOLDER/Shows**"], ["Agent, on each library's Advanced pane", "Choose **Plex NFO Movie** for the movie library and **Plex NFO Series** for the TV library. They read the local NFO files and look nothing up online. They need Plex 1.43.1 or newer"]]],
  ["jellyfin", "one mixed library", [["Library", "Add one for **FOLDER**, with the content type **Mixed Movies and Shows**"], ["Metadata downloaders and image fetchers", "Turn them all off, for movies, shows, seasons and episodes"], ["Metadata readers", "Leave **Nfo** on"]]],
  ["emby", "one mixed library", [["Library", "Add one for **FOLDER**, with the content type **Mixed content**"], ["Metadata downloaders and image fetchers", "Turn them all off, for movies, shows, seasons and episodes"], ["Metadata readers", "Leave **Nfo** on"]]],
  ["silo", "one mixed library", [["Library", "Add one for **FOLDER**, with the type **Mixed**"], ["Provider Priority, on the Metadata tab", "Leave **Local metadata (NFO + artwork)** on, and turn off TMDB, TheTVDB and every other online provider"]]],
];

export function SportSettings({ folder }: { folder: string }) {
  const { data, error } = useApi<Saved>("/api/settings/sports");
  const typed = (x: Saved) => ({ ...x, lost: String(x.lost), keep: String(x.keep) });
  const [v, setV] = useState<ReturnType<typeof typed>>(), [kept, setKept] = useState<typeof v>(), [saved, setSaved] = useState(false), act = useAction();
  useEffect(() => { if (data && !v) { setV(typed(data)); setKept(typed(data)); } }, [data]);
  const dirty = !!v && !same(v, kept), save = () => act.run(async () => { const x = typed(await api<Saved>("PUT", "/api/settings/sports", { ...v, lost: Number(v!.lost || 0), keep: Number(v!.keep || 0) })); setV(x); setKept(x); setSaved(true); });
  useUnsaved(dirty, save);
  if (!v) return error ? <Problem>{error}</Problem> : null;
  const set = (x: Partial<typeof v>) => setV({ ...v, ...x });
  return (
    <form className="sport-settings" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <section><h2>Looking for Events</h2><div className="two-columns">
        <Choice label="New leagues start with" value={v.begin} onChange={(begin) => set({ begin })} options={starts} error={act.fields.begin} />
        <Input label="Replace lost files for this many days" type="number" value={v.lost} onChange={(lost) => set({ lost })} error={act.fields.lost} help="Counted from the day of the event. Events marked Always search are never given up on." />
        <Input label="Remove events after this many days" type="number" value={v.keep} onChange={(keep) => set({ keep })} error={act.fields.keep} help="0 keeps everything. Each league can have its own." />
        <Choice label="Length" value={v.length} onChange={(length) => set({ length })} options={lengths} error={act.fields.length} /></div></section>
      <section><h2>Spoilers</h2><div><Check label="Hide scores and winners" checked={!v.scores} onChange={(x) => set({ scores: !x })} /><p className="help">Also leaves out pictures and descriptions that give the result away, here and in your media server.</p></div></section>
      <section><h2>Fight Cards</h2><Segments label="How fight cards appear" value={v.parts} onChange={(parts) => set({ parts })} options={[{ value: "three", label: "Separate events" }, { value: "one", label: "One event in parts" }]} />
        <h3>Example:</h3>
        <div className="stack tight fight-example"><p>{v.parts === "one" ? "UFC 335 Oliveira vs Lopes plays in order." : "UFC 335 Oliveira vs Lopes appears three times. A label on each poster names its part."}</p>
          <ul>{["Early Prelims", "Prelims", "Main Card"].map((part, n) => <li key={part}><code>{v.parts === "one" ? `UFC 335 Oliveira vs Lopes (2026) - pt${n + 1}.mkv` : `UFC 335 Oliveira vs Lopes - ${part} (2026).mkv`}</code>{v.parts === "one" && <span className="muted"> {part}</span>}</li>)}</ul>
          <ul className="drawn">{(v.parts === "one" ? [""] : ["Early Prelims", "Prelims", "Main Card"]).map((label) => <li key={label}><span>UFC 335</span><strong>Oliveira vs Lopes</strong>{label && <em>{label}</em>}</li>)}</ul>
          <p className="help">Other cards may have fewer parts, or more.{v.parts === "one" && " Plex can't read local details for an event in parts, so choose Separate events if you use Plex."}</p></div></section>
      {act.error && <Problem>{act.error}</Problem>}
      <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      <section><h2>Media Servers</h2><p className="overview">Give sports a library of their own in your media server. Movie and TV databases don't know most sports, so Cachearr saves the details (an NFO file) and pictures beside each event.</p>
        <div className="careful" role="note"><strong>Before you add the library</strong>
          <p>Turn off preview thumbnails, chapter images, and intro and credits detection, as for movies and shows. They read every file from start to end, which your debrid service then has to send.</p>
          <p>Turn off online metadata lookups too, and leave local NFO files on. Otherwise your server may show the wrong title or poster.</p></div>
        <div className="stack tight">{servers.map(([type, make, local]) => <details key={type}><summary>{guides[type]!.name}: {make}</summary>
          <ul className="bullets">{[...local, ...guides[type]!.careful!.settings].map(([where, what]) => <li key={where + what}><strong>{where}:</strong> <Rich text={what.replaceAll("FOLDER", folder || "your sports folder")} />.</li>)}</ul></details>)}</div></section>
      <section><h2>Where It Comes From</h2><p className="overview">Schedules and pictures come from <a href="https://sportarr.net" target="_blank" rel="noreferrer">Sportarr</a>, with data from <a href="https://www.thesportsdb.com" target="_blank" rel="noreferrer">TheSportsDB</a>. Cachearr isn't endorsed by either. It includes no pictures of its own. It downloads them for you, only for the leagues you follow.</p></section>
    </form>
  );
}
