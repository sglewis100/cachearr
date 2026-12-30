import { useState } from "react";
import { api, useApi, type Field, type User } from "./api";
import { guides } from "./guides";
import { Instructions } from "./instructions";
import { same, SaveLine, useUnsaved } from "./unsaved";
import { AdapterField, Check, Confirm, Dialog, follow, Input, moment, Problem, useAction } from "./ui";

export type NoticeKind = { id: string; label: string; group: string };
export type NoticeOptions = { events: string[]; quiet: boolean; from: string; to: string; digest: boolean; at: string };

// Checkboxes for kinds of news, in their groups.
function Events({ kinds, on, onChange }: { kinds: NoticeKind[]; on: string[]; onChange: (on: string[]) => void }) {
  return [...new Set(kinds.map((k) => k.group))].map((g) => (
    <fieldset key={g}><legend>{g}</legend>{kinds.filter((k) => k.group === g).map((k) => (
      <Check key={k.id} label={k.label} checked={on.includes(k.id)} onChange={(x) => onChange(x ? [...on, k.id] : on.filter((e) => e !== k.id))} />
    ))}</fieldset>
  ));
}

type PageChoice = { kinds: NoticeKind[]; events: string[]; own?: boolean };

// What the Notifications page has. There's no "when" here: news is on it as soon as it happens.
function PageForm({ path, mine }: { path: string; mine?: boolean }) {
  const { data, error, reload } = useApi<PageChoice>(path, "notices");
  const [on, setOn] = useState<string[]>(), [saved, setSaved] = useState(false);
  const act = useAction();
  const now = on ?? data?.events ?? [], dirty = !!on && !!data && !same([...on].sort(), [...data.events].sort());
  const put = (events: string[] | null) => act.run(async () => { await api("PUT", path, { events }); await reload(); setOn(undefined); setSaved(true); });
  const save = () => put(now);
  useUnsaved(dirty, save);
  if (!data) return error ? <Problem>{error}</Problem> : null;
  return (
    <form noValidate className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
      <Events kinds={data.kinds} on={now} onChange={(x) => { setOn(x); setSaved(false); }} />
      {act.error && <Problem>{act.error}</Problem>}
      <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      {mine && data.own && <div><button type="button" disabled={act.busy} onClick={() => void put(null)}>Go back to the default</button></div>}
    </form>
  );
}

export const MyPage = () => (
  <section>
    <h2>Notifications Page</h2>
    <p className="muted">What you see on the Notifications page and in its unread count. It doesn't change what's sent to you.</p>
    <PageForm path="/api/me/inbox" mine />
  </section>
);

export const PageDefault = () => (
  <section>
    <h2>Notifications Page Default</h2>
    <p className="muted">What people see on Cachearr's own Notifications page, as far as their role allows, unless they choose for themselves in My Profile.</p>
    <PageForm path="/api/settings/inbox" />
  </section>
);

// Which events to send one way, and when.
function NoticeDialog({ way, kinds, zone, onSaved, onClose }: { way: Way; kinds: NoticeKind[]; zone: string; onSaved: () => void; onClose: () => void }) {
  const [o, setO] = useState(way.options);
  const act = useAction();
  const set = (x: Partial<NoticeOptions>) => setO({ ...o, ...x });
  return (
    <Dialog title={way.id === "email" ? "What you get by email" : `What ${way.name} sends`} onClose={onClose}>
      <form noValidate onSubmit={act.submit(async () => { await api("PUT", `/api/me/notifications/${way.id}`, { options: o }); onSaved(); })}>
        <Events kinds={kinds} on={o.events} onChange={(events) => set({ events })} />
        <fieldset><legend>When</legend>
          <Check label="Send everything once a day" checked={o.digest} onChange={(digest) => set({ digest })} />
          {o.digest ? <Input label="At" type="time" value={o.at} onChange={(at) => set({ at })} error={act.fields.at} /> : <>
            <Check label="Send nothing during quiet hours" checked={o.quiet} onChange={(quiet) => set({ quiet })} />
            {o.quiet && <div className="times"><Input label="From" type="time" value={o.from} onChange={(from) => set({ from })} error={act.fields.from} /><Input label="Until" type="time" value={o.to} onChange={(to) => set({ to })} error={act.fields.to} /></div>}
          </>}
          <p className="help">{o.digest || o.quiet ? `Times are in the server's time zone, ${zone}. ` : ""}{o.digest ? "" : "Cachearr waits two minutes before sending, so things that happen close together arrive as one message. Tests are sent at once."}</p>
        </fieldset>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>Save</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

// A button that sends a test, with the outcome beside it.
export function TestButton({ path, plain, onDone }: { path: string; plain?: boolean; onDone?: () => void }) {
  const act = useAction();
  const [sent, setSent] = useState(false);
  return (
    <div className="search-line">
      <button type="button" className={plain ? undefined : "primary"} disabled={act.busy} onClick={() => { setSent(false); void act.run(async () => { await api("POST", path); setSent(true); }).then(() => onDone?.()); }}>{act.busy ? "Sending…" : "Send a test"}</button>
      <div role="status">{act.busy ? <p><span className="spinner" aria-hidden="true" />Sending a test.</p> : act.error ? <p className="problem">{act.error}</p> : sent && <p className="status ok">Sent. Check that it arrived.</p>}</div>
    </div>
  );
}

type Way = { id: string; type: string; name: string; settings: Record<string, string>; secretsSet: string[]; enabled: boolean; options: NoticeOptions; trouble: string; sentAt: number; waiting: number; nextAt: number };
type Offer = { type: string; name: string; description: string; fields: Field[] };
type Mine = { kinds: NoticeKind[]; available: boolean; zone: string; email: Way; ways: Way[]; offers: Offer[] };

// Adds one of a person's own services, or changes it.
function WayDialog({ offer, saved, onClose, onSaved }: { offer: Offer; saved?: Way; onClose: () => void; onSaved: (id: string) => void }) {
  const [values, setValues] = useState<Record<string, string>>(saved?.settings ?? {});
  const [name, setName] = useState(saved?.name ?? offer.name);
  const act = useAction();
  const kept = (k: string) => !!saved?.secretsSet.includes(k);
  // An untouched or emptied secret means "keep the saved one".
  const sent = () => Object.fromEntries(Object.entries(values).filter(([k, v]) => !(v === "" && kept(k))));
  const guide = guides[offer.type];
  return (
    <Dialog title={saved ? `Edit ${saved.name}` : `Add ${offer.name}`} onClose={onClose}>
      {!saved && guide && <details className="after"><summary>How to set up {offer.name}</summary><Instructions type={offer.type} /></details>}
      <form noValidate onSubmit={act.submit(async () => { onSaved((await api<{ id: string }>(saved ? "PUT" : "POST", saved ? `/api/me/notifications/${saved.id}` : "/api/me/notifications", { ...(saved ? {} : { type: offer.type }), name, values: sent() })).id); })}>
        {offer.fields.map((f) => <AdapterField key={f.key} field={f} value={values[f.key] === "" && kept(f.key) ? undefined : values[f.key]} saved={kept(f.key)} error={act.fields[f.key]} onChange={(v) => setValues({ ...values, [f.key]: v })} />)}
        <Input label="Name" value={name} onChange={setName} error={act.fields.name} help="To tell it apart from your others, such as Family phone." />
        <div role="status">{act.busy && <p><span className="spinner" aria-hidden="true" />Checking it.</p>}</div>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>Save</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

const clock = (hhmm: string) => new Date(`2000-01-01T${hhmm}`).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });

// What one way sends and when, in a line.
export const sends = (o: NoticeOptions, kinds: NoticeKind[]) => {
  const on = kinds.filter((k) => o.events.includes(k.id));
  if (!on.length) return "Sends nothing yet. Choose what it sends.";
  const what = on.length === kinds.length ? "Sends all news" : on.length <= 2 ? `Sends ${on.map((k) => `\u201c${k.label}\u201d`).join(" and ")}` : `Sends ${on.length} of ${kinds.length} kinds of news`;
  return `${what}${o.digest ? `, once a day at ${clock(o.at)}` : o.quiet ? `, but not from ${clock(o.from)} to ${clock(o.to)}` : ""}.`;
};

// One way to get notifications, with its switch, how the last one went, and a test.
function WayRow({ way, about, kinds, reload, onChoose, onEdit, onRemove }: { way: Way; about?: string; kinds: NoticeKind[]; reload: () => Promise<void>; onChoose: () => void; onEdit?: () => void; onRemove?: () => void }) {
  const act = useAction();
  const path = `/api/me/notifications/${way.id}`;
  return (
    <li>
      <div className="way">
        <Check label={way.name} checked={way.enabled} onChange={(enabled) => act.run(async () => { await api("PUT", path, { enabled }); await reload(); })} />
        <div className="muted">
          {about && <p>{about}</p>}
          {!way.enabled ? <p>Off.</p> : <p>{sends(way.options, kinds)}</p>}
          {way.enabled && (way.trouble ? <p className="problem">The last message didn't arrive: {way.trouble}</p> : way.sentAt > 0 && <p>Last sent {moment(way.sentAt)}.</p>)}
          {way.enabled && way.waiting > 0 && <p>{way.waiting} waiting, to be sent {moment(way.nextAt)}.</p>}
        </div>
        {act.error && <Problem>{act.error}</Problem>}
      </div>
      <div className="way-actions">
        {way.enabled && <TestButton plain path={path + "/test"} onDone={reload} />}
        <div className="buttons">
          <button aria-haspopup="dialog" aria-label={`What it sends: ${way.name}`} onClick={onChoose}>What it sends</button>
          {onEdit && <button aria-label={`Edit ${way.name}`} onClick={onEdit}>Edit</button>}
          {onRemove && <button aria-label={`Remove ${way.name}`} onClick={onRemove}>Remove</button>}
        </div>
      </div>
    </li>
  );
}

export function MyNotices({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error, reload } = useApi<Mine>("/api/me/notifications", "notices integrations");
  const [open, setOpen] = useState<{ offer: Offer; saved?: Way }>();
  const [picking, setPicking] = useState(false);
  const [choosing, setChoosing] = useState("");
  const [removing, setRemoving] = useState<Way>();
  const mail = !!data?.available && !!me.email;
  const chosen = data && [data.email, ...data.ways].find((w) => w.id === choosing);
  const add = () => { if (data!.offers.length === 1) setOpen({ offer: data!.offers[0]! }); else setPicking(true); };
  const manages = me.permissions?.includes("integrations.manage");
  return (
    <section>
      <h2>Sent to You</h2>
      {error && <Problem>{error}</Problem>}
      {data && <>
        <p className="muted">Ways to hear from Cachearr when you're not looking at it. Each one has its own choice of news and times, so your phone and your family's can get different things.</p>
        {(mail || data.ways.length > 0) && <ul className="rows ways">
          {mail && <WayRow way={data.email} kinds={data.kinds} about={`Sent to ${me.email}.`} reload={reload} onChoose={() => setChoosing("email")} />}
          {data.ways.map((w) => { const offer = data.offers.find((o) => o.type === w.type); return <WayRow key={w.id} way={w} kinds={data.kinds} reload={reload} onChoose={() => setChoosing(w.id)} onEdit={offer && (() => setOpen({ offer, saved: w }))} onRemove={() => setRemoving(w)} />; })}
        </ul>}
        {!mail && <p className="muted">{data.available ? <>To get news by email, save your email address under <a href="/profile" onClick={follow("/profile", go)}>Profile</a>.</> : manages ? <>To get news by email, connect a mail server under <a href="/settings/services/notifications" onClick={follow("/settings/services/notifications", go)}>Notifications in Services</a>.</> : "Email isn't set up on this server yet. An admin can connect it."}</p>}
        {data.offers.length > 0 && <button aria-haspopup="dialog" onClick={add}>Add notification service</button>}
      </>}
      {picking && data && <Dialog title="Add notification service" onClose={() => setPicking(false)}>
        <div className="picker">{data.offers.map((o) => <button key={o.type} onClick={() => { setPicking(false); setOpen({ offer: o }); }}><strong>{o.name}</strong><span>{o.description}</span></button>)}</div>
        <div className="buttons"><button onClick={() => setPicking(false)}>Cancel</button></div>
      </Dialog>}
      {open && <WayDialog {...open} onClose={() => setOpen(undefined)} onSaved={(id) => { const fresh = !open.saved; setOpen(undefined); void reload().then(() => fresh && setChoosing(id)); }} />}
      {chosen && data && <NoticeDialog key={choosing} way={chosen} kinds={data.kinds} zone={data.zone} onClose={() => setChoosing("")} onSaved={() => { setChoosing(""); void reload(); }} />}
      {removing && <Confirm title={`Remove ${removing.name}?`} text={`You'll no longer get notifications through ${removing.name}, and Cachearr forgets its settings.`} action="Remove" onClose={() => setRemoving(undefined)} onConfirm={async () => { await api("DELETE", `/api/me/notifications/${removing.id}`); await reload(); }} />}
    </section>
  );
}

// Where people open Cachearr, so messages can link to it.
export function Address() {
  const { data, error } = useApi<{ address: string }>("/api/settings/address");
  const [typed, setTyped] = useState<string>();
  const [kept, setKept] = useState<string>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const old = kept ?? data?.address, value = typed ?? old, dirty = value !== old;
  const save = () => act.run(async () => { const a = (await api<{ address: string }>("PUT", "/api/settings/address", { address: value })).address; setKept(a); setTyped(a); setSaved(true); });
  useUnsaved(dirty, save);
  return (
    <section>
      <h2>Links in Notifications</h2>
      {error && <Problem>{error}</Problem>}
      {value !== undefined && <form className="narrow" noValidate onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <Input label="Cachearr's address" value={value} onChange={setTyped} error={act.fields.address} help={<>What people type to open Cachearr, such as https://cachearr.example.com. Leave it empty for messages without links.{!value && <> This page is open at {location.origin}.</>}</>} />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>}
    </section>
  );
}
