import { Keys } from "./keys";
import { Fragment, useEffect, useState, type ReactNode } from "react";
import { api, message, useApi, type LibrarySettings, type HomeBlock, type Integration, type Status, type User } from "./api";
import { MySkins } from "./skineditor";
import { skins, type Appearance, type Colors, type Custom, type Mode } from "./skins";
import { TwoFactor } from "./twofactor";
import { MyNotices, MyPage } from "./notices";
import { Restore, SetupCode } from "./appbackups";
import { usePending } from "./requests";
import { can, date, gb, SetupNote } from "./movies";
import { code, episodePath, type Listed } from "./shows";
import { Paused, type Files } from "./health";
import { Unfinished } from "./wizard";
import { Lines, type Day } from "./lines";
import { quality, scores } from "./filter";
import { SaveLine, useUnsaved } from "./unsaved";
import { follow, HealthNote, Input, Logo, Problem, StatusMark, useAction } from "./ui";

export function Entry({ setup, onDone }: { setup: boolean; onDone: (u: User) => void }) {
  const [who, setWho] = useState({ username: "", password: "" });
  const [mismatch, setMismatch] = useState("");
  const [needsCode, setNeedsCode] = useState(false), [restoring, setRestoring] = useState(false);
  const act = useAction();
  const send = async (body: { username: string; password: string; code?: string }, setupCode = "") => {
    const r = await api<User & { needsCode?: boolean }>("POST", setup ? "/api/setup" : "/api/session", body, undefined, setup ? { "X-Setup-Code": setupCode } : undefined);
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
        await send({ username, password }, String(d.get("setup-code") ?? "").replace(/[^\x21-\x7e]/g, ""));
      })}>
        {setup && <SetupCode name="setup-code" error={act.fields.setupCode} autoFocus />}
        <Input label="Username" name="username" most={setup ? 50 : 64} start={who.username} autoComplete="username" error={act.fields.username} autoFocus={!setup} />
        <Input label="Password" name="password" type="password" autoComplete={setup ? "new-password" : "current-password"} error={act.fields.password} help={setup ? "At least 10 characters." : undefined} />
        {setup && <Input label="Password again" name="password-again" type="password" autoComplete="new-password" error={mismatch} />}
        {act.error && !act.fields.setupCode && <Problem>{act.error}</Problem>}
        <button type="submit" className="primary" disabled={act.busy}>{setup ? "Create account" : "Sign in"}</button>
        {setup && <button type="button" aria-haspopup="dialog" onClick={() => setRestoring(true)}>Restore a backup instead</button>}
      </form>
      {restoring && <Restore fresh upload="/api/setup/upload" send="/api/setup/restore" onClose={() => setRestoring(false)} />}
    </main>
  );
}

type InFile = { service: string; resolution: number; score: number; count: number };

// A count that opens the list of what it counts.
const Count = ({ to, go, label, n }: { to: string; go: (p: string) => void; label: string; n: number }) =>
  <li><a href={to} onClick={follow(to, go)}>{label}<strong>{n.toLocaleString()}</strong></a></li>;

// Bars with their names and numbers beside them. Each opens the list of what it counts.
function Bars({ title, list, go }: { title: string; list: { label: string; n: number; to: string }[]; go: (p: string) => void }) {
  const some = list.filter((x) => x.n > 0), all = some.reduce((n, x) => n + x.n, 0), most = Math.max(...some.map((x) => x.n));
  if (!some.length) return null;
  return (
    <figure className="bars">
      <figcaption>{title}</figcaption>
      <ul>{some.map((x) => <li key={x.label}><a href={x.to} title={`${x.n.toLocaleString()} of ${all.toLocaleString()} (${Math.round((x.n / all) * 100)}%)`} onClick={follow(x.to, go)}>
        <span>{x.label}</span><span className="track" aria-hidden="true"><span style={{ width: `${(x.n / most) * 100}%` }} /></span><strong>{x.n.toLocaleString()}</strong></a></li>)}</ul>
    </figure>
  );
}

const count = (n: number) => n.toLocaleString();
const size = (n: number) => (n ? gb(n) : "0 GB");

function Charts({ page, files, days, go }: { page: string; files: InFile[]; days?: Day[]; go: (p: string) => void }) {
  const kind = page === "/movies" ? "movies" : "shows";
  const gaps = days?.at(-1)?.missing[kind]; // one line for each number of backups a file can be short of
  const sum = (f: (x: InFile) => boolean) => files.reduce((n, x) => n + (f(x) ? x.count : 0), 0);
  const bar = (key: string, value: string, label: string, f: (x: InFile) => boolean) => ({ label, n: sum(f), to: `${page}?${new URLSearchParams({ [key]: value })}` });
  const inBand = (k: string) => (x: InFile) => x.score >= scores[k]![0] && x.score < scores[k]![1];
  return (
    <div className="charts">
      <Bars title="Video quality" go={go} list={[["4k", "4K"], ["1080p", "1080p"], ["lower", "Below 1080p"]].map(([v, l]) => bar("quality", v!, l!, (x) => quality(x.resolution) === v))} />
      <Bars title="File score" go={go} list={[["high", "80 or more"], ["middle", "60 to 79"], ["low", "Below 60"]].map(([v, l]) => bar("score", v!, l!, inBand(v!)))} />
      <Bars title="Debrid service" go={go} list={[...new Set(files.map((x) => x.service))].sort().map((v) => bar("service", v, v, (x) => x.service === v))} />
      {days && <>
        <Lines title={kind === "movies" ? "Movies added" : "Episodes added"} days={days} say={count} lines={[{ value: (d) => d[kind].added }]} />
        <Lines title="Fixes and redownloads" days={days} say={count} lines={[{ value: (d) => d[kind].replaced }]} />
        <Lines title="GB downloaded" days={days} say={size} lines={[{ name: "In use", value: (d) => d[kind].bytes }, { name: "Backups", value: (d) => d[kind].backups }]} />
        {gaps && gaps.length > 0 && <Lines title="Backups missing" running days={days} say={count} lines={gaps.map((_, n) => ({ name: gaps.length > 1 ? `${n + 1} missing` : undefined, value: (d) => d.missing[kind]?.[n] }))} />}
      </>}
    </div>
  );
}

export function Home({ me, go }: { me: User; go: (p: string) => void }) {
  const movies = useApi<{ status: string; file: (Omit<InFile, "count"> & { better: boolean }) | null }[]>("/api/movies", "movies");
  const shows = useApi<Listed[]>("/api/shows", "shows");
  const week = useApi<Day[]>("/api/library/week", "movies shows");
  const set = useApi<LibrarySettings>("/api/settings/library", "integrations");
  const sum = (f: (s: Listed) => number) => shows.data?.reduce((n, s) => n + f(s), 0) ?? 0;
  const coming = shows.data?.flatMap((s) => (s.next ? [{ ...s.next, id: s.id, show: s.info.title }] : [])).sort((a, b) => a.airAt - b.airAt).slice(0, 8) ?? [];
  const n = (s: string[]) => movies.data?.filter((m) => s.includes(m.status)).length ?? 0;
  const admin = can(me, "integrations.manage"), pending = usePending(me);
  const layout = useApi<HomeBlock[]>("/api/settings/home");
  const services = useApi<Integration[]>(admin ? "/api/integrations" : "", "integrations");
  const some = !!movies.data && (movies.data.length > 0 || !admin);
  const parts: Record<string, ReactNode> = {
    playing: can(me, "library.manage") && <NowPlaying go={go} />,
    coming: shows.data && (
      <section>
        <h2>Coming Up</h2>
        {coming.length ? <ul className="rows">{coming.map((e) => <li key={e.id}><span><a href={episodePath(e.id, code(e))} onClick={follow(episodePath(e.id, code(e)), go)}>{e.show}</a> {code(e)}</span><time className="muted">{date(e.aired)}</time></li>)}</ul>
          : <p className="muted">No new episodes are scheduled.</p>}
      </section>
    ),
    services: !!services.data?.length && (
      <section>
        <h2>Service Health</h2>
        <ul className="rows two">{services.data.map((i) => <li key={i.id}><strong>{i.name}</strong><StatusMark state={i.health.state} off={!i.enabled} /></li>)}</ul>
        <button onClick={() => go("/settings/services")}>Manage services</button>
      </section>
    ),
    library: (some || !!shows.data?.length) && (
      <section>
        <h2>Library Statistics</h2>
        <div className="library">
          {some && (
            <section>
              <h3><a className="quiet" href="/movies" onClick={follow("/movies", go)}>Movies</a></h3>
              {movies.data!.length ? <>
                <ul className="rows counts">
                  <Count {...{ go }} to="/movies?status=ready" label="Ready to watch" n={n(["available"])} />
                  <Count {...{ go }} to="/movies?status=missing" label="Being looked for" n={n(["wanted", "working"])} />
                  <Count {...{ go }} to="/movies?status=unreleased" label="Not released yet" n={n(["waiting"])} />
                  <Count {...{ go }} to="/movies?status=better" label="Could use an upgrade" n={movies.data!.filter((m) => m.file?.better).length} />
                </ul>
                <Charts page="/movies" go={go} days={week.data} files={movies.data!.flatMap((m) => (m.file ? [{ ...m.file, count: 1 }] : []))} />
              </> : <p className="muted">Movies will appear here once they've been added.</p>}
            </section>
          )}
          {!!shows.data?.length && (
            <section>
              <h3><a className="quiet" href="/shows" onClick={follow("/shows", go)}>TV Shows</a></h3>
              <ul className="rows counts">
                <Count {...{ go }} to="/shows?status=ready" label="Episodes ready to watch" n={sum((s) => s.ready)} />
                <Count {...{ go }} to="/shows?status=missing" label="Episodes being looked for" n={sum((s) => s.missing)} />
                <Count {...{ go }} to="/shows?status=unreleased" label="Episodes not released yet" n={sum((s) => s.unaired)} />
                <Count {...{ go }} to="/shows?status=better" label="Episodes that could use an upgrade" n={sum((s) => s.better)} />
              </ul>
              <Charts page="/shows" go={go} days={week.data} files={shows.data.flatMap((s) => s.files)} />
            </section>
          )}
        </div>
      </section>
    ),
  };
  return (
    <>
      <header className="head"><div><h1>Home</h1></div></header>
      {can(me, "system.manage") && <Unfinished go={go} />}
      {admin && set.data?.missing && <SetupNote me={me} missing={set.data.missing} go={go} />}
      {can(me, "library.manage") && <FileAlert me={me} go={go} />}
      {pending > 0 && <section className="setup"><h2>{pending === 1 ? "1 request is waiting" : `${pending} requests are waiting`}</h2><button onClick={() => go("/requests")}>Open requests</button></section>}
      {[movies, shows, services, layout].map((x, k) => x.error && <Problem key={k}>{x.error}</Problem>)}
      {services.data && <Attention services={services.data} go={go} />}
      {layout.data?.filter((b) => b.on).map((b) => <Fragment key={b.id}>{parts[b.id]}</Fragment>)}
    </>
  );
}

type Playing = { server: string; trouble?: string; items: { title: string; episode: boolean; season: number; number: number; movie?: string; show?: string }[] };

function NowPlaying({ go }: { go: (p: string) => void }) {
  const { data, error, reload } = useApi<Playing[]>("/api/playing", "integrations");
  useEffect(() => {
    const t = setInterval(() => { if (!document.hidden) void reload(); }, 5_000);
    return () => clearInterval(t);
  }, [reload]);
  const some = data?.some((s) => s.trouble || s.items.length);
  return (
    <section>
      <h2>Now Playing</h2>
      {error && <Problem>{error}</Problem>}
      {data && !some && <p className="muted">{data.length ? "Nothing is currently playing." : "Connect a media server under Services to see what's playing."}</p>}
      {data && some && <ul className="rows two">
        {data.flatMap((s) => s.items.map((x, n) => {
          const to = x.movie ? `/movies/${x.movie}` : x.show ? episodePath(x.show, x.episode ? code(x) : "") : "", title = x.title || "A title it didn't name";
          return <li key={s.server + n}><span>{to ? <a href={to} onClick={follow(to, go)}>{title}</a> : title}{x.episode && ` ${code(x)}`}{!to && <span className="muted"> (not in Cachearr)</span>}</span><span className="muted">On {s.server}</span></li>;
        }))}
        {data.map((s) => s.trouble && <li key={s.server}><span className="muted">{s.trouble}</span></li>)}
      </ul>}
    </section>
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

// Always at the top of Home, whatever is turned off there.
function Attention({ services, go }: { services: Integration[]; go: (p: string) => void }) {
  if (!services.length) return <div className="empty"><h2>Connect a debrid service to begin</h2><p>Cachearr finds and links media that's already cached there.</p><button className="primary" onClick={() => go("/settings/services")}>Set up services</button></div>;
  const trouble = services.filter((i) => i.enabled && (i.health.state === "warning" || i.health.state === "error"));
  return trouble.length ? <section><h2>Needs Attention</h2>{trouble.map((i) => <div className="attention" key={i.id}><h3>{i.name}</h3><HealthNote health={i.health} /></div>)}</section> : null;
}

// A small drawing of the app in the skin's own colors.
export function Swatch({ c }: { c: Colors }) {
  return (
    <svg viewBox="0 0 120 60" aria-hidden="true">
      <rect width="120" height="60" fill={c.bg} /><rect x="8" y="8" width="104" height="44" rx="4" fill={c.surface} stroke={c.line} />
      <rect x="16" y="16" width="44" height="6" rx="3" fill={c.text} /><rect x="16" y="28" width="60" height="4" rx="2" fill={c.muted} />
      <rect x="16" y="38" width="26" height="8" rx="3" fill={c.accent} /><circle cx="100" cy="19" r="4" fill={c.good} />
    </svg>
  );
}

export function AppearancePicker({ legend, value, onChange, fallback }: { legend: string; value: Appearance; onChange: (a: Appearance) => void; fallback?: Appearance }) {
  const modes: [string, string][] = [["auto", "Auto"], ["day", "Day"], ["night", "Night"]];
  const shown = { mode: value.mode || fallback?.mode || "auto", skin: value.skin || fallback?.skin || "standby" };
  const { data: made } = useApi<Custom[]>("/api/skins", "skins");
  const list = [...skins, ...(made ?? []).filter((s) => fallback || s.shared)]; // the default has to be there for everyone
  const group = legend.replace(/\W/g, "");
  return (
    <fieldset>
      <legend>{legend}</legend>
      <div className="segments">{modes.map(([m, label]) => <label key={m}><input type="radio" name={group + "m"} checked={shown.mode === m} onChange={() => onChange({ ...shown, mode: m as Mode })} /><span>{label}</span></label>)}</div>
      <div className="skins">{list.map((s) => (
        <label key={s.id}><input type="radio" name={group + "s"} checked={shown.skin === s.id} onChange={() => onChange({ ...shown, skin: s.id })} />
          <span className="swatches"><Swatch c={s.day} /><Swatch c={s.night} /></span><span>{s.name}</span></label>
      ))}</div>
    </fieldset>
  );
}

export function Personal({ me, status, onMe, go }: { me: User; status: Status; onMe: (u: User) => void; go: (p: string) => void }) {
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
  return (
    <>
      <header className="head"><div><h1>My Profile</h1></div></header>
      {error && <Problem>{error}</Problem>}
      <section>
        <h2>About You</h2>
        <form className="narrow" noValidate onSubmit={(e) => { e.preventDefault(); void save(); }}>
          <Input label="Name" value={name} onChange={setName} autoComplete="name" error={about.fields.name} help={`Optional. Shown with your username, ${me.username}, in the activity log.`} />
          <Input label="Email address" type="email" value={email} onChange={setEmail} autoComplete="email" error={about.fields.email} help="Optional. For the notifications below. Only you and admins can see it." />
          {about.error && <Problem>{about.error}</Problem>}
          <SaveLine dirty={dirty} saved={kept} busy={about.busy} />
        </form>
      </section>
      <section>
        <h2>Theme</h2>
        <p className="muted">Auto follows your device.</p>
        <AppearancePicker legend="Your theme" value={mine} onChange={pick} fallback={status.appearance} />
        {(me.mode || me.skin) && <button onClick={() => pick({ mode: "", skin: "" })}>Use the default</button>}
        <MySkins me={me} now={me.skin || status.appearance.skin} onUse={(skin) => pick({ mode: me.mode || status.appearance.mode, skin })} />
      </section>
      <MyPage />
      <MyNotices me={me} />
      <TwoFactor me={me} onMe={onMe} />
      <Keys me={me} go={go} />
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

