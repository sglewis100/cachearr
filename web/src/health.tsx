import { useEffect, useState } from "react";
import { api, useApi, type User } from "./api";
import { CheckAll } from "./folder";
import { can } from "./movies";
import { episodePath } from "./shows";
import { Check, Choice, Confirm, Dialog, follow, Head, Input, moment, Problem, useAction } from "./ui";
import { same, SaveLine, useUnsaved } from "./unsaved";
import { listed, pace } from "./words";

type Bad = { show: boolean; id: string; title: string; part: string; release: string; text: string; state: "suspect" | "broken" | "wrong"; since: number };
type Choices = { check: boolean; days: number; repair: boolean; backups: "none" | "one" | "all"; upgrades: "on" | "off"; upgradeDays: number };
type Upgrades = { files: number; spares: number; waiting: number; due: number; done: number; now: string; next: number; trouble: string };
type Cover = { files: number; covered: number; missing: number; services: { name: string; count: number }[]; now: string; next: number; shared: string[]; possible: boolean; trouble: string[] };
export type Backup = { service: string; title: string; size: number; score: number; same: boolean; readAt: number };
export type Files = { settings: Choices; total: number; read: number; at: number; trouble: string; paused: boolean; pausedAt: number; reason: string; again: number; every: number; switched: number; stuck: { name: string; files: number }[]; problems: Bad[]; doubts: { id: string; title: string; part: string; text: string }[]; backups: Cover; upgrades: Upgrades };

export const faults: Record<Bad["state"], [string, string]> = { suspect: ["Checking again", "warning"], broken: ["Broken", "error"], wrong: ["Reported wrong", "error"] };

// Whether repairs wait for a person, for the menu.
export const useStuck = (look: boolean) => { const f = useApi<Files>(look ? "/api/files" : "", "health").data; return !!f?.paused && !f.again; };

// Shown on this page and on the home page while repairs are stopped.
export function Paused({ files, me, reload }: { files: Files; me: User; reload: () => Promise<unknown> }) {
  const [asking, setAsking] = useState(false);
  if (!files.paused) return null;
  return (
    <section className="setup" role="alert">
      <h2>{files.again ? "Automatic repairs are paused" : "Automatic repairs need your help"}</h2>
      {files.again
        ? <p>{files.reason} That usually means trouble with a debrid service or the mount, not with the files, so Cachearr isn't searching for replacements or blaming any release. {files.again * 1000 > Date.now() ? `It reads all of them again on ${moment(files.again)}` : "It's reading all of them again now"}. If most are fine then, it goes on by itself and replaces only the rest. If too many still fail, it asks for your help.</p>
        : <p>{files.reason} Cachearr read all of them again after the pause, and too many still fail. It isn't searching for replacements or blaming any release. Check that your debrid service works and that the mount shows files. Repairs start again by themselves once most files can be read.</p>}
      {files.switched > 0 && <p>{files.switched === 1 ? "1 movie or episode plays" : `${files.switched} movies and episodes play`} from a backup in the meantime.</p>}
      <Restart stuck={files.stuck} />
      {can(me, "system.manage") && <button onClick={() => setAsking(true)}>Repair them anyway</button>}
      {asking && <Confirm title="Repair them anyway?" text="Cachearr will check them once more and immediately begin to replace them if they fail again. Failed releases will be temporarily blacklisted." action="Start repairs" plain onConfirm={async () => { await api("POST", "/api/files/resume"); await reload(); }} onClose={() => setAsking(false)} />}
    </section>
  );
}

// Decypharr can refuse files at once that are fine at the debrid service.
const Restart = ({ stuck }: { stuck: Files["stuck"] }) => stuck.length > 0 && <>{stuck.map((x) => <p key={x.name}><strong>Try restarting Decypharr for the mount {x.name}.</strong> It refused {x.files} files at once, without reading them. Decypharr can remember a failed check until it's restarted, even when the files are fine.</p>)}<p>A restart stops anything that's playing from that mount, so wait until nobody is watching. Cachearr reads the files again by itself afterward.</p></>;

export function FileHealth({ me, go }: { me: User; go: (p: string) => void }) {
  const { data: f, error, reload } = useApi<Files>("/api/files", "health");
  if (!f) return error ? <Problem>{error}</Problem> : null;
  return (
    <>
      <Head title="File Health" about="Cachearr reads a little of every linked file now and then, to find broken ones before you do." />
      <Paused files={f} me={me} reload={reload} />
      {!f.paused && f.stuck.length > 0 && <section className="setup"><h2>A mount refuses files</h2><Restart stuck={f.stuck} /></section>}
      <section>
        <h2>Checks</h2>
        {!f.settings.check ? <p className="muted">Checks are off, so broken files aren't noticed.</p>
          : <>
            <ul className="rows"><li>Linked files<strong>{f.total}</strong></li><li>Read successfully in the last {f.settings.days === 1 ? "day" : `${f.settings.days} days`}<strong>{f.read}</strong></li><li>Need attention<strong>{f.problems.length}</strong></li></ul>
            <p role="status" className={f.trouble ? "problem" : "muted"}>{f.trouble ? `${f.trouble} Checks are waiting, and no file is blamed.` : f.at ? `Last round: ${moment(f.at)}. There's one every ${f.every} minutes.` : `The first round starts within ${f.every} minutes.`}</p>
          </>}
      </section>
      {f.problems.length > 0 && <section>
        <h2>Needs Attention</h2>
        <ul className="rows">{f.problems.map((p) => { const to = p.show ? episodePath(p.id, p.part) : `/movies/${p.id}`; return (
          <li key={p.id + p.part}><span><a href={to} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); go(to); }}>{p.title}</a>{p.part && ` ${p.part}`}<br /><span className="muted">{p.text} Since {moment(p.since)}.</span></span><span className={`status ${faults[p.state][1]}`}>{faults[p.state][0]}</span></li>
        ); })}</ul>
      </section>}
      {f.doubts.length > 0 && <section>
        <h2>Worth Checking</h2>
        <p className="muted">These play, but something about them doesn't fit. Open one and say whether it's the right episode.</p>
        <ul className="rows">{f.doubts.map((d) => { const to = episodePath(d.id, d.part); return <li key={d.id + d.part}><span><a href={to} onClick={(e) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; e.preventDefault(); go(to); }}>{d.title}</a> {d.part}<br /><span className="muted">{d.text}</span></span></li>; })}</ul>
      </section>}
      <CheckAll go={go} />
      <Copies files={f} me={me} reload={reload} />
      <Better files={f} me={me} reload={reload} />
      {can(me, "blacklist.manage") && <p className="muted after-list">Releases that failed or were reported as wrong are in the <a href="/blacklist" onClick={follow("/blacklist", go)}>Blacklist</a>.</p>}
      {can(me, "system.manage") && <Options saved={f.settings} total={f.total} reload={reload} />}
    </>
  );
}

function Copies({ files, me, reload }: { files: Files; me: User; reload: () => Promise<unknown> }) {
  const act = useAction();
  const b = files.backups, off = files.settings.backups === "none";
  return (
    <section>
      <h2>Backup Copies</h2>
      <p className="muted">A backup is a second copy on another debrid service. Your media server doesn't see it. When a file breaks, its backup takes over without a search.</p>
      {off ? <p>Backups are off. Copies that exist are still used.</p> : !b.possible ? <p>Backups need at least two debrid services that a mount can add to. Connect another one under Services.</p> : null}
      {(b.possible || b.covered > 0) && <ul className="rows">
        <li>Movies and episodes with a backup<strong>{b.covered} of {b.files}</strong></li>
        {b.services.map((s) => <li key={s.name}>Backups on {s.name}<strong>{s.count}</strong></li>)}
        {!off && <li>Still to find<strong>{b.missing}</strong></li>}
      </ul>}
      {!off && b.possible && <>
        <div className="search-line">
          {can(me, "system.manage") && b.missing > 0 && <button disabled={act.busy || !!b.now} onClick={() => act.run(async () => { await api("POST", "/api/files/backups"); await reload(); })}>Look now</button>}
          <p role="status">{b.now ? <><span className="spinner" aria-hidden="true" />Looking for backups of {b.now}.</> : b.missing === 0 ? "Everything has its backups." : files.paused ? "Waiting until repairs start again." : b.next * 1000 > Date.now() ? `Next search: ${moment(b.next)}.` : "The next search starts within 10 minutes. Each one covers up to ten titles or seasons."}</p>
        </div>
        {act.error && <Problem>{act.error}</Problem>}
        {b.trouble.length > 0 && <p className="muted">From the latest searches: {b.trouble.join(" ")}</p>}
        {b.shared.length > 1 && <p className="muted">{listed(b.shared)} share one mount, which can hold a release only once. So backups there are different releases, and their quality or subtitles can differ. With one mount for each service, a backup can be the same release. Services, under Mounts, shows how.</p>}
      </>}
    </section>
  );
}

function Better({ files, me, reload }: { files: Files; me: User; reload: () => Promise<unknown> }) {
  const act = useAction();
  const u = files.upgrades, off = files.settings.upgrades === "off";
  return (
    <section>
      <h2>Upgrades</h2>
      <p className="muted">When a clearly better release is cached, it replaces the current file. A file that's playing waits until it's done, and one you chose by hand stays. Backups are upgraded the same way. Each quality profile says how many points are good enough.</p>
      {off && <p>Upgrades are off.</p>}
      <ul className="rows"><li>Movies and episodes below their target<strong>{u.files}</strong></li><li>Backups below their target<strong>{u.spares}</strong></li><li>Upgrades in the last 30 days<strong>{u.done}</strong></li></ul>
      {!off && <>
        <div className="search-line">
          {can(me, "system.manage") && u.waiting > 0 && !u.trouble && <button disabled={act.busy || !!u.now} onClick={() => act.run(async () => { await api("POST", "/api/files/upgrades"); await reload(); })}>Look for upgrades</button>}
          <p role="status" className={u.trouble ? "problem" : undefined}>{u.trouble ? `${u.trouble} Until then only backups are upgraded.` : u.now ? <><span className="spinner" aria-hidden="true" />Looking for something better for {u.now}. {u.due > 1 && `${u.due} searches are waiting. Two run every 10 minutes.`}</> : u.files + u.spares === 0 ? "Every file is good enough." : u.waiting === 0 ? "The rest came out too long ago, by the setting below." : files.paused ? "Waiting until repairs start again." : u.next * 1000 > Date.now() ? `Everything was looked at. Next search: ${moment(u.next)}.` : `${u.due === 1 ? "1 search is" : `${u.due} searches are`} waiting. Two run every 10 minutes.`}</p>
        </div>
        {act.error && <Problem>{act.error}</Problem>}
      </>}
    </section>
  );
}

function Options({ saved, total, reload }: { saved: Choices; total: number; reload: () => Promise<unknown> }) {
  const [v, setV] = useState(saved);
  const [kept, setKept] = useState(saved);
  const [done, setDone] = useState(false);
  const act = useAction();
  const change = (x: Partial<Choices>) => setV({ ...v, ...x });
  const dirty = !same(v, kept);
  const save = () => act.run(async () => { await api("PUT", "/api/files/settings", v); setKept(v); setDone(true); await reload(); });
  useUnsaved(dirty, save);
  return (
    <section>
      <h2>Settings</h2>
      <form className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <Check label="Check linked files" checked={v.check} onChange={(check) => change({ check })} />
        {v.check && <>
          <Input label="Days to read every file once" type="number" value={v.days ? String(v.days) : ""} onChange={(x) => change({ days: Math.trunc(Number(x)) })} error={act.fields.days} help={pace(total, v.days)} />
          <Check label="Replace broken files automatically" checked={v.repair} onChange={(repair) => change({ repair })} />
        </>}
        <Choice label="Backup copies" value={v.backups} onChange={(b) => change({ backups: b as Choices["backups"] })} error={act.fields.backups} options={[{ value: "all", label: "One on every other service" }, { value: "one", label: "One on any other service" }, { value: "none", label: "None" }]} />
        <p className="help">Backups are added to your debrid accounts and count toward their limits. Only cached releases are used.</p>
        <Check label="Upgrade files automatically" checked={v.upgrades === "on"} onChange={(on) => change({ upgrades: on ? "on" : "off" })} />
        {v.upgrades === "on" && <Input label="Stop upgrading this many days after release" type="number" value={String(v.upgradeDays)} onChange={(x) => change({ upgradeDays: Math.trunc(Number(x)) })} error={act.fields.upgradeDays} help="Titles added later count from the day they were added. Use 0 to never stop." />}
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={done} busy={act.busy} />
      </form>
    </section>
  );
}

// What a person can do about a file that's no good.
export function Fix({ what, onFix, onClose }: { what: string; onFix: (wrong: boolean) => Promise<unknown>; onClose: () => void }) {
  const [wrong, setWrong] = useState("no");
  const act = useAction();
  return (
    <Dialog title={`Fix ${what}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => { await onFix(wrong === "yes"); onClose(); })}>
        <Choice label="What's wrong with it?" value={wrong} onChange={setWrong} options={[{ value: "no", label: "It won't play" }, { value: "yes", label: "It's the wrong video, or a bad copy" }]} />
        <p>{wrong === "yes" ? "Cachearr will use a different release, from a backup if there is one, and set this one aside for a day." : "Cachearr will check the file now. If it's broken, a backup takes over, or a new search starts if there's none. If it can be read, it stays, and parts of the episode that are missing are added."} The current file stays until a new one has been read successfully.</p>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{wrong === "yes" ? "Replace it" : "Check it"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

// A release that was added, but that a slow mount doesn't show yet. While there's one, searching again wouldn't help.
export type Coming = { release: string; service: string; since: number; until: number } | null;
export function OnItsWay({ coming, manage }: { coming: NonNullable<Coming>; manage: boolean }) {
  const [open, setOpen] = useState(false);
  if (!manage) return <>A copy was found. It'll be ready soon.</>;
  return (
    <>
      <button type="button" className="linklike" aria-haspopup="dialog" onClick={() => setOpen(true)}>Cached copy found, waiting for WebDAV link…</button>
      {open && <Dialog read title="Waiting for WebDAV" onClose={() => setOpen(false)}>
        <p><strong className="release">{coming.release}</strong></p>
        <p>{coming.service} has had this release since {moment(coming.since)}, but its WebDAV only lists new ones after a while, often 5 to 15 minutes. Cachearr keeps checking and links it by itself, so there's no need to search again. If it hasn't shown up by {moment(coming.until)}, Cachearr looks for another.</p>
        <><h3>Decypharr Is Far Faster</h3><p>With Decypharr, a new title is usually ready within a minute, and files read several times faster. You can add it in Settings, under Services, then Mounts, and turn off "Also use this mount for torrents" for TorBox WebDAV.</p></>
      </Dialog>}
    </>
  );
}

// When something is next looked for. What's due is picked up in turns, so the time can pass before it happens.
export function NextLook({ at, what = "search", soon }: { at: number; what?: string; soon: string }) {
  const [, again] = useState(0);
  useEffect(() => {
    const left = at * 1000 - Date.now();
    if (left <= 0 || left > 86_400_000) return;
    const t = setTimeout(() => again((n) => n + 1), left + 250);
    return () => clearTimeout(t);
  }, [at]);
  return at > 0 ? <p className="muted">Next {what}: {at * 1000 > Date.now() ? moment(at) : soon}</p> : null;
}

// The search for backups that follows Search now.
export type Look = { season: number; episode: number; working: boolean; note: string } | null;
export const Looking = ({ look }: { look?: Look }) => look && (look.working
  ? <p><span className="spinner" aria-hidden="true" />{look.note}</p>
  : <p><strong>Backups:</strong> {look.note}</p>);

// What it found, to go at the end of the main search's outcome.
export const backupsFound = (look?: Look) => look && !look.working ? ` ${look.note}` : "";

// The copies that stand by for a file.
export function BackupList({ backups }: { backups?: Backup[] }) {
  if (!backups?.length) return <p className="muted">No backup copy.</p>;
  return <ul className="backups">{backups.map((b) => <li key={b.service}>Backup on {b.service}: {b.same ? "the same release" : <span className="release">{b.title}</span>}<span className="muted">, last read {moment(b.readAt)}</span></li>)}</ul>;
}

// The line about a file's own health, under its details.
export function FileState({ copy }: { copy: { health: "" | Bad["state"]; trouble: string; readAt: number } }) {
  if (copy.health) return <p><strong className={`status ${faults[copy.health][1]}`}>{faults[copy.health][0]}</strong> {copy.trouble}</p>;
  return copy.readAt > 0 ? <p className="muted">Last read successfully {moment(copy.readAt)}.</p> : null;
}
