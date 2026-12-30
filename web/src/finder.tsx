import { useEffect, useId, useRef, useState } from "react";
import { api, type User } from "./api";
import { has } from "./filter";
import { can } from "./movies";

type Title = { path: string; title: string; names: string[]; year: number; show: boolean };
type Item = { path: string; text: string; note: string };
type FromList = { id: string; info: { title: string; originalTitle?: string; aliases?: string[]; year: number } };

// The best matches first: the title itself, then titles that start with what's typed, then any.
export function best(list: Title[], text: string, most = 8): Title[] {
  const want = text.trim().toLowerCase();
  if (!want) return [];
  const plain = (t: string) => t.toLowerCase().replace(/^(the|a|an) /, "");
  const rank = (t: Title) => (t.title.toLowerCase() === want || plain(t.title) === want ? 0 : t.title.toLowerCase().startsWith(want) || plain(t.title).startsWith(want) ? 1 : has(t.title, want) ? 2 : 3);
  return list.filter((t) => has([t.title, ...t.names, t.year].join(" "), text)).map((t) => [rank(t), t] as const).sort(([a, x], [b, y]) => a - b || x.title.localeCompare(y.title) || x.year - y.year).slice(0, most).map(([, t]) => t);
}

// The search at the top of the menu: titles in the library, and a way to add those that aren't.
export function Finder({ me, go }: { me: User; go: (p: string) => void }) {
  const id = useId(), box = useRef<HTMLInputElement>(null);
  const [text, setText] = useState("");
  const [open, setOpen] = useState(false);
  const [at, setAt] = useState(0);
  const [list, setList] = useState<Title[]>();
  const loaded = useRef(0);
  const load = async () => {
    if (Date.now() - loaded.current < 30_000) return;
    loaded.current = Date.now();
    try {
      const [movies, shows] = await Promise.all([api<FromList[]>("GET", "/api/movies"), api<FromList[]>("GET", "/api/shows")]);
      const as = (show: boolean) => (x: FromList): Title => ({ path: `/${show ? "shows" : "movies"}/${x.id}`, title: x.info.title, names: [x.info.originalTitle ?? "", ...(x.info.aliases ?? [])], year: x.info.year, show });
      setList([...movies.map(as(false)), ...shows.map(as(true))]);
    } catch { loaded.current = 0; }
  };
  useEffect(() => { // a slash goes straight to the search, as on many sites
    const key = (e: KeyboardEvent) => { if (e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey && !(e.target as HTMLElement).closest?.("input, textarea, select, dialog, [contenteditable]")) { e.preventDefault(); box.current?.focus(); } };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, []);
  const words = text.trim(), found = best(list ?? [], words), add = can(me, "library.manage") ? "Add" : can(me, "requests.create") ? "Request" : "";
  const items: Item[] = [...found.map((t) => ({ path: t.path, text: t.title, note: [t.year || "", t.show ? "TV show" : "Movie"].filter(Boolean).join(" · ") })),
    ...(add && words ? ["movie", "show"].map((k) => ({ path: `/${k}s?add=${encodeURIComponent(words)}`, text: `Search for “${words}”`, note: `${add} a ${k === "show" ? "TV show" : "movie"}` })) : [])];
  const shown = open && !!words && !!list;
  const choose = (n: Item) => { setText(""); setOpen(false); box.current?.blur(); go(n.path); };
  return (
    <div className="finder" role="search">
      <input ref={box} type="search" maxLength={100} aria-label="Search titles" placeholder="Search titles" value={text} autoComplete="off" autoCapitalize="none" spellCheck={false}
        role="combobox" aria-autocomplete="list" aria-expanded={shown} aria-controls={id} aria-activedescendant={shown && items[at] ? `${id}${at}` : undefined}
        onFocus={() => { void load(); setOpen(true); }} onBlur={() => setOpen(false)} onChange={(e) => { setText(e.target.value); setAt(0); setOpen(true); }}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); if (items.length) setAt((at + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length); }
          else if (e.key === "Enter" && shown && items[at]) { e.preventDefault(); choose(items[at]!); }
          else if (e.key === "Escape") { setOpen(false); if (!shown) setText(""); }
        }} />
      <div className="finder-list" hidden={!shown}>
        <ul id={id} role="listbox" aria-label="Titles">{items.map((x, n) => <li key={x.path} id={`${id}${n}`} role="option" aria-selected={n === at} onMouseDown={(e) => e.preventDefault()} onMouseEnter={() => setAt(n)} onClick={() => choose(x)}><span>{x.text}</span><span className="muted">{x.note}</span></li>)}</ul>
        {!found.length && <p className="muted" role="status">Not in your library.</p>}
      </div>
    </div>
  );
}
