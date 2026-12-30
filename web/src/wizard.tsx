import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, useApi, type Adapter, type Integration, type LibrarySettings, type Profile } from "./api";
import { guides, seen } from "./guides";
import { CodeBlock, Instructions, ServerCheck } from "./instructions";
import { AddMovie } from "./movies";
import type { Spread } from "./mounts";
import { EpisodeOrderSetting } from "./order";
import { ServiceForm } from "./services";
import { starting } from "./starting";
import { listed } from "./words";
import { Confirm, HealthNote, Logo, PathInput, Problem, StatusMark, useAction } from "./ui";

type Step = { id: string; name: string; kind?: string; title: string; about: string; add?: string; one?: boolean; optional?: boolean };
const steps: Step[] = [
  { id: "debrid", name: "Debrid services", kind: "debrid", title: "Connect Your Debrid Service", about: "It holds the files you'll watch. Add every service you have: Cachearr looks on the first one first, and uses the others for what's missing and for backup copies.", add: "Add another debrid service" },
  { id: "mount", name: "Mounts", kind: "mount", title: "Add a Mount", about: "A mount shows your debrid files as if they were on your server. Every debrid service needs one. Decypharr is the best choice for most people.", add: "Add another mount" },
  { id: "indexers", name: "Indexers", kind: "indexer", title: "Add an Indexer", about: "This is where Cachearr searches for releases. One is enough. With several, it searches them all.", add: "Add another indexer" },
  { id: "titles", name: "Titles and artwork", kind: "metadata", title: "Connect TMDB", about: "Cachearr gets titles, release dates and artwork from TMDB. It's free, and Cachearr can't look up titles without it.", one: true },
  { id: "library", name: "Library folders", title: "Choose Your Library Folders", about: "Cachearr puts a link to each file here, and your media server reads them. These are paths inside the containers." },
  { id: "servers", name: "Media servers", kind: "media_server", title: "Add Your Media Server", about: "Cachearr tells it about new titles, and asks what's playing before it replaces a file. You can add several, or skip this.", add: "Add another media server", optional: true },
  { id: "quality", name: "Quality", title: "Choose a Quality", about: "This is used for new titles. You can choose differently for any title, and change or add profiles later in Settings." },
  { id: "test", name: "Test title", title: "Try It With a Movie", about: "Add a movie that's out to stream or buy. If it links, everything works together.", optional: true },
];

const order = Object.keys(guides); // what suits most people comes first
const working = (i: Integration) => i.enabled && (i.health.state === "ok" || i.health.state === "warning");

// Goes through a first setup, one part at a time. Every part uses the same forms and checks as Settings.
export function Wizard({ go }: { go: (p: string) => void }) {
  const saved = useApi<{ step: string; done: boolean }>("/api/wizard");
  const list = useApi<Integration[]>("/api/integrations", "integrations");
  const adapters = useApi<Adapter[]>("/api/adapters");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations profiles");
  const [now, setNow] = useState<string>();
  const [reached, setReached] = useState(0); // folders and quality start with a value, so they count once someone has been past them
  const act = useAction();
  const top = useRef<HTMLHeadingElement>(null);
  useEffect(() => { document.title = "Setup Wizard · Cachearr"; }, []);
  useEffect(() => {
    if (!saved.data || now !== undefined) return;
    const n = steps.findIndex((s) => s.id === saved.data!.step);
    setReached(saved.data.done ? steps.length : n);
    setNow(saved.data.done || n < 0 ? steps[0]!.id : saved.data.step);
  }, [saved.data]);
  const error = saved.error || list.error || adapters.error || set.error || act.error;
  if (!now || !list.data || !adapters.data || !set.data) return <main className="entry"><Logo />{error ? <Problem>{error}</Problem> : <p role="status"><span className="spinner" aria-hidden="true" />Loading.</p>}</main>;

  const of = (kind?: string) => list.data!.filter((i) => i.kind === kind);
  const ready = (s: Step) => (s.kind ? of(s.kind).some(working) : s.id === "library" ? !!set.data!.folder : s.id === "quality");
  const at = steps.findIndex((s) => s.id === now), step = steps[at];
  const move = (id: string) => act.run(async () => {
    await api("PUT", "/api/wizard", { step: id, done: id === "done" || !!saved.data?.done });
    setNow(id);
    window.scrollTo(0, 0);
    top.current?.focus();
  });
  const next = () => { setReached(Math.max(reached, at + 1)); return move(steps[at + 1]?.id ?? "done"); };
  return (
    <main className="wizard">
      <header><Logo small /><strong>Setup Wizard</strong><button onClick={() => go("/")}>{now === "done" ? "Close" : "Finish later"}</button></header>
      <ol className="wizard-steps" aria-label="Steps">
        <li className="done"><span>Admin account</span></li>
        {steps.map((s, n) => <li key={s.id} className={ready(s) && (s.kind || n < reached) ? "done" : undefined}><button aria-current={s.id === now ? "step" : undefined} disabled={act.busy} onClick={() => move(s.id)}>{s.name}</button></li>)}
      </ol>
      <section>
        <p className="muted">{step ? `Step ${at + 2} of ${steps.length + 1}` : "All steps done"}</p>
        <h1 ref={top} tabIndex={-1}>{step ? step.title : "Cachearr Is Ready"}</h1>
        {error && <Problem>{error}</Problem>}
        {step && <p>{step.about}</p>}
        {step?.kind && <ServicesStep key={step.id} step={step} all={list.data} mine={of(step.kind)} adapters={adapters.data.filter((a) => a.kind === step.kind).sort((a, b) => order.indexOf(a.type) - order.indexOf(b.type))} every={adapters.data} reload={list.reload} />}
        {step?.id === "library" && <FoldersStep settings={set.data} onSaved={async () => { await set.reload(); await next(); }} />}
        {step?.id === "quality" && <QualityStep settings={set.data} onSaved={set.reload} />}
        {step?.id === "test" && <TestStep settings={set.data} />}
        {!step && <Finished missing={set.data.missing} go={go} />}
        {step && <footer>
          {!ready(step) && !step.optional && <p className="muted">You can come back to this, but Cachearr can't find anything without it.</p>}
          <div className="buttons">
            {at > 0 && <button disabled={act.busy} onClick={() => move(steps[at - 1]!.id)}>Back</button>}
            {step.id === "library" ? <button className="primary" type="submit" form="folders">Save and continue</button>
              : ready(step) || step.id === "test" ? <button className="primary" disabled={act.busy} onClick={next}>{step.id === "test" ? "Finish" : "Continue"}</button> : null}
            {!ready(step) && step.id !== "test" && <button disabled={act.busy} onClick={next}>Skip for now</button>}
          </div>
        </footer>}
      </section>
    </main>
  );
}

function ServicesStep({ step, all, mine, adapters, every, reload }: { step: Step; all: Integration[]; mine: Integration[]; adapters: Adapter[]; every: Adapter[]; reload: () => Promise<void> }) {
  const [picked, setPicked] = useState<Adapter | undefined>(() => (step.one && !mine.length ? adapters[0] : undefined));
  const [adding, setAdding] = useState(false), [editing, setEditing] = useState<Integration>(), [removing, setRemoving] = useState<Integration>();
  const spread = useApi<Spread[]>(step.kind === "mount" ? "/api/mounts" : "", "integrations");
  const act = useAction();
  const bare = spread.data?.filter((x) => !x.mount) ?? [];
  const move = (n: number, by: number) => act.run(async () => {
    const ids = mine.map((i) => i.id);
    [ids[n], ids[n + by]] = [ids[n + by]!, ids[n]!];
    await api("PUT", "/api/integrations/order", { kind: step.kind, ids });
    await reload();
  });
  const choosing = !picked && (adding || !mine.length);
  return (
    <>
      {step.kind === "media_server" && <div className="careful" role="note"><strong>Before you add a library</strong>
        <p>Turn off preview thumbnails, chapter images, and intro and credits detection in your media server. They read every file from start to end, which your debrid service then has to send. For a whole library that's terabytes, and it can get your account limited. Choose your server below for the exact settings. Once it's connected, Cachearr checks them for you.</p></div>}
      {mine.length > 0 && <ol className="services">{mine.map((i, n) => (
        <li key={i.id}>
          <div className="service-top">{step.kind === "debrid" && mine.length > 1 && <span className="rank" aria-label={`Choice ${n + 1}`}>{n + 1}</span>}<h3>{i.name}</h3><StatusMark state={i.health.state} off={!i.enabled} /></div>
          {i.enabled && <HealthNote health={i.health} />}
          <div className="buttons">
            {step.kind === "debrid" && mine.length > 1 && <><button aria-label={`Move ${i.name} up`} disabled={n === 0 || act.busy} onClick={() => move(n, -1)}>↑</button><button aria-label={`Move ${i.name} down`} disabled={n === mine.length - 1 || act.busy} onClick={() => move(n, 1)}>↓</button></>}
            <button disabled={act.busy} onClick={() => act.run(async () => { await api("POST", `/api/integrations/${i.id}/check`); await reload(); })}>{act.busy ? "Checking…" : "Check again"}</button>
            <button onClick={() => setEditing(i)}>Edit</button><button onClick={() => setRemoving(i)}>Remove</button>
          </div>
        </li>
      ))}</ol>}
      {act.error && <Problem>{act.error}</Problem>}
      {mine.length > 0 && bare.length > 0 && <div className="note warning"><strong>{listed(bare.map((x) => x.service))} {bare.length > 1 ? "have" : "has"} no mount yet.</strong><p>Add another mount, or edit the one above if it also holds {bare.length > 1 ? "those services" : "that service"}. Until then, Cachearr can't use {bare.length > 1 ? "them" : "it"}.</p></div>}
      {step.kind === "media_server" && mine.length > 0 && <ServerCheck />}
      {step.kind === "metadata" && mine.some(working) && <EpisodeOrderSetting adapters={every} />}
      {mine.length > 0 && !picked && !adding && !step.one && <button onClick={() => setAdding(true)}>{step.add}</button>}
      {choosing && <div className="picker">{adapters.map((a) => <button key={a.type} onClick={() => setPicked(a)}><strong>{a.name}</strong><span>{a.description}</span></button>)}</div>}
      {choosing && adding && <button onClick={() => setAdding(false)}>Cancel</button>}
      {picked && <section className="connect">
        <h2>{picked.name}</h2>
        <Instructions type={picked.type} />
        <h3>Connect {picked.name}</h3>
        <ServiceForm key={picked.type + mine.length} inline adapter={picked} start={starting(picked, all, spread.data ?? [])} onClose={() => { setPicked(undefined); setAdding(false); }} onSaved={() => { setPicked(undefined); setAdding(false); void reload(); }} />
      </section>}
      {editing && <ServiceForm adapter={adapters.find((a) => a.type === editing.type)!} saved={editing} onClose={() => setEditing(undefined)} onSaved={async () => { const { id } = editing; setEditing(undefined); await act.run(() => api("POST", `/api/integrations/${id}/check`)); await reload(); }} />}
      {removing && <Confirm title={`Remove ${removing.name}?`} text="Cachearr will stop using this service and delete its saved key. Nothing in the service itself changes." action="Remove service" onConfirm={async () => { await api("DELETE", `/api/integrations/${removing.id}`); await reload(); }} onClose={() => setRemoving(undefined)} />}
    </>
  );
}

function FoldersStep({ settings, onSaved }: { settings: LibrarySettings; onSaved: () => Promise<unknown> }) {
  const [v, setV] = useState({ folder: settings.folder || "/library/movies", shows: settings.shows || "/library/shows" });
  const act = useAction();
  const { missing: _, missingShows: _s, ...rest } = settings;
  return (
    <>
      <form id="folders" className="narrow" onSubmit={act.submit(async () => { await api("PUT", "/api/settings/library", { ...rest, ...v }); await onSaved(); })}>
        <PathInput label="Movies folder" value={v.folder} onChange={(folder) => setV({ ...v, folder })} error={act.fields.folder} help="Usually /library/movies. Don't use a folder that Radarr manages." />
        <PathInput label="Shows folder" value={v.shows} onChange={(shows) => setV({ ...v, shows })} error={act.fields.shows} help="Usually /library/shows. Leave it empty if you only want movies, and don't use a folder that Sonarr manages." />
        <div role="status">{act.busy && <p className="muted"><span className="spinner" aria-hidden="true" />Checking that Cachearr can make links there.</p>}</div>
        {act.error && <Problem>{act.error}</Problem>}
      </form>
      <h2>Your Media Server Needs the Same Paths</h2>
      <p>Each link holds the full path of its file in <code>/mounts</code>, and your media server follows that path by itself. If its paths differ, titles show up but don't play. Give it these two volumes:</p>
      <CodeBlock label="volumes" text={seen} />
      <p className="muted">Replace <code>{"${LIBRARY}"}</code> and <code>{"${MOUNTS}"}</code> with your folders if it doesn't use the same <code>.env</code> file. <code>rslave</code> lets it see a mount again after the mount restarts.</p>
    </>
  );
}

function QualityStep({ settings, onSaved }: { settings: LibrarySettings; onSaved: () => Promise<void> }) {
  const list = useApi<Profile[]>("/api/profiles", "profiles");
  const act = useAction();
  const { missing: _, missingShows: _s, ...rest } = settings;
  if (list.error) return <Problem>{list.error}</Problem>;
  return (
    <>
      <fieldset className="quality-choice" disabled={act.busy}><legend className="hidden">Quality</legend>{list.data?.map((p) => (
        <label key={p.id}><input type="radio" name="quality" checked={settings.profile === p.id} onChange={() => act.run(async () => { await api("PUT", "/api/settings/library", { ...rest, profile: p.id }); await onSaved(); })} />
          <span><strong>{p.name}</strong><span className="muted">{p.description}</span></span></label>
      ))}</fieldset>
      <p role="status" className="muted">{act.busy ? <><span className="spinner" aria-hidden="true" />Saving.</> : ""}</p>
      {(act.error || act.fields.folder) && <Problem>{act.error || `Choose your library folders first. ${act.fields.folder}`}</Problem>}
    </>
  );
}

type Tested = { id: string; status: "waiting" | "wanted" | "working" | "available"; note: string; info: { title: string; year: number } };
function TestStep({ settings }: { settings: LibrarySettings }) {
  const [id, setId] = useState(""), [open, setOpen] = useState(false);
  if (settings.missing) return <div className="note warning"><strong>One part is still missing.</strong><p>{settings.missing} Go back to that step.</p></div>;
  return (
    <>
      {id && <Outcome key={id} id={id} />}
      <button className={id ? undefined : "primary"} aria-haspopup="dialog" onClick={() => setOpen(true)}>{id ? "Try another movie" : "Find a movie"}</button>
      {open && <AddMovie once profile={settings.profile} go={(p) => { setId(p.split("/").pop()!); setOpen(false); }} onClose={() => setOpen(false)} />}
    </>
  );
}

function Outcome({ id }: { id: string }) {
  const { data: m, error } = useApi<Tested>(`/api/movies/${id}`, "movies");
  if (error) return <Problem>{error}</Problem>;
  if (!m) return null;
  const name = `${m.info.title}${m.info.year ? ` (${m.info.year})` : ""}`;
  let body: ReactNode;
  if (m.status === "available") body = <><strong className="status ok">It works</strong><p>{name} is linked and ready. Play it in your media server to be sure that its paths match too.</p></>;
  else if (m.status === "working") body = <><strong><span className="spinner" aria-hidden="true" />{name}</strong><p>{m.note || "Working on it."}</p></>;
  else if (m.status === "waiting") body = <><strong>{name} isn't out yet</strong><p>{m.note} Cachearr will get it when it is. Try one that's already out to stream.</p></>;
  else body = <><strong>{name} isn't linked yet</strong><p>{m.note}</p><p className="muted">Cachearr keeps looking. This can happen with a movie that isn't cached, even when everything is set up well, so try another one too.</p></>;
  return <div className="connect" role="status">{body}</div>;
}

const more: [string, string, string][] = [
  ["/settings/import", "Import from Sonarr and Radarr", "Choose which titles come along."],
  ["/settings/services/notifications", "Get notified", "By email, ntfy, webhook or Apprise."],
  ["/settings/backups", "Back up Cachearr", "Its library list, users and settings, on a schedule."],
  ["/settings/users", "Add people", "Give each person a sign-in, with only the rights they need."],
];
function Finished({ missing, go }: { missing: string; go: (p: string) => void }) {
  return (
    <>
      {missing ? <div className="note warning"><strong>One part is still missing.</strong><p>{missing} Until then, Cachearr can't find anything.</p></div> : <p>Everything Cachearr needs is connected. Add movies and TV shows from their pages.</p>}
      <h2>What You Can Do Next</h2>
      <div className="picker">{more.map(([path, name, about]) => <button key={path} onClick={() => go(path)}><strong>{name}</strong><span>{about}</span></button>)}</div>
      <div className="buttons"><button className="primary" onClick={() => go("/")}>Go to Home</button></div>
    </>
  );
}

// On Home, for an admin who left before the end.
export function Unfinished({ go }: { go: (p: string) => void }) {
  const { data } = useApi<{ step: string; done: boolean }>("/api/wizard");
  const act = useAction(), [gone, setGone] = useState(false);
  if (!data || data.done || gone) return null;
  return <section className="setup"><h2>Finish setting up Cachearr</h2><p>The setup wizard continues where you left off.</p><div className="buttons"><button className="primary" onClick={() => go("/wizard")}>Continue setup</button><button disabled={act.busy} onClick={() => act.run(async () => { await api("PUT", "/api/wizard", { ...data, done: true }); setGone(true); })}>Don't show this again</button></div>{act.error && <Problem>{act.error}</Problem>}</section>;
}
