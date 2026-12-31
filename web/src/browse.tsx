import { useEffect, useMemo, useState } from "react";
import { apply, asked, extras, fit, matches, none, type Entry, type Filter, type Kinds } from "./filter";
import { useOrder } from "./shows";
import { Check, Choice, Input } from "./ui";

const any = (label: string, ...o: [string, string][]) => [{ value: "", label }, ...o.map(([value, label]) => ({ value, label }))];

// The search bar and filters above a list of titles. Choices last until the browser tab is closed.
// With finds, a search can go on outside the library, also when something here matches. The choices stay when
// going from movies to shows, as far as they make sense there. Each library has a sort order of its own, which the browser keeps.
export function Browse({ what, entries, onShown, finds, manage }: { what: Kinds; entries: Entry[]; onShown: (ids: string[]) => void; finds: { label: string; run: (text: string) => void }[]; manage: boolean }) {
  const files = what === "movies" && manage; // a show has many files, so filters about one don't apply
  const [kept, keep] = useOrder(`sort ${what}`, none.sort);
  const [picked, setF] = useState<Filter>(() => { const link = asked(location.search); if (link) return { ...link, sort: new URLSearchParams(location.search).get("sort") ?? "" }; try { return fit({ ...none, ...JSON.parse(sessionStorage.getItem("browse") ?? "{}"), sort: "" }, what, manage, entries); } catch { return { ...none, sort: "" }; } });
  const sorts = [["title", "Title"], ["added", "Recently added"], ["newest", "Newest first"], ["oldest", "Oldest first"], ["liked", "Highest user score"], ["size", "Largest file"], ["score", "Lowest file score"]].filter(([key]) => files || (key !== "size" && key !== "score")).map(([value, label]) => ({ value: value!, label: label! }));
  // A link can ask for an order just this once.
  const sort = [picked.sort, kept].find((x) => sorts.some((o) => o.value === x)) ?? none.sort, f = useMemo(() => ({ ...picked, sort }), [picked, sort]);
  const [open, setOpen] = useState(() => extras(f) > 0);
  const set = (x: Partial<Filter>) => setF({ ...picked, ...x });
  const shown = useMemo(() => apply(entries, f), [entries, f]);
  useEffect(() => { sessionStorage.setItem("browse", JSON.stringify(f)); }, [f]);
  // The filters can change from here on, so the address stops naming them.
  useEffect(() => { if (location.search) history.replaceState(null, "", location.pathname); }, []);
  useEffect(() => onShown(shown.map((e) => e.id)), [shown]);
  const list = (pick: (e: Entry) => string[]) => [...new Set(entries.flatMap(pick).filter(Boolean))].sort((a, b) => a.localeCompare(b));
  const genres = list((e) => e.genres), services = list((e) => (e.files ?? (e.file ? [e.file] : [])).map((x) => x.service)), people = list((e) => [e.addedBy]), ratings = list((e) => [e.rating]);
  const n = extras(f), count = (s: string) => entries.filter((e) => matches(e, { ...none, status: s })).length;
  const choice = (label: string, key: "length" | "quality" | "hdr" | "size" | "service" | "chosen" | "by" | "rating" | "score", options: { value: string; label: string }[]) => <Choice label={label} value={f[key]} onChange={(v) => set({ [key]: v })} options={options} />;
  return (
    <section className="browse" aria-label={`Search and filter ${what}`}>
      <div className="browse-main">
        <Input label="Search by title, year, genre or person" type="search" value={f.text} onChange={(text) => set({ text })} />
        <Choice label="Status" value={f.status} onChange={(status) => set({ status })} options={any("All", ["ready", `Ready (${count("ready")})`], ["missing", `Missing (${count("missing")})`], ["broken", `Broken (${entries.filter((e) => e.broken).length})`], ...(manage ? [["better", `Needs upgrade (${entries.filter((e) => e.better).length})`] as [string, string]] : []), ["unreleased", `Not released yet (${count("unreleased")})`], ...(count("unwanted") || f.status === "unwanted" ? [["unwanted", `Not wanted (${count("unwanted")})`] as [string, string]] : []))} />
        <Choice label="Sort by" value={sort} onChange={(x) => { keep(x); setF({ ...picked, sort: "" }); }} options={sorts} />
        <button aria-expanded={open} onClick={() => setOpen(!open)}>Filters{n ? ` (${n})` : ""}</button>
      </div>
      {open && (
        <div className="browse-more">
          {genres.length > 0 && <fieldset><legend>Genres</legend><div>{genres.map((g) => <Check key={g} label={g} checked={f.genres.includes(g)} onChange={(on) => set({ genres: on ? [...f.genres, g] : f.genres.filter((x) => x !== g) })} />)}</div></fieldset>}
          <Input label="From year" type="number" value={f.from} onChange={(from) => set({ from })} />
          <Input label="To year" type="number" value={f.to} onChange={(to) => set({ to })} />
          {what === "movies" && choice("Length", "length", any("Any", ["short", "Under 1½ hours"], ["medium", "1½ to 2 hours"], ["long", "2 to 2½ hours"], ["epic", "2½ hours or more"]))}
          {ratings.length > 0 && choice("Age rating", "rating", any("Any", ...ratings.map((s): [string, string] => [s, s])))}
          {choice("File quality", "quality", any("Any", ["4k", "4K"], ["1080p", "1080p"], ["lower", "Below 1080p"]))}
          {manage && choice("File score", "score", any("Any", ["high", "80 or more"], ["middle", "60 to 79"], ["low", "Below 60"]))}
          {what === "movies" && choice("HDR", "hdr", any("Any", ["yes", "HDR"], ["no", "Not HDR"]))}
          {files && choice("File size", "size", any("Any", ["small", "Under 5 GB"], ["medium", "5 to 20 GB"], ["large", "20 to 50 GB"], ["huge", "50 GB or more"]))}
          {(services.length > 1 || f.service) && choice("Debrid service", "service", any("Any", ...services.map((s): [string, string] => [s, s])))}
          {files && choice("Release chosen", "chosen", any("Either way", ["auto", "By Cachearr"], ["hand", "By hand"]))}
          {(people.length > 1 || f.by) && choice("Added by", "by", any("Anyone", ...people.map((s): [string, string] => [s, s])))}
        </div>
      )}
      <div className="browse-count">
        <p role="status" className="muted">{shown.length === entries.length ? `${entries.length} ${entries.length === 1 ? what.replace(/s$/, "") : what}` : shown.length ? `${shown.length} of ${entries.length} ${what}` : `No ${what} match.`}</p>
        {(f.text || f.status || n > 0) && <button onClick={() => setF({ ...none, sort: picked.sort })}>Clear search and filters</button>}
        {f.text.trim() && finds.map((x) => <button key={x.label} className={shown.length ? undefined : "primary"} aria-haspopup="dialog" onClick={() => x.run(f.text.trim())}>{x.label}</button>)}
      </div>
    </section>
  );
}
