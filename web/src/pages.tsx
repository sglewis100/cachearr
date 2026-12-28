import { useState } from "react";
import { api, message, useApi, type LibrarySettings, type Integration, type Status, type User } from "./api";
import { skins, type Appearance, type Colors, type Mode } from "./skins";
import { TwoFactor } from "./twofactor";
import { MyNotices } from "./notices";
import { usePending } from "./requests";
import { can, date, SetupNote } from "./movies";
import { code, type Listed } from "./shows";
import { Paused, type Files } from "./health";
import { SaveLine, useUnsaved } from "./unsaved";
import { HealthNote, Input, Logo, Problem, StatusMark, useAction } from "./ui";

export function Entry({ setup, onDone }: { setup: boolean; onDone: (u: User) => void }) {
  const [who, setWho] = useState({ username: "", password: "" });
  const [mismatch, setMismatch] = useState("");
  const [needsCode, setNeedsCode] = useState(false);
  const act = useAction();
  const send = async (body: { username: string; password: string; code?: string }) => {
    const r = await api<User & { needsCode?: boolean }>("POST", setup ? "/api/setup" : "/api/session", body);
    if (r.needsCode) { setWho(body); setNeedsCode(true); } else onDone(r);
  };
  if (needsCode)
    return (
      <main className="entry">
        <Logo />
        <h1>Enter your code</h1>
        <p>Open your authenticator app and enter the 6-digit code for Cachearr. If you've lost the app, use a recovery key.</p>
        <form key="code" onSubmit={act.submit(async (d) => { const code = String(d.get("code")).trim(); if (code) await send({ ...who, code }); })}>
          <Input label="Code or recovery key" name="code" autoComplete="one-time-code" error={act.fields.code} autoFocus />
          {act.error && <Problem>{act.error}</Problem>}
          <button type="submit" className="primary" disabled={act.busy}>Sign in</button>
          <button type="button" onClick={() => { setNeedsCode(false); setWho({ ...who, password: "" }); }}>Back</button>
        </form>
      </main>
    );
  return (
    <main className="entry">
      <Logo />
      <h1>{setup ? "Welcome to Cachearr" : "Sign in to Cachearr"}</h1>
      {setup && <p>Create the first admin account. You can add other people later.</p>}
      <form key="sign-in" onSubmit={act.submit(async (d) => {
        const username = String(d.get("username")), password = String(d.get("password"));
        setMismatch("");
        if (setup && password !== d.get("password-again")) return setMismatch("The passwords don't match.");
        await send({ username, password });
      })}>
        <Input label="Username" name="username" start={who.username} autoComplete="username" error={act.fields.username} autoFocus />
        <Input label="Password" name="password" type="password" autoComplete={setup ? "new-password" : "current-password"} error={act.fields.password} help={setup ? "At least 10 characters." : undefined} />
        {setup && <Input label="Password again" name="password-again" type="password" autoComplete="new-password" error={mismatch} />}
        {act.error && <Problem>{act.error}</Problem>}
        <button type="submit" className="primary" disabled={act.busy}>{setup ? "Create account" : "Sign in"}</button>
      </form>
    </main>
  );
}

export function Home({ me, go }: { me: User; go: (p: string) => void }) {
  const movies = useApi<{ status: string }[]>("/api/movies", "movies");
  const shows = useApi<Listed[]>("/api/shows", "shows");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations");
  const sum = (f: (s: Listed) => number) => shows.data?.reduce((n, s) => n + f(s), 0) ?? 0;
  const coming = shows.data?.flatMap((s) => (s.next ? [{ ...s.next, id: s.id, show: s.info.title }] : [])).sort((a, b) => a.airAt - b.airAt).slice(0, 8) ?? [];
  const n = (s: string[]) => movies.data?.filter((m) => s.includes(m.status)).length ?? 0;
  const admin = can(me, "integrations.manage"), pending = usePending(me);
  return (
    <>
      <header className="head"><div><h1>Home</h1></div></header>
      {admin && set.data?.missing && <SetupNote me={me} missing={set.data.missing} go={go} />}
      {can(me, "library.manage") && <FileAlert me={me} go={go} />}
      {pending > 0 && <section className="setup"><h2>{pending === 1 ? "1 request is waiting" : `${pending} requests are waiting`}</h2><button onClick={() => go("/requests")}>Open requests</button></section>}
      {movies.error && <Problem>{movies.error}</Problem>}
      {movies.data && (movies.data.length > 0 || !admin) && (
        <section>
          <h2>Movies</h2>
          {movies.data.length ? <ul className="rows"><li>Ready to watch<strong>{n(["available"])}</strong></li><li>Being looked for<strong>{n(["wanted", "working"])}</strong></li><li>Not released yet<strong>{n(["waiting"])}</strong></li></ul> : <p className="muted">Movies will appear here once they've been added.</p>}
          <button onClick={() => go("/movies")}>Open movies</button>
        </section>
      )}
      {shows.error && <Problem>{shows.error}</Problem>}
      {!!shows.data?.length && (
        <section>
          <h2>TV Shows</h2>
          <ul className="rows"><li>Episodes ready to watch<strong>{sum((s) => s.ready)}</strong></li><li>Episodes being looked for<strong>{sum((s) => s.missing)}</strong></li></ul>
          <button onClick={() => go("/shows")}>Open TV Shows</button>
        </section>
      )}
      {coming.length > 0 && (
        <section>
          <h2>Coming up</h2>
          <ul className="rows">{coming.map((e) => <li key={e.id}><span><a href={`/shows/${e.id}`} onClick={(x) => { if (x.metaKey || x.ctrlKey || x.shiftKey) return; x.preventDefault(); go(`/shows/${e.id}`); }}>{e.show}</a> {code(e)}</span><time className="muted">{date(e.aired)}</time></li>)}</ul>
        </section>
      )}
      {admin && <ServiceSummary go={go} />}
    </>
  );
}

// Quiet unless something needs attention.
function FileAlert({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, reload } = useApi<Files>("/api/files", "health");
  if (!data) return null;
  const bad = data.problems.filter((p) => p.state !== "suspect").length;
  if (data.paused) return <Paused files={data} me={me} reload={reload} />;
  return bad ? <section className="setup"><h2>{bad === 1 ? "1 broken file" : `${bad} broken files`}</h2><p>{data.settings.repair ? "Cachearr is looking for replacements." : "Automatic replacement is off."}</p><button onClick={() => go("/files")}>Open File Health</button></section> : null;
}

function ServiceSummary({ go }: { go: (p: string) => void }) {
  const { data, error } = useApi<Integration[]>("/api/integrations", "integrations");
  if (error) return <Problem>{error}</Problem>;
  if (!data) return null;
  if (!data.length) return <div className="empty"><h2>Connect a debrid service to begin</h2><p>Cachearr finds and links media that's already cached there.</p><button className="primary" onClick={() => go("/services")}>Set up services</button></div>;
  const active = data.filter((i) => i.enabled);
  const trouble = active.filter((i) => i.health.state === "warning" || i.health.state === "error");
  return (
    <>
      {trouble.length > 0 && <section><h2>Needs attention</h2>{trouble.map((i) => <div className="attention" key={i.id}><h3>{i.name}</h3><HealthNote health={i.health} /></div>)}</section>}
      <section>
        <h2>Service health</h2>
        <ul className="rows">{data.map((i) => <li key={i.id}><strong>{i.name}</strong><StatusMark state={i.health.state} off={!i.enabled} /></li>)}</ul>
        <button onClick={() => go("/services")}>Manage services</button>
      </section>
    </>
  );
}

// A small drawing of the app in the skin's own colors.
function Swatch({ c }: { c: Colors }) {
  return (
    <svg viewBox="0 0 120 60" aria-hidden="true">
      <rect width="120" height="60" fill={c.bg} /><rect x="8" y="8" width="104" height="44" rx="4" fill={c.surface} stroke={c.line} />
      <rect x="16" y="16" width="44" height="6" rx="3" fill={c.text} /><rect x="16" y="28" width="60" height="4" rx="2" fill={c.muted} />
      <rect x="16" y="38" width="26" height="8" rx="3" fill={c.accent} /><circle cx="100" cy="19" r="4" fill={c.good} />
    </svg>
  );
}

function AppearancePicker({ legend, value, onChange, fallback }: { legend: string; value: Appearance; onChange: (a: Appearance) => void; fallback?: Appearance }) {
  const modes: [string, string][] = [["auto", "Auto"], ["day", "Day"], ["night", "Night"]];
  const shown = { mode: value.mode || fallback?.mode || "auto", skin: value.skin || fallback?.skin || "standby" };
  const group = legend.replace(/\W/g, "");
  return (
    <fieldset>
      <legend>{legend}</legend>
      <div className="segments">{modes.map(([m, label]) => <label key={m}><input type="radio" name={group + "m"} checked={shown.mode === m} onChange={() => onChange({ ...shown, mode: m as Mode })} /><span>{label}</span></label>)}</div>
      <div className="skins">{skins.map((s) => (
        <label key={s.id}><input type="radio" name={group + "s"} checked={shown.skin === s.id} onChange={() => onChange({ ...shown, skin: s.id })} />
          <span className="swatches"><Swatch c={s.day} /><Swatch c={s.night} /></span><span>{s.name}</span></label>
      ))}</div>
    </fieldset>
  );
}

export function Personal({ me, status, onMe, onStatus }: { me: User; status: Status; onMe: (u: User) => void; onStatus: (s: Status) => void }) {
  const [error, setError] = useState("");
  const [changed, setChanged] = useState(0);
  const act = useAction();
  const [name, setName] = useState(me.name);
  const [email, setEmail] = useState(me.email);
  const [kept, setKept] = useState(false);
  const about = useAction();
  const dirty = name !== me.name || email !== me.email;
  const save = () => about.run(async () => { const u = await api<User>("PUT", "/api/me/details", { name, email }); onMe(u); setName(u.name); setEmail(u.email); setKept(true); });
  useUnsaved(dirty, save);
  const mine: Appearance = { mode: me.mode, skin: me.skin };
  const pick = async (a: Appearance) => {
    const before = me;
    onMe({ ...me, ...a }); // show it at once, and go back if saving fails
    setError("");
    try { await api("PUT", "/api/me/appearance", a); } catch (e) { onMe(before); setError(message(e)); }
  };
  const pickDefault = async (a: Appearance) => {
    setError("");
    try { onStatus({ ...status, appearance: await api("PUT", "/api/settings/appearance", a) }); } catch (e) { setError(message(e)); }
  };
  return (
    <>
      <header className="head"><div><h1>Profile</h1></div></header>
      {error && <Problem>{error}</Problem>}
      <section>
        <h2>About you</h2>
        <form className="narrow" noValidate onSubmit={(e) => { e.preventDefault(); void save(); }}>
          <Input label="Name" value={name} onChange={setName} autoComplete="name" error={about.fields.name} help={`Optional. Shown with your username, ${me.username}, in the activity log.`} />
          <Input label="Email address" type="email" value={email} onChange={setEmail} autoComplete="email" error={about.fields.email} help="Optional. For the notifications below. Only you and admins can see it." />
          {about.error && <Problem>{about.error}</Problem>}
          <SaveLine dirty={dirty} saved={kept} busy={about.busy} />
        </form>
      </section>
      <section>
        <h2>Appearance</h2>
        <p className="muted">Auto follows your device.</p>
        <AppearancePicker legend="Your appearance" value={mine} onChange={pick} fallback={status.appearance} />
        {(me.mode || me.skin) && <button onClick={() => pick({ mode: "", skin: "" })}>Use the default</button>}
      </section>
      {me.permissions?.includes("system.manage") && <section><h2>Default for everyone</h2><p className="muted">Used on the sign-in page, and for people who haven't chosen their own.</p><AppearancePicker legend="Default appearance" value={status.appearance} onChange={pickDefault} /></section>}
      <MyNotices me={me} />
      <TwoFactor me={me} onMe={onMe} />
      <section>
        <h2>Password</h2>
        <form key={changed} className="narrow" onSubmit={act.submit(async (d) => { await api("PUT", "/api/me/password", { current: d.get("current-password"), password: d.get("new-password") }); setChanged(changed + 1); })}>
          <Input label="Current password" name="current-password" type="password" autoComplete="current-password" error={act.fields.current} />
          <Input label="New password" name="new-password" type="password" autoComplete="new-password" error={act.fields.password} help="At least 10 characters. Your other devices will be signed out." />
          {act.error && <Problem>{act.error}</Problem>}
          <button type="submit" disabled={act.busy}>Change password</button>
          <p role="status">{changed > 0 && !act.busy && !act.error && !Object.keys(act.fields).length && "Password changed."}</p>
        </form>
      </section>
    </>
  );
}

