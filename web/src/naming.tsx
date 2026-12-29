import { useEffect, useRef, useState } from "react";
import { api, useApi } from "./api";
import { Choice, Confirm, Dialog, Input, Problem, useAction } from "./ui";
import { listed } from "./words";

type Kind = "movies" | "shows";
type Style = { id: string; kind: Kind; name: string; description: string; folder: string; season: string; file: string; several: string; colon: string; spaces: string; builtIn: boolean };
type Part = { group: string; token: string; help: string; only?: Kind; files?: boolean };
type Note = { title: string; note: string };
type Run = { batch: string; running: boolean; undoing: boolean; at: number; total: number; done: number; files: number; now: string; failed: Note[]; waiting: Note[]; undo: boolean };
type Side = { profiles: Style[]; now: string; folders: number; files: number; last: Run | null };
type Names = { movies: Side; shows: Side; parts: Part[] };
type Preview = { folder: string; season: string; special: string; file: string; several: string; example: string; checks: { server: string; state: "ok" | "warning" | "failed"; text: string }[]; problems: Record<string, string>; steady: boolean };
type Change = { id: string; title: string; year: number; folder: { old: string; new: string } | null; files: { old: string; new: string }[] };
type Foreign = { from: string; profile: Style; left: string[]; error: string };

const some = (n: number, one: string) => `${n.toLocaleString()} ${n === 1 ? one : one + "s"}`;
const both = (folders: number, files: number) => listed([folders ? some(folders, "folder") : "", files ? some(files, "file") : ""].filter(Boolean));

export function Naming() {
  const { data, error, reload } = useApi<Names>("/api/naming", "naming movies shows");
  return (
    <section>
      <div><h2>Naming</h2><p className="muted">How Cachearr names folders and files. A change applies to new files at once. Files you already have keep their names until you say so.</p></div>
      {error && <Problem>{error}</Problem>}
      {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Comparing names.</p>}
      {data && (["movies", "shows"] as const).map((k) => <Block key={k} kind={k} side={data[k]} parts={data.parts} reload={reload} />)}
    </section>
  );
}

function Block({ kind, side, parts, reload }: { kind: Kind; side: Side; parts: Part[]; reload: () => Promise<unknown> }) {
  const [editing, setEditing] = useState<{ style: Style; left?: string[] }>();
  const [asking, setAsking] = useState<"restore" | "delete" | "undo">();
  const [renaming, setRenaming] = useState(false);
  const [offer, setOffer] = useState(0);
  const act = useAction();
  const now = side.profiles.find((p) => p.id === side.now)!;
  const what = kind === "movies" ? "movies" : "shows", behind = side.folders + side.files > 0, run = side.last;
  // Whatever changed the names, the offer to rename follows once the new count is in.
  useEffect(() => { if (offer && behind && !run?.running) setRenaming(true); if (offer) setOffer(0); }, [offer]);
  const changed = async () => { await reload(); setOffer((n) => n + 1); };
  const use = async (id: string) => { await api("POST", `/api/naming/${kind}/use`, { id }); await changed(); };
  const copy = (p: Style): Style => {
    const taken = new Set(side.profiles.map((x) => x.name.toLowerCase()));
    let name = `${p.name} copy`.slice(0, 40);
    for (let n = 2; taken.has(name.toLowerCase()); n++) name = `${p.name.slice(0, 30)} copy ${n}`;
    return { ...p, id: "", name, description: "", builtIn: false };
  };
  return (
    <section className="naming">
      <h3>{kind === "movies" ? "Movies" : "TV Shows"}</h3>
      <div className="naming-pick">
        <Choice label="Naming profile" value={side.now} onChange={(id) => void act.run(() => use(id))} options={side.profiles.map((p) => ({ value: p.id, label: p.name }))} />
        <div className="buttons">
          {now.builtIn ? <button onClick={() => setEditing({ style: copy(now) })}>Copy and change</button> : <><button onClick={() => setEditing({ style: now })}>Edit</button><button onClick={() => setEditing({ style: copy(now) })}>Copy</button><button onClick={() => setAsking("delete")}>Delete</button></>}
          <ImportNames kind={kind} onPick={(f) => setEditing({ style: f.profile, left: f.left })} />
          {side.now !== "everywhere" && <button onClick={() => setAsking("restore")}>Restore default</button>}
        </div>
      </div>
      {now.description && <p className="muted">{now.description}</p>}
      {act.busy && <p role="status"><span className="spinner" aria-hidden="true" />Changing the names.</p>}
      {act.error && <Problem>{act.error}</Problem>}
      <Look style={now} />
      <div role="status">
        {run && <Progress run={run} what={what} />}
        {behind && !run?.running && <p><strong className="status warning">Old names</strong> {both(side.folders, side.files)} of your {what} {side.folders + side.files === 1 ? "has" : "have"} another name than this profile gives.</p>}
      </div>
      <div className="buttons">
        {behind && !run?.running && <button className="primary" onClick={() => setRenaming(true)}>Review and rename</button>}
        {run?.undo && <button onClick={() => setAsking("undo")}>Undo the last renaming</button>}
      </div>
      {editing && <StyleForm start={editing.style} left={editing.left} parts={parts.filter((p) => !p.only || p.only === kind)} onClose={() => setEditing(undefined)}
        onSaved={async (p) => { setEditing(undefined); if (p.id !== side.now) await act.run(() => use(p.id)); else await changed(); }} />}
      {renaming && <RenameDialog kind={kind} onClose={() => setRenaming(false)} onStarted={async () => { setRenaming(false); await reload(); }} />}
      {asking === "restore" && <Confirm title={`Restore the default names for ${what}?`} action="Restore default" plain text={`New ${what} are named by “Works everywhere” again. Your own profiles are kept. Cachearr then asks whether to rename what you already have.`} onConfirm={() => use("everywhere")} onClose={() => setAsking(undefined)} />}
      {asking === "delete" && <Confirm title={`Delete ${now.name}?`} action="Delete profile" text={`“Works everywhere” takes its place for ${what}. No files are removed or renamed.`} onConfirm={async () => { await api("DELETE", `/api/naming/${kind}/${now.id}`); await changed(); }} onClose={() => setAsking(undefined)} />}
      {asking === "undo" && run && <Confirm title="Undo the last renaming?" action="Give the old names back" plain text={`${some(run.done, kind === "movies" ? "movie" : "show")} will get the names they had before. The naming profile stays as it is.`} onConfirm={async () => { await api("POST", `/api/naming/${kind}/undo`, {}); await reload(); }} onClose={() => setAsking(undefined)} />}
    </section>
  );
}

function Progress({ run, what }: { run: Run; what: string }) {
  const past = run.undoing ? "Old names are back." : "Renamed.";
  return (
    <div className="naming-run">
      {run.running ? <>
        <p><span className="spinner" aria-hidden="true" />{run.undoing ? "Giving old names back" : "Renaming"}: {run.done + run.failed.length} of {some(run.total, what.slice(0, -1))}{run.now && `, now ${run.now}`}.</p>
        <progress max={run.total} value={run.done + run.failed.length} aria-label="Renaming" />
      </> : <p><strong className={`status ${run.failed.length ? "warning" : "ok"}`}>{run.failed.length ? "Some couldn't be renamed." : past}</strong> {some(run.files, "file")} in {some(run.done, what.slice(0, -1))}, {new Date(run.at * 1000).toLocaleString(undefined, { month: "long", day: "numeric", hour: "numeric", minute: "2-digit" })}.</p>}
      {[...run.failed, ...run.waiting].length > 0 && <ul className="rows">{[...run.failed, ...run.waiting].map((f) => <li key={f.title + f.note}><strong>{f.title}</strong><span className="muted">{f.note}</span></li>)}</ul>}
    </div>
  );
}

// What a profile makes of a real title, and what each media server thinks of that.
function Look({ style, onProblems }: { style: Style; onProblems?: (p: Record<string, string>) => void }) {
  const [p, setP] = useState<Preview>();
  const [error, setError] = useState("");
  const key = JSON.stringify([style.kind, style.folder, style.season, style.file, style.several, style.colon, style.spaces]);
  useEffect(() => {
    const stop = new AbortController();
    const t = setTimeout(() => {
      api<Preview>("POST", "/api/naming/preview", style, stop.signal).then((x) => { setP(x); setError(""); onProblems?.(x.problems); }, (e) => { if (!stop.signal.aborted) setError(String(e.message)); });
    }, onProblems ? 250 : 0);
    return () => { clearTimeout(t); stop.abort(); };
  }, [key]);
  if (error) return <Problem>{error}</Problem>;
  if (!p?.folder) return null;
  return (
    <div className="naming-look">
      <p className="muted">Example: {p.example}</p>
      <ul className="tree">
        <li>{p.folder}/<ul>{p.season ? <li>{p.season}/<ul><li>{p.file}</li></ul></li> : <li>{p.file}</li>}</ul></li>
      </ul>
      {p.several && <p className="muted">Two episodes in one file: <span className="mono">{p.several}</span></p>}
      {p.checks.every((c) => c.state === "ok") ? <p><strong className="status ok">Works everywhere.</strong> <span className="muted">{p.checks.map((c) => c.server).join(", ").replace(/, ([^,]*)$/, " and $1")} read these names correctly.</span></p> : <ul className="naming-checks">{p.checks.map((c) => <li key={c.server}><strong className={`status ${c.state === "failed" ? "error" : c.state}`}>{c.server}</strong> <span className="muted">{c.text}</span></li>)}</ul>}
      {!p.steady && <p className="muted">These names say something about the release, so they change whenever a better one replaces it. Some media servers then forget what was watched.</p>}
    </div>
  );
}

function StyleForm({ start, left, parts, onClose, onSaved }: { start: Style; left?: string[]; parts: Part[]; onClose: () => void; onSaved: (p: Style) => Promise<unknown> }) {
  const [v, setV] = useState(start);
  const [live, setLive] = useState<Record<string, string>>({});
  const [at, setAt] = useState<"folder" | "season" | "file">("file");
  const box = useRef<HTMLFormElement>(null);
  const act = useAction();
  const change = (x: Partial<Style>) => setV({ ...v, ...x });
  const put = (token: string) => {
    const el = box.current?.querySelector<HTMLInputElement>(`[data-pattern=${at}] input`), old = v[at];
    const from = el?.selectionStart ?? old.length, to = el?.selectionEnd ?? old.length;
    change({ [at]: old.slice(0, from) + token + old.slice(to) });
    requestAnimationFrame(() => { el?.focus(); el?.setSelectionRange(from + token.length, from + token.length); });
  };
  const pattern = (k: "folder" | "season" | "file", label: string, help?: string) => (
    <div data-pattern={k} onFocus={() => setAt(k)}><Input label={label} value={v[k]} onChange={(x) => change({ [k]: x })} error={act.fields[k] ?? live[k]} help={help} /></div>
  );
  const groups = [...new Set(parts.map((p) => p.group))];
  const names = { folder: "folder", season: "season folder", file: "file" };
  return (
    <Dialog title={start.id ? `Edit ${start.name}` : "Add a naming profile"} onClose={onClose} wide>
      <form ref={box} onSubmit={act.submit(async () => { const { builtIn: _, ...body } = v; const p = await api<Style>("PUT", `/api/naming/${v.kind}`, { ...body, builtIn: false }); await onSaved(p); })} noValidate>
        {!!left?.length && <p className="muted">Left out, because Cachearr has nothing to put there: {left.join(" ")}</p>}
        <Input label="Name" value={v.name} onChange={(name) => change({ name })} error={act.fields.name} />
        {pattern("folder", v.kind === "movies" ? "Movie folder" : "Show folder")}
        {v.kind === "shows" && pattern("season", "Season folder", "Specials are season 0.")}
        {pattern("file", v.kind === "movies" ? "Movie file" : "Episode file")}
        <fieldset className="parts">
          <legend>Parts to add to the {names[at]}</legend>
          {groups.map((g) => {
            const list = parts.filter((p) => p.group === g && (at === "file" || !p.files) && !(at === "folder" && p.token.startsWith("{season")));
            return list.length > 0 && <div key={g}><span className="muted">{g}</span><div className="buttons">{list.map((p) => <button type="button" key={p.token} title={p.help} onMouseDown={(e) => e.preventDefault()} onClick={() => put(p.token)}>{p.token.slice(1, -1).replace(/:0+$/, "")}</button>)}</div></div>;
          })}
          <p className="help">Text inside the braces, as in {"{[Quality Full]}"}, is left out when there's nothing to show. {"{Title:60}"} cuts a part to 60 characters, and {"{title}"} writes it in lower case. Patterns from Sonarr and Radarr work too.</p>
        </fieldset>
        <div className="pair">
          <Choice label="Colons in titles" value={v.colon} onChange={(colon) => change({ colon })} options={[{ value: "smart", label: "Title: Part becomes Title - Part" }, { value: "dash", label: "Title: Part becomes Title- Part" }, { value: "delete", label: "Title: Part becomes Title Part" }]} />
          <Choice label="Between words in file names" value={v.spaces} onChange={(spaces) => change({ spaces })} options={[{ value: " ", label: "Spaces" }, { value: ".", label: "Dots" }, { value: "_", label: "Underscores" }]} />
        </div>
        {v.kind === "shows" && <Choice label="Several episodes in one file" value={v.several} onChange={(several) => change({ several })} options={[{ value: "range", label: "S01E01-E03 (read by every media server)" }, { value: "repeat", label: "S01E01E02E03" }]} />}
        <Look style={v} onProblems={setLive} />
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Saving…" : "Save and use"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

function ImportNames({ kind, onPick }: { kind: Kind; onPick: (f: Foreign) => void }) {
  const [list, setList] = useState<Foreign[]>();
  const act = useAction(), from = kind === "movies" ? "Radarr" : "Sonarr";
  const mine = list?.filter((f) => f.profile.kind === kind);
  return (
    <>
      <button disabled={act.busy} onClick={() => act.run(async () => setList(await api<Foreign[]>("GET", "/api/naming/import")))}>{act.busy ? "Asking…" : `Copy from ${from}`}</button>
      {act.error && <Problem>{act.error}</Problem>}
      {mine && <Dialog title={`Copy names from ${from}`} onClose={() => setList(undefined)}>
        {mine.length === 0 && <p>No {from} is connected. Add it under Settings, Services, or paste its patterns into a profile of your own.</p>}
        {mine.length > 0 && <ul className="rows">{mine.map((f) => <li key={f.from}><strong>{f.from}</strong>{f.error ? <span className="problem">{f.error}</span> : <button onClick={() => { setList(undefined); onPick(f); }}>Use its patterns</button>}</li>)}</ul>}
        <div className="buttons"><button onClick={() => setList(undefined)}>Close</button></div>
      </Dialog>}
    </>
  );
}

const shown = 50; // a long list is searched, not scrolled

function RenameDialog({ kind, onClose, onStarted }: { kind: Kind; onClose: () => void; onStarted: () => Promise<unknown> }) {
  const { data, error } = useApi<Change[]>(`/api/naming/${kind}/changes`);
  const [q, setQ] = useState("");
  const act = useAction();
  const folders = data?.filter((c) => c.folder).length ?? 0, files = data?.reduce((n, c) => n + c.files.length, 0) ?? 0;
  const hits = data?.filter((c) => c.title.toLowerCase().includes(q.trim().toLowerCase())) ?? [];
  return (
    <Dialog title={kind === "movies" ? "Rename your movies?" : "Rename your shows?"} onClose={onClose} wide>
      {error && <Problem>{error}</Problem>}
      {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Comparing names.</p>}
      {data && <>
        <p>{data.length ? `${both(folders, files)} would get a new name.` : "Everything already has the right name."} Subtitles and details are renamed with their video. Links keep leading to the same files, nothing on your debrid accounts changes, and you can undo it.</p>
        {data.length > 8 && <Input label="Find a title" value={q} onChange={setQ} />}
        <ul className="rows renames">
          {hits.slice(0, shown).map((c) => (
            <li key={c.id}>
              <details>
                <summary><strong>{c.title}{c.year ? ` (${c.year})` : ""}</strong> <span className="muted">{both(c.folder ? 1 : 0, c.files.length)}</span></summary>
                {c.folder && <Pair {...c.folder} />}
                {c.files.map((f) => <Pair key={f.old} {...f} />)}
              </details>
            </li>
          ))}
        </ul>
        {hits.length > shown && <p className="muted">And {hits.length - shown} more. Search to find one.</p>}
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons">
          {data.length > 0 && <button className="primary" disabled={act.busy} onClick={() => act.run(async () => { await api("POST", `/api/naming/${kind}/rename`, {}); await onStarted(); })}>{act.busy ? "Starting…" : "Rename now"}</button>}
          <button onClick={onClose}>{data.length ? "Not now" : "Close"}</button>
        </div>
      </>}
    </Dialog>
  );
}

export const Pair = ({ old, new: to }: { old: string; new: string }) => <dl className="pair-names"><dt>Old</dt><dd>{old}</dd><dt>New</dt><dd>{to}</dd></dl>;
