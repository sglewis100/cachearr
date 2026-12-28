import { useEffect, useState } from "react";
import { api, useApi, type Field, type User } from "./api";
import { same, SaveLine, useUnsaved } from "./unsaved";
import { AdapterField, Check, Confirm, Dialog, Input, moment, Problem, useAction } from "./ui";

export type NoticeKind = { id: string; label: string; group: string };
export type NoticeOptions = { events: string[]; quiet: boolean; from: string; to: string; digest: boolean; at: string };
export type Channels = { kinds: NoticeKind[]; channels: { id: string; options: NoticeOptions; shared: boolean; sentAt: number; trouble: string; waiting: number; nextAt: number }[]; zone: string };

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

// Which events to send, and when.
function NoticeForm({ kinds, options, zone, onSave, onClose }: { kinds: NoticeKind[]; options: NoticeOptions; zone: string; onSave: (o: NoticeOptions) => Promise<unknown>; onClose?: () => void }) {
  const [o, setO] = useState(options);
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const [kept, setKept] = useState(options);
  const set = (x: Partial<NoticeOptions>) => setO({ ...o, ...x });
  const plain = (x: NoticeOptions) => ({ ...x, events: [...x.events].sort() });
  const dirty = !same(plain(o), plain(kept));
  const save = () => act.run(async () => { await onSave(o); setKept(o); setSaved(true); });
  useUnsaved(dirty && !onClose, save);
  return (
    <form noValidate className={onClose ? undefined : "narrow"} onSubmit={(e) => { e.preventDefault(); void save(); }}>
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
      {onClose ? <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>Save</button><button type="button" onClick={onClose}>Cancel</button></div> : <SaveLine dirty={dirty} saved={saved} busy={act.busy} />}
    </form>
  );
}

export function ChannelDialog({ id, name, page, onClose, onSaved }: { id: string; name: string; page: Channels; onClose: () => void; onSaved: () => void }) {
  return (
    <Dialog title={`What ${name} sends`} onClose={onClose}>
      <NoticeForm kinds={page.kinds} zone={page.zone} options={page.channels.find((c) => c.id === id)!.options} onClose={onClose} onSave={async (o) => { await api("PUT", `/api/notifications/${id}`, o); onSaved(); }} />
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

type Way = { type: string; name: string; settings: Record<string, string>; secretsSet: string[]; enabled: boolean; trouble: string; sentAt: number; waiting: number; nextAt: number };
type Offer = { type: string; name: string; fields: Field[] };
type Mine = { kinds: NoticeKind[]; options: NoticeOptions; available: boolean; zone: string; email: Way; ways: Way[]; offers: Offer[] };

// Adds one of a person's own services, or changes it.
function WayDialog({ offer, saved, onClose, onSaved }: { offer: Offer; saved?: Way; onClose: () => void; onSaved: () => void }) {
  const [values, setValues] = useState<Record<string, string>>(saved?.settings ?? {});
  const act = useAction();
  const kept = (k: string) => !!saved?.secretsSet.includes(k);
  // An untouched or emptied secret means "keep the saved one".
  const sent = () => Object.fromEntries(Object.entries(values).filter(([k, v]) => !(v === "" && kept(k))));
  return (
    <Dialog title={saved ? `Edit ${offer.name}` : `Add ${offer.name}`} onClose={onClose}>
      <form noValidate onSubmit={act.submit(async () => { await api("PUT", `/api/me/notifications/${offer.type}`, { values: sent() }); onSaved(); })}>
        {offer.fields.map((f) => <AdapterField key={f.key} field={f} value={values[f.key] === "" && kept(f.key) ? undefined : values[f.key]} saved={kept(f.key)} error={act.fields[f.key]} onChange={(v) => setValues({ ...values, [f.key]: v })} />)}
        <div role="status">{act.busy && <p><span className="spinner" aria-hidden="true" />Checking it with {offer.name}.</p>}</div>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>Save</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

// One way to get notifications, with its switch, how the last one went, and a test.
function WayRow({ way, about, offer, reload, onEdit, onRemove }: { way: Way; about?: string; offer?: Offer; reload: () => Promise<void>; onEdit?: () => void; onRemove?: () => void }) {
  const act = useAction();
  const path = `/api/me/notifications/${way.type}`;
  return (
    <li>
      <div className="way">
        <Check label={way.name} checked={way.enabled} onChange={(enabled) => act.run(async () => { await api("PUT", path, { enabled }); await reload(); })} />
        <div className="muted">
          {about && <p>{about}</p>}
          {!way.enabled ? <p>Off.</p> : way.trouble ? <p className="problem">The last message didn't arrive: {way.trouble}</p> : way.sentAt > 0 && <p>Last sent {moment(way.sentAt)}.</p>}
          {way.enabled && way.waiting > 0 && <p>{way.waiting} waiting, to be sent {moment(way.nextAt)}.</p>}
        </div>
        {act.error && <Problem>{act.error}</Problem>}
      </div>
      <div className="way-actions">
        {way.enabled && <TestButton plain path={path + "/test"} onDone={reload} />}
        {(onEdit && offer || onRemove) && <div className="buttons">{onEdit && offer && <button aria-label={`Edit ${way.name}`} onClick={onEdit}>Edit</button>}{onRemove && <button aria-label={`Remove ${way.name}`} onClick={onRemove}>Remove</button>}</div>}
      </div>
    </li>
  );
}

export function MyNotices({ me }: { me: User }) {
  const { data, error, reload } = useApi<Mine>("/api/me/notifications", "notices");
  const [open, setOpen] = useState<{ offer: Offer; saved?: Way }>();
  const [removing, setRemoving] = useState<Way>();
  useEffect(() => { void reload(); }, [me.email]);
  const more = data?.offers.filter((o) => !data.ways.some((w) => w.type === o.type)) ?? [];
  const mail = !!data?.available && !!me.email;
  const some = !!data && (mail && data.email.enabled || data.ways.some((w) => w.enabled));
  return (
    <section>
      <h2>Sent to You</h2>
      {error && <Problem>{error}</Problem>}
      {data && <>
        <p className="muted">News for you alone, such as when something you asked for is ready. Everything you turn on here gets the same messages.</p>
        {(mail || data.ways.length > 0) && <ul className="rows ways">
          {mail && <WayRow way={data.email} about={`Sent to ${me.email}.`} reload={reload} />}
          {data.ways.map((w) => { const offer = data.offers.find((o) => o.type === w.type); return <WayRow key={w.type} way={w} offer={offer} reload={reload} onEdit={() => offer && setOpen({ offer, saved: w })} onRemove={() => setRemoving(w)} />; })}
        </ul>}
        {!mail && <p className="muted">{data.available ? "To get these by email, save your email address above." : me.permissions?.includes("integrations.manage") ? "To get these by email, connect an email service under Services." : "Email isn't set up on this server yet. An admin can connect it."}</p>}
        {more.length > 0 && <div className="buttons" role="group" aria-label="Add a service">{more.map((o) => <button key={o.type} aria-haspopup="dialog" onClick={() => setOpen({ offer: o })}>Add {o.name}</button>)}</div>}
        {some && <NoticeForm kinds={data.kinds} options={data.options} zone={data.zone} onSave={(o) => api("PUT", "/api/me/notifications", o)} />}
      </>}
      {open && <WayDialog {...open} onClose={() => setOpen(undefined)} onSaved={() => { setOpen(undefined); void reload(); }} />}
      {removing && <Confirm title={`Remove ${removing.name}?`} text={`You'll no longer get notifications through ${removing.name}, and Cachearr forgets its key.`} action="Remove" onClose={() => setRemoving(undefined)} onConfirm={async () => { await api("DELETE", `/api/me/notifications/${removing.type}`); await reload(); }} />}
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
