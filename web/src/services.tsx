import { useState } from "react";
import { api, useApi, type Adapter, type Health, type Integration, type LibrarySettings, type User } from "./api";
import { servicePage, SetupNote } from "./movies";
import { anotherDecypharr, MountUse, type Start } from "./mounts";
import { ConnectBazarr } from "./subtitles";
import { guides } from "./guides";
import { EpisodeOrderSetting, useOrder } from "./order";
import { Instructions, ServerCheck } from "./instructions";
import { Address, PageDefault, ChannelDialog, TestButton, type Channels } from "./notices";
import { AdapterField, Check, Confirm, Dialog, HealthNote, Input, moment, Problem, StatusMark, Tabs, useAction } from "./ui";

// Several services of a kind can work side by side, unless there's only one to choose from.
const kinds: { kind: string; path: string; tab?: string; title: string; about: string; add: string; one?: boolean; more?: { kind: string; about: string; add: string }[] }[] = [
  { kind: "debrid", path: "/settings/services", tab: "Debrid", title: "Debrid Services", about: "TorBox is asked what it has cached. Real-Debrid and AllDebrid can't say, so Cachearr tries the best few releases there. Each one also needs a mount. Your own Usenet provider can be used through Decypharr as well.", add: "Add debrid service" },
  { kind: "metadata", path: "/settings/services/metadata", title: "Metadata", about: "TMDB gives titles, release dates and artwork. The others are optional and add to it.", add: "Add TMDB", one: true, more: [
    { kind: "numbering", about: "Helps when a release numbers its episodes differently than TMDB, such as a two-parter in one file. Your library can also follow its episode order, below.", add: "Add TheTVDB" },
    { kind: "ratings", about: "Adds IMDb's score and Rotten Tomatoes' critics to the pages of your movies and shows. TMDB's own score is always there.", add: "Add OMDb" },
  ] },
  { kind: "indexer", path: "/settings/services/indexers", title: "Indexers", about: "Where Cachearr searches for releases. If you add several, it searches them all.", add: "Add indexer" },
  { kind: "mount", path: "/settings/services/mounts", title: "Mounts", about: "Show cached releases as files that your media server can play. TorBox's own WebDAV is needed for Usenet releases.", add: "Add mount" },
  { kind: "media_server", path: "/settings/services/media-servers", title: "Media Servers", about: "Told about each new title as soon as it's linked, and asked what's playing before a file is replaced.", add: "Add media server" },
  { kind: "subtitles", path: "/settings/services/subtitles", title: "Subtitles", about: "Finds subtitles for what's in your library.", add: "Add Bazarr", one: true },
  { kind: "storage", path: "/settings/services/storage", title: "Backup Storage", about: "Where copies of Cachearr's own data are kept. Each place has its own schedule under App Backups in Settings.", add: "Add backup storage" },
  { kind: "notifier", path: "/settings/services/notifications", title: "Notifications", about: "Tell you or your group what happens. Each one can send different events.", add: "Add notification service" },
  { kind: "manager", path: "/settings/services/import", tab: "Import", title: "Sonarr and Radarr", about: "Where titles can be imported from. Choose them under Import in Settings. You can remove these when you've finished importing.", add: "Add Sonarr or Radarr" },
];

const old = ["/settings/services/details", "/settings/services/scores"]; // where parts of Metadata used to be

export function Services({ me, path, go }: { me: User; path: string; go: (p: string) => void }) {
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations");
  const now = kinds.find((k) => k.path === path || k.kind === "metadata" && old.includes(path)) ?? kinds[0]!;
  const list = useApi<Integration[]>("/api/integrations", "integrations");
  const adapters = useApi<Adapter[]>("/api/adapters");
  const [open, setOpen] = useState<{ adapter: Adapter; saved?: Integration; start?: Start } | { pick: string }>();
  const [removing, setRemoving] = useState<Integration>();
  const [choosing, setChoosing] = useState<Integration>();
  const notices = useApi<Channels>("/api/notifications", "integrations notices");
  const act = useAction(), order = useOrder();
  const of = (kind: string) => list.data?.filter((i) => i.kind === kind) ?? [];
  const move = (kind: string, n: number, by: number) => act.run(async () => {
    const ids = of(kind).map((i) => i.id);
    [ids[n], ids[n + by]] = [ids[n + by]!, ids[n]!];
    await api("PUT", "/api/integrations/order", { kind, ids });
    await list.reload();
  });
  const find = (type: string) => adapters.data?.find((a) => a.type === type);
  const choices = (kind: string) => adapters.data?.filter((a) => a.kind === kind) ?? [];
  const fresh = (a: Adapter) => setOpen({ adapter: a, start: a.type === "decypharr" ? anotherDecypharr(of("mount")) : undefined });
  const add = (kind: string) => { const c = choices(kind); if (c.length === 1) fresh(c[0]!); else setOpen({ pick: kind }); };
  const card = (i: Integration, n: number, all: Integration[]) => (
    <li key={i.id}>
      <div className="service-top">
        {i.kind === "debrid" && <span className="rank" aria-label={`Choice ${n + 1}`}>{n + 1}</span>}
        <h3>{i.name}{find(i.type) && find(i.type)!.name !== i.name && <small>{find(i.type)!.name}</small>}</h3>
        <StatusMark state={i.health.state} off={!i.enabled} />
      </div>
      {i.enabled && <HealthNote health={i.health} />}
      {i.kind === "notifier" && notices.data && <Notices channel={notices.data.channels.find((c) => c.id === i.id)} on={i.enabled} />}
      <div className="service-foot">
        <span className="muted">{i.checkedAt ? `Checked ${moment(i.checkedAt)}` : ""}</span>
        <div className="buttons">
          {i.kind === "debrid" && all.length > 1 && <><button aria-label={`Move ${i.name} up`} disabled={n === 0 || act.busy} onClick={() => move(i.kind, n, -1)}>↑</button><button aria-label={`Move ${i.name} down`} disabled={n === all.length - 1 || act.busy} onClick={() => move(i.kind, n, 1)}>↓</button></>}
          {i.enabled && <button disabled={act.busy} onClick={() => act.run(async () => { await api("POST", `/api/integrations/${i.id}/check`); await list.reload(); })}>Check now</button>}
          {i.kind === "notifier" && notices.data?.channels.find((c) => c.id === i.id)?.shared && <button aria-haspopup="dialog" onClick={() => setChoosing(i)}>What it sends</button>}
          <button disabled={!find(i.type)} onClick={() => setOpen({ adapter: find(i.type)!, saved: i })}>Edit</button>
          <button onClick={() => setRemoving(i)}>Remove</button>
        </div>
      </div>
    </li>
  );
  const worst = (kind: string) => { const s = of(kind).filter((i) => i.enabled).map((i) => i.health.state); return s.includes("error") ? "error" : s.includes("warning") ? "warning" : undefined; };
  return (
    <>
      <Tabs inner label="Services" now={now.path} go={go} tabs={kinds.map((k) => ({ path: k.path, name: k.tab ?? k.title, state: worst(k.kind) ?? k.more?.map((m) => worst(m.kind)).find(Boolean) }))} />
      {set.data?.missing && servicePage(set.data.missing) !== now.path && <SetupNote me={me} missing={set.data.missing} go={go} />}
      {(list.error || adapters.error || act.error) && <Problem>{list.error || adapters.error || act.error}</Problem>}
      {list.data && adapters.data && [now].map((k) => (
        <section key={k.kind}>
          <h2>{k.title}</h2><p className="muted">{k.about}</p>
          {of(k.kind).length > 0 && <ol className="services">{of(k.kind).map(card)}</ol>}
          {(!k.one || of(k.kind).length === 0) && <button className={of(k.kind).length ? "" : "primary"} onClick={() => add(k.kind)}>{k.add}</button>}
          {k.kind === "metadata" && <p className="muted credit">Exact air times, and a second list of episodes to compare, come from <a href="https://www.tvmaze.com" target="_blank" rel="noreferrer">TVmaze</a>. That needs no key.</p>}
          {k.more?.map((m) => (
            <div key={m.kind} className="service-more">
              <h3>{adapters.data!.find((a) => a.kind === m.kind)?.name}<small>Optional</small></h3><p className="muted">{m.about}</p>
              {of(m.kind).length > 0 ? <ol className="services">{of(m.kind).map(card)}</ol> : <button onClick={() => add(m.kind)}>{m.add}</button>}
              {m.kind === "numbering" && of(m.kind).length > 0 && <p className="muted credit">Metadata provided by <a href="https://thetvdb.com" target="_blank" rel="noreferrer">TheTVDB</a>. Please consider adding missing information or <a href="https://thetvdb.com/subscribe" target="_blank" rel="noreferrer">subscribing</a>.</p>}
            </div>
          ))}
          {k.kind === "metadata" && of("metadata").length > 0 && <EpisodeOrderSetting adapters={adapters.data!} />}
          {k.kind === "storage" && of(k.kind).length > 0 && <button className="primary" onClick={() => go("/settings/backups")}>Set up backups</button>}
          {k.kind === "manager" && of(k.kind).length > 0 && <button className="primary" onClick={() => go("/settings/import")}>Choose what to import</button>}
          {k.kind === "subtitles" && of(k.kind).length > 0 && <ConnectBazarr />}
          {k.kind === "media_server" && of(k.kind).length > 0 && <ServerCheck />}
          {k.kind === "mount" && find("decypharr") && <MountUse saved={of("mount")} onOwn={(start) => setOpen({ adapter: find("decypharr")!, start })} />}
        </section>
      ))}
      {now.kind === "notifier" && <><PageDefault /><Address /></>}
      {open && "pick" in open && (
        <Dialog title={kinds.find((k) => k.kind === open.pick)!.add} onClose={() => setOpen(undefined)}>
          <div className="picker">
            {choices(open.pick).map((a) => <button key={a.type} onClick={() => fresh(a)}><strong>{a.name}</strong><span>{a.description}</span></button>)}
          </div>
          <div className="buttons"><button onClick={() => setOpen(undefined)}>Cancel</button></div>
        </Dialog>
      )}
      {open && "adapter" in open && <ServiceForm key={open.adapter.type} {...open} onClose={() => setOpen(undefined)} onSaved={() => { setOpen(undefined); void list.reload(); }} />}
      {choosing && notices.data && <ChannelDialog id={choosing.id} name={choosing.name} page={notices.data} onClose={() => setChoosing(undefined)} onSaved={() => { setChoosing(undefined); void notices.reload(); }} />}
      {removing && <Confirm title={`Remove ${removing.name}?`} text={`Cachearr will stop using this service and delete its saved key. Nothing in the service itself changes.${removing.kind === "numbering" && order === "TheTVDB" ? " Your library follows TheTVDB's episode order, so your shows won't get new episodes in the right order without it. You can switch to TMDB first." : ""}`} action="Remove service"
        onConfirm={async () => { await api("DELETE", `/api/integrations/${removing.id}`); await list.reload(); }} onClose={() => setRemoving(undefined)} />}
    </>
  );
}

// How sending is going, and a way to try it.
function Notices({ channel: c, on }: { channel?: Channels["channels"][number]; on: boolean }) {
  if (!c) return null;
  if (!c.shared) return <p className="muted">Only writes to people at their own address. To try it, send yourself a test from My Profile. To send to a shared address too, add one under Edit.</p>;
  return (
    <>
      {c.trouble ? <div className="note error"><strong>The last message couldn't be sent.</strong><p>{c.trouble}{c.waiting > 0 && ` Cachearr tries again ${moment(c.nextAt)}.`}</p></div>
        : (c.sentAt > 0 || c.waiting > 0) && <p className="muted">{c.sentAt > 0 && `Last message ${moment(c.sentAt)}. `}{c.waiting > 0 && `${c.waiting} waiting, to be sent ${moment(c.nextAt)}.`}</p>}
      {on && <TestButton plain path={`/api/notifications/${c.id}/test`} />}
    </>
  );
}

// The wizard shows it in the page, with the instructions above it.
export function ServiceForm({ adapter, saved, start, inline, onClose, onSaved }: { adapter: Adapter; saved?: Integration; start?: Start; inline?: boolean; onClose: () => void; onSaved: () => void }) {
  const [name, setName] = useState(saved?.name ?? start?.name ?? adapter.name);
  const [enabled, setEnabled] = useState(saved?.enabled ?? true);
  const [values, setValues] = useState<Record<string, string>>(saved?.settings ?? start?.values ?? {});
  const [result, setResult] = useState<Health>();
  const act = useAction();
  const base = saved ? `/api/integrations/${saved.id}` : "/api/integrations";
  // An untouched or emptied secret means "keep the saved one".
  const sent = () => Object.fromEntries(Object.entries(values).filter(([k, v]) => !(v === "" && saved?.secretsSet.includes(k))));
  const form = (
      <form onSubmit={act.submit(async () => {
        const i = await api<Integration>(saved ? "PATCH" : "POST", base, { ...(saved ? {} : { type: adapter.type }), name, enabled, values: sent() });
        if (inline) await api("POST", `/api/integrations/${i.id}/check`);
        onSaved();
      })}>
        {adapter.fields.map((f) => (
          <AdapterField key={f.key} field={f} value={values[f.key] === "" && saved?.secretsSet.includes(f.key) ? undefined : values[f.key]} saved={!!saved?.secretsSet.includes(f.key)} error={act.fields[f.key]}
            onChange={(v) => { setValues({ ...values, [f.key]: v }); setResult(undefined); }} />
        ))}
        <Input label="Name" value={name} onChange={setName} error={act.fields.name} />
        {!inline && <Check label="Use this service" checked={enabled} onChange={setEnabled} />}
        <div aria-live="polite">{act.busy ? <p className="muted"><span className="spinner" aria-hidden="true" />{inline ? `Checking ${adapter.name}…` : "Working…"}</p> : result && <HealthNote health={result} />}</div>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons">
          <button type="submit" className="primary" disabled={act.busy}>{inline ? "Connect" : "Save"}</button>
          <button type="button" disabled={act.busy} onClick={() => act.run(async () => { setResult(undefined); setResult(await api<Health>("POST", base + "/test", { ...(saved ? {} : { type: adapter.type }), values: sent() })); })}>Test</button>
          <button type="button" onClick={onClose}>Cancel</button>
        </div>
      </form>
  );
  if (inline) return form;
  return (
    <Dialog title={saved ? `Edit ${saved.name}` : `Add ${adapter.name}`} onClose={onClose}>
      {!saved && guides[adapter.type] && <details className="after"><summary>How to set up {adapter.name}</summary><Instructions type={adapter.type} /></details>}
      {form}
    </Dialog>
  );
}
