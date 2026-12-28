import { useEffect, useState } from "react";
import { api, useApi, type User } from "./api";
import { same, SaveLine, useUnsaved } from "./unsaved";
import { Check, Dialog, Input, Problem, useAction } from "./ui";

export type NoticeKind = { id: string; label: string; group: string };
export type NoticeOptions = { events: string[]; quiet: boolean; from: string; to: string; digest: boolean; at: string };
export type Channels = { kinds: NoticeKind[]; channels: { id: string; options: NoticeOptions; shared: boolean; sentAt: number; trouble: string; waiting: number }[]; zone: string };
type Mine = { kinds: NoticeKind[]; options: NoticeOptions; available: boolean; zone: string };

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
  const groups = [...new Set(kinds.map((k) => k.group))];
  return (
    <form noValidate className={onClose ? undefined : "narrow"} onSubmit={(e) => { e.preventDefault(); void save(); }}>
      {groups.map((g) => (
        <fieldset key={g}><legend>{g}</legend>{kinds.filter((k) => k.group === g).map((k) => (
          <Check key={k.id} label={k.label} checked={o.events.includes(k.id)} onChange={(on) => set({ events: on ? [...o.events, k.id] : o.events.filter((e) => e !== k.id) })} />
        ))}</fieldset>
      ))}
      <fieldset><legend>When</legend>
        <Check label="Send everything once a day" checked={o.digest} onChange={(digest) => set({ digest })} />
        {o.digest ? <Input label="At" type="time" value={o.at} onChange={(at) => set({ at })} error={act.fields.at} /> : <>
          <Check label="Send nothing during quiet hours" checked={o.quiet} onChange={(quiet) => set({ quiet })} />
          {o.quiet && <div className="times"><Input label="From" type="time" value={o.from} onChange={(from) => set({ from })} error={act.fields.from} /><Input label="Until" type="time" value={o.to} onChange={(to) => set({ to })} error={act.fields.to} /></div>}
        </>}
        <p className="help">{o.digest || o.quiet ? `Times are in the server's time zone, ${zone}. ` : ""}{o.digest ? "" : "Things that happen within two minutes of each other arrive as one message."}</p>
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
export function TestButton({ path, plain }: { path: string; plain?: boolean }) {
  const act = useAction();
  const [sent, setSent] = useState(false);
  return (
    <div className="search-line">
      <button type="button" className={plain ? undefined : "primary"} disabled={act.busy} onClick={() => { setSent(false); void act.run(async () => { await api("POST", path); setSent(true); }); }}>{act.busy ? "Sending…" : "Send a test"}</button>
      <div role="status">{act.busy ? <p><span className="spinner" aria-hidden="true" />Sending a test.</p> : act.error ? <p className="problem">{act.error}</p> : sent && <p className="status ok">Sent. Check that it arrived.</p>}</div>
    </div>
  );
}

export function MyNotices({ me }: { me: User }) {
  const { data, error, reload } = useApi<Mine>("/api/me/notifications");
  useEffect(() => { void reload(); }, [me.email]);
  return (
    <section>
      <h2>Email Notifications</h2>
      {error && <Problem>{error}</Problem>}
      {data && (!data.available ? <p className="muted">{me.permissions?.includes("integrations.manage") ? "Connect an email service under Services to use these." : "Email isn't set up on this server yet. An admin can connect it."}</p>
        : !me.email ? <p className="muted">Save your email address above to get these.</p>
        : <><p className="muted">Sent to {me.email}.</p><TestButton plain path="/api/me/notifications/test" /><NoticeForm kinds={data.kinds} options={data.options} zone={data.zone} onSave={(o) => api("PUT", "/api/me/notifications", o)} /></>)}
    </section>
  );
}
