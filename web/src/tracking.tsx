import { useEffect, useState } from "react";
import { api, message, useApi, type Field, type User } from "./api";
import { RemoveViewing, sentText } from "./history";
import { can } from "./movies";
import { AdapterField, Check, Choice, Confirm, Dialog, Input, Problem, StatusMark, useAction } from "./ui";
import { called, plural, remark, type History, type Viewing } from "./viewing";
import { person, soon, when } from "./words";

type Place = { id: string; name: string; type: string; accounts: string[]; limited: boolean; syncedAt: number; trouble: string };
type Tracker = { type: string; name: string; account: string; settings: Record<string, string>; secretsSet: string[]; trouble: string; sentAt: number; waiting: number; unknown: number; older: number; undated: number; nextAt: number; resting: boolean };
type Offer = { type: string; name: string; description: string; fields: Field[]; code: boolean; closed?: string };
type Mine = { on: boolean; marks: boolean; servers: Place[]; trackers: Tracker[]; offers: Offer[] };

// Connects a tracker with a key, or changes it.
function KeyDialog({ offer, saved, onDone, onClose }: { offer: Offer; saved?: Tracker; onDone: () => Promise<unknown>; onClose: () => void }) {
  const [values, setValues] = useState<Record<string, string>>(() => ({ ...Object.fromEntries(offer.fields.map((f) => [f.key, f.type === "select" ? f.options?.[0]?.value ?? "" : f.default ?? ""]).filter(([, v]) => v)), ...saved?.settings }));
  const act = useAction();
  const kept = (k: string) => !!saved?.secretsSet.includes(k);
  // An untouched or emptied secret means "keep the saved one".
  const sent = () => Object.fromEntries(Object.entries(values).filter(([k, v]) => !(v === "" && kept(k))));
  return (
    <Dialog title={saved ? `Edit ${offer.name}` : `Connect ${offer.name}`} onClose={onClose}>
      <form noValidate onSubmit={act.submit(async () => { await api("PUT", `/api/me/trackers/${offer.type}`, { values: sent() }); await onDone(); onClose(); })}>
        {offer.fields.map((f) => <AdapterField key={f.key} field={f} value={values[f.key] === "" && kept(f.key) ? undefined : values[f.key]} saved={kept(f.key)} error={act.fields[f.key]} onChange={(v) => setValues({ ...values, [f.key]: v })} />)}
        {!saved && <p className="muted">It gets what you finish from now on. Once it's connected, you can also send your older history.</p>}
        <div role="status">{act.busy && <p><span className="spinner" aria-hidden="true" />Checking it.</p>}</div>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{saved ? "Save" : "Connect"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

// Connects a tracker by a short code that's entered on its own site.
function CodeDialog({ offer, onDone, onClose }: { offer: Offer; onDone: () => Promise<unknown>; onClose: () => void }) {
  const [code, setCode] = useState<{ code: string; link: string; until: number; every: number }>();
  const [error, setError] = useState(""), [turn, setTurn] = useState(0);
  useEffect(() => {
    let over = false, t: ReturnType<typeof setTimeout>;
    const path = `/api/me/trackers/${offer.type}`;
    const poll = async (every: number) => {
      try {
        const { connected } = await api<{ connected: boolean }>("POST", path + "/poll");
        if (over) return;
        if (!connected) { t = setTimeout(() => void poll(every), every * 1000); return; }
        await onDone(); onClose();
      } catch (e) { if (!over) { setCode(undefined); setError(message(e)); } }
    };
    setCode(undefined); setError("");
    // A moment later, so that opening it doesn't ask for two codes.
    t = setTimeout(() => void api<{ code: string; link: string; until: number; every: number }>("POST", path + "/code").then((c) => { if (over) return; setCode(c); t = setTimeout(() => void poll(c.every), c.every * 1000); }, (e) => { if (!over) setError(message(e)); }), 50);
    return () => { over = true; clearTimeout(t); };
  }, [offer.type, turn]);
  return (
    <Dialog title={`Connect ${offer.name}`} onClose={onClose}>
      {code ? <><p>Open {offer.name}, sign in there and enter this code:</p><p className="code">{code.code}</p><p><a className="button" href={code.link} target="_blank" rel="noreferrer">Open {offer.name}</a></p></> : !error && <p role="status"><span className="spinner" aria-hidden="true" />Getting a code.</p>}
      {code && <p role="status" className="muted"><span className="spinner" aria-hidden="true" />Waiting for you to enter it. The code works until {when(code.until)}.</p>}
      {error && <Problem>{error}</Problem>}
      <div className="buttons">{error && <button className="primary" onClick={() => setTurn(turn + 1)}>Get a new code</button>}<button onClick={onClose}>Cancel</button></div>
    </Dialog>
  );
}

// What a tracker makes of something without a date.
const dateless: Record<string, string> = {
  yamtrack: "Yamtrack shows them as watched, without a date.",
  scrob: "Scrob shows them as watched on an unknown date.",
  simkl: "Simkl shows them as watched a very long time ago.",
  mdblist: "MDBList can't show that a date is unknown, so they get January 1, 1970.",
};

function Older({ t, send, onClose }: { t: Tracker; send: (undated: boolean) => Promise<unknown>; onClose: () => void }) {
  const [undated, setUndated] = useState(t.older === 0);
  const count = t.older + (undated ? t.undated : 0);
  return (
    <Confirm plain title={`Send older history to ${t.name}?`} text={`These are things you finished before you connected ${t.name}. What it already has isn't added twice.${count > 100 ? " This can take a while." : ""}`}
      action={`Send ${plural(count, "title")}`} onClose={onClose} onConfirm={() => send(undated)}>
      {t.undated > 0 && t.older > 0 && <Check label={`Also send ${plural(t.undated, "title")} without a date`} checked={undated} onChange={setUndated} />}
      {t.undated > 0 && <p className="muted">{t.older > 0 ? "Your media server knows you watched them, but not when." : "Your media server knows you watched these, but not when."} {dateless[t.type]}</p>}
    </Confirm>
  );
}

function TrackerRow({ t, offer, reload, onEdit }: { t: Tracker; offer?: Offer; reload: () => Promise<unknown>; onEdit: () => void }) {
  const act = useAction();
  const [doing, setDoing] = useState(""), [said, setSaid] = useState(""), [asking, setAsking] = useState<"older" | "off">();
  const path = `/api/me/trackers/${t.type}`;
  const facts = [t.sentAt > 0 && `last sent ${when(t.sentAt)}`, t.waiting > 0 && `${t.waiting} waiting`, t.unknown > 0 && `${plural(t.unknown, "title")} it doesn't have`].filter(Boolean).join(", ");
  return (
    <li className="tracker">
      <div className="way">
        <strong>{t.name}</strong>
        <div className="muted">{(t.account || t.settings.url) && <p>{t.account || t.settings.url}</p>}{facts && <p>{facts[0]!.toUpperCase() + facts.slice(1)}</p>}{t.waiting > 0 && t.nextAt > 0 && <p>{t.resting ? `${t.name} limits how much it takes in a day, and leaves some for your other apps. It goes on ${soon(t.nextAt)}.` : `${t.waiting > 1 ? "They're" : "It's"} sent ${soon(t.nextAt)}.`}</p>}{t.trouble && <p className="problem">{t.trouble}</p>}</div>
      </div>
      <div className="way-actions">
        <StatusMark state={t.trouble ? "warning" : "ok"} />
        <div className="buttons">
          <button disabled={act.busy} aria-label={`Test ${t.name}`} onClick={() => { setDoing("Testing it."); setSaid(""); void act.run(async () => { await api("POST", path + "/test"); setSaid("It works."); }).then(() => reload()); }}>Test</button>
          {t.older + t.undated > 0 && <button aria-haspopup="dialog" onClick={() => setAsking("older")}>Send older history</button>}
          {!offer?.closed && <button aria-haspopup="dialog" aria-label={`Edit ${t.name}`} onClick={onEdit}>{offer?.code ? "Connect again" : "Edit"}</button>}
          <button aria-label={`Disconnect ${t.name}`} onClick={() => setAsking("off")}>Disconnect</button>
        </div>
        <div role="status">{act.busy ? <p><span className="spinner" aria-hidden="true" />{doing}</p> : act.error ? <p className="problem">{act.error}</p> : said && <p className="status ok">{said}</p>}</div>
      </div>
      {asking === "older" && <Older t={t} onClose={() => setAsking(undefined)} send={async (undated) => { const { count } = await api<{ count: number }>("POST", path + "/older", { undated }); setSaid(`${plural(count, "title")} on the way.`); await reload(); }} />}
      {asking === "off" && <Confirm title={`Disconnect ${t.name}?`} text={`Nothing more is sent, and Cachearr forgets how to sign in. ${t.name} keeps what it already has.`} action="Disconnect" onClose={() => setAsking(undefined)} onConfirm={async () => { await api("DELETE", path); await reload(); }} />}
    </li>
  );
}

function Recent({ v, onRemove }: { v: Viewing; onRemove: () => void }) {
  const note = remark(v);
  return (
    <li>
      <div className="way"><strong>{called(v)}</strong><p className="muted">{v.server}{v.at > 0 && `, ${when(v.at)}`}{note && `, ${note}`}</p></div>
      <div className="way-actions">{v.sends.map((s) => { const [text, tone] = sentText(s); return <span key={s.name} className={`status ${tone}`} title={text}>{s.name}{s.state === "waiting" ? " waiting" : s.state === "unknown" ? " doesn't have it" : ""}</span>; })}
        <button aria-label={`Remove ${called(v)} from your history`} onClick={onRemove}>Remove</button></div>
    </li>
  );
}

export function Tracking({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error, reload } = useApi<Mine>("/api/me/tracking", "viewing integrations");
  const past = useApi<History>("/api/me/viewings", "viewing");
  const [open, setOpen] = useState<{ offer: Offer; saved?: Tracker }>();
  const [removing, setRemoving] = useState<Viewing>(), [forgetting, setForgetting] = useState(false);
  const act = useAction();
  const both = async () => { await Promise.all([reload(), past.reload()]); };
  const save = (x: Partial<Pick<Mine, "on" | "marks">>) => act.run(async () => { await api("PUT", "/api/me/tracking", { on: data!.on, marks: data!.marks, ...x }); await both(); });
  if (!data) return error ? <Problem>{error}</Problem> : null;
  const admin = can(me, "users.manage"), offers = data.offers.filter((o) => !data.trackers.some((t) => t.type === o.type));
  const items = past.data?.items ?? [];
  return (
    <>
      {!data.on && <section className="setup"><h2>Your watch history is off</h2><p>Turn it on, and Cachearr keeps what you watch on your media servers in one history that only you can see. It can also tell trackers what you finish.</p><button className="primary" disabled={act.busy} onClick={() => void save({ on: true })}>Turn on</button></section>}
      {act.error && <Problem>{act.error}</Problem>}
      <section>
        <h2>You on the Media Servers</h2>
        <p className="muted">Cachearr notes what these accounts watch. An admin links them to you.</p>
        {data.servers.length ? <ul className="rows ways">{data.servers.map((s) => (
          <li key={s.id}>
            <div className="way"><strong>{s.name}</strong><div className="muted">
              <p>{s.accounts.length ? s.accounts.join("; ") : admin ? "No account linked to you. Link one in Settings, under Users." : "No account linked to you. Ask an admin."}</p>
              {data.on && s.syncedAt > 0 && !s.trouble && <p>Last read {when(s.syncedAt)}.</p>}
              {s.limited && <p>Plex only says what you finished. What you stop partway isn't counted.</p>}
              {s.trouble && <p className="problem">{s.trouble}</p>}</div></div>
            {s.accounts.length > 0 && (s.trouble ? <StatusMark state="warning" /> : <span className="status ok"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 8.5 6.5 12 13 4.5" /></svg>Linked</span>)}
          </li>
        ))}</ul> : <p className="muted">No media server is connected to Cachearr yet.</p>}
        {admin && data.servers.length > 0 && <button onClick={() => go("/settings/users")}>Open Users</button>}
      </section>
      <section>
        <h2>Your Trackers</h2>
        <p className="muted">What you finish is marked as watched here. Nothing is sent until you connect one. If a tracker has its own link to Plex, Emby, Jellyfin or Silo, turn that off, or it gets everything twice.</p>
        <ul className="rows ways">
          {data.trackers.map((t) => { const offer = data.offers.find((o) => o.type === t.type); return <TrackerRow key={t.type} t={t} offer={offer} reload={both} onEdit={() => offer && setOpen({ offer, saved: t })} />; })}
          {offers.map((o) => <li key={o.type}><div className="way"><strong>{o.name}</strong><p className="muted">{o.closed || o.description}</p></div>{!o.closed && <button aria-haspopup="dialog" aria-label={`Connect ${o.name}`} onClick={() => setOpen({ offer: o })}>Connect</button>}</li>)}
        </ul>
      </section>
      {(data.on || items.length > 0) && <section>
        <h2>Recently Watched</h2>
        <p className="muted">Only you can see this.</p>
        {past.error && <Problem>{past.error}</Problem>}
        {items.length ? <><ul className="rows ways">{items.slice(0, 5).map((v) => <Recent key={v.id} v={v} onRemove={() => setRemoving(v)} />)}</ul><button onClick={() => go("/history")}>See all</button></> : past.data && <p className="muted">Nothing yet. New viewings appear within about 15 minutes.</p>}
      </section>}
      <section>
        <h2>Options</h2>
        <Check label="Keep a history of what I watch" checked={data.on} disabled={act.busy} onChange={(on) => void save({ on })} />
        <Check label="Show a watched mark on posters and episodes" checked={data.marks} disabled={act.busy} onChange={(marks) => void save({ marks })} />
        {!data.on && items.length > 0 && <button onClick={() => setForgetting(true)}>Delete my history</button>}
      </section>
      {open && (open.offer.code ? <CodeDialog offer={open.offer} onDone={both} onClose={() => setOpen(undefined)} /> : <KeyDialog {...open} onDone={both} onClose={() => setOpen(undefined)} />)}
      {removing && <RemoveViewing v={removing} onDone={both} onClose={() => setRemoving(undefined)} />}
      {forgetting && <Confirm title="Delete your watch history?" text="Everything in it goes, and that can't be undone. Your trackers and media servers keep what they have. If you turn the history on again, Cachearr reads what the media servers still know." action="Delete my history" onClose={() => setForgetting(false)} onConfirm={async () => { await api("DELETE", "/api/me/viewings"); await both(); }} />}
    </>
  );
}

type Account = { id: string; name: string; detail?: string; user: string };
type Server = { id: string; name: string; type: string; trouble: string; accounts: Account[] };

function AccountRow({ server, a, users, reload }: { server: Server; a: Account; users: User[]; reload: () => Promise<unknown> }) {
  const act = useAction();
  return (
    <li>
      <Choice label={a.name + (a.detail ? ` (${a.detail})` : "")} value={a.user} onChange={(user) => void act.run(async () => { await api("PUT", "/api/viewers", { server: server.id, account: a.id, user }); await reload(); })} options={[{ value: "", label: "Nobody" }, ...users.map((u) => ({ value: u.id, label: person(u.username, u.name) }))]} />
      <div role="status">{act.busy && <p className="muted"><span className="spinner" aria-hidden="true" />Saving.</p>}</div>
      {act.error && <Problem>{act.error}</Problem>}
    </li>
  );
}

function LinkDialog({ users, onClose }: { users: User[]; onClose: () => void }) {
  const { data, error, reload } = useApi<Server[]>("/api/viewers");
  const [q, setQ] = useState("");
  const words = q.toLowerCase().trim(), many = (data?.reduce((n, s) => n + s.accounts.length, 0) ?? 0) > 8;
  return (
    <Dialog read title="Media Server Accounts" onClose={onClose}>
      <div className="linking">
        <p className="muted">Choose whose each account is. One person can have several, also on the same server.</p>
        {error && <Problem>{error}</Problem>}
        {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Asking the media servers.</p>}
        {many && <Input label="Search accounts" type="search" value={q} onChange={setQ} />}
        {data?.length === 0 && <p>No media server is connected yet. Add one under Services.</p>}
        {data?.map((s) => { const list = s.accounts.filter((a) => `${a.name} ${a.detail ?? ""}`.toLowerCase().includes(words)); return (
          <section key={s.id}><h3>{s.name}</h3>
            {s.trouble && <Problem>{s.trouble}</Problem>}
            {s.type === "plex" && <p className="muted">For the owner, Cachearr sees everything. For others, Plex only says what they finished.</p>}
            {list.length ? <ul className="rows accounts">{list.map((a) => <AccountRow key={a.id} server={s} a={a} users={users} reload={reload} />)}</ul> : !s.trouble && <p className="muted">{words ? "No account matches." : "It has no accounts."}</p>}
          </section>
        ); })}
      </div>
    </Dialog>
  );
}

// Where an admin says who is who on the media servers.
export function Linking({ users }: { users: User[] }) {
  const [open, setOpen] = useState(false);
  return (
    <section>
      <h2>Media Server Accounts</h2>
      <p className="muted">Link people here to their accounts on Plex, Emby, Jellyfin and Silo, so they can keep a watch history and use trackers. Each person turns that on in My Profile, and only they can see what they watched.</p>
      <button aria-haspopup="dialog" onClick={() => setOpen(true)}>Link accounts</button>
      {open && <LinkDialog users={users} onClose={() => setOpen(false)} />}
    </section>
  );
}
