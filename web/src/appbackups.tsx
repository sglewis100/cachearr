import { useEffect, useRef, useState } from "react";
import { api, ApiError, message, useApi } from "./api";
import { same, SaveLine, useUnsaved } from "./unsaved";
import { Choice, Dialog, Input, moment, Problem, useAction } from "./ui";

type Options = { when: string; day: number; time: string; keep: number };
type Place = { id: string; name: string; type: string; at: number; size: number; error: string; tried: number };
type State = Options & { password: boolean; next: number; zone: string; doing: string; places: Place[] };
type Shelf = { id: string; name: string; error: string; files: { name: string; size: number; at: number; mine: boolean }[] };

const mb = (n: number) => n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : `${Math.max(n / 1e6, 0.1).toFixed(1)} MB`;
const days = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

export function AppBackups({ go }: { go: (p: string) => void }) {
  const { data, error, reload } = useApi<State>("/api/app-backups", "appbackup integrations");
  const [open, setOpen] = useState(false);
  const act = useAction();
  const ready = !!data?.password && data.places.length > 0;
  return (
    <>
      <section>
        <h2>App Backups</h2>
        <p className="muted">Encrypted copies of Cachearr's own data: your library list, users, settings, history and saved keys. Your movies and shows aren't in them, and neither are the links, which Cachearr makes again.</p>
        {error && <Problem>{error}</Problem>}
        {data && !data.places.length && <div className="empty"><p>First choose where to keep backups: any folder that Cachearr can write to, or S3 storage. Somewhere other than this server's own disk is best.</p><button className="primary" onClick={() => go("/settings/services/storage")}>Add backup storage</button></div>}
        {data && data.places.length > 0 && <ul className="rows">{data.places.map((p) => (
          <li key={p.id}><div>
            <strong>{p.name}</strong>
            <p className="muted">{p.at ? `Last backup ${moment(p.at)}, ${mb(p.size)}` : "No backup yet"}</p>
            {p.error && <p className="problem">{p.tried > p.at && `The backup on ${moment(p.tried)} failed: `}{p.error}</p>}
          </div></li>
        ))}</ul>}
        {data && data.places.length > 0 && <div className="search-line">
          <button className="primary" disabled={!ready || !!data.doing || act.busy} onClick={() => void act.run(async () => { await api("POST", "/api/app-backups"); await reload(); })}>Back up now</button>
          <div role="status">{data.doing ? <p><span className="spinner" aria-hidden="true" />{data.doing}</p> : !data.password ? <p>Choose a backup password below first.</p> : data.next > 0 ? <p>Next backup {moment(data.next)}.</p> : <p>No schedule is set.</p>}</div>
        </div>}
        {act.error && <Problem>{act.error}</Problem>}
      </section>
      {data && <Schedule state={data} reload={reload} />}
      <section>
        <h2>Restore</h2>
        <p className="muted">Puts Cachearr's data back to how it was when a backup was made.</p>
        <button aria-haspopup="dialog" onClick={() => setOpen(true)}>Choose a backup</button>
        {open && <Browse onClose={() => setOpen(false)} />}
      </section>
    </>
  );
}

function Schedule({ state, reload }: { state: State; reload: () => Promise<unknown> }) {
  const pick = (s: Options): Options => ({ when: s.when, day: s.day, time: s.time, keep: s.keep });
  const [v, setV] = useState(pick(state)), [kept, setKept] = useState(pick(state));
  const [password, setPassword] = useState(""), [again, setAgain] = useState("");
  const [changing, setChanging] = useState(false), [saved, setSaved] = useState(false), [mismatch, setMismatch] = useState("");
  const act = useAction();
  const dirty = !same(v, kept) || password !== "" || again !== "";
  const save = () => {
    setMismatch("");
    if (password !== again) { setMismatch("The passwords don't match."); return Promise.resolve(false); }
    return act.run(async () => { await api("PUT", "/api/app-backups", { ...v, password }); setKept(v); setPassword(""); setAgain(""); setChanging(false); setSaved(true); await reload(); });
  };
  useUnsaved(dirty, save);
  const set = (x: Partial<Options>) => setV({ ...v, ...x });
  return (
    <section>
      <h2>Schedule and Password</h2>
      <form noValidate className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <Choice label="Make backups" value={v.when} onChange={(when) => set({ when })} error={act.fields.when} options={[{ value: "off", label: "Only when I choose" }, { value: "daily", label: "Every day" }, { value: "weekly", label: "Every week" }]} />
        {v.when === "weekly" && <Choice label="On" value={String(v.day)} onChange={(d) => set({ day: Number(d) })} error={act.fields.day} options={days.map((label, n) => ({ value: String(n), label }))} />}
        {v.when !== "off" && <Input label="At" type="time" value={v.time} onChange={(time) => set({ time })} error={act.fields.time} help={`In the server's time zone, ${state.zone}. If Cachearr is off at that time, it makes the backup when it starts.`} />}
        <Input label="Backups to keep in each place" type="number" value={v.keep ? String(v.keep) : ""} onChange={(k) => set({ keep: Math.trunc(Number(k)) })} error={act.fields.keep} help="The oldest are deleted when there are more. Only backups made by this Cachearr count." />
        {(!state.password || changing) ? <fieldset><legend>{state.password ? "New Backup Password" : "Backup Password"}</legend>
          <div className="note warning"><strong>Don't lose this password.</strong><p>Without it nobody can open the backups, not even you. Keep a copy somewhere outside Cachearr, such as in a password manager.{state.password && " Backups you already have still need the old password, so keep that one too."}</p></div>
          <Input label="Password" type="password" autoComplete="new-password" value={password} onChange={setPassword} error={act.fields.password} help="At least 10 characters. It isn't anyone's sign-in password." />
          <Input label="Password again" type="password" autoComplete="new-password" value={again} onChange={setAgain} error={mismatch} />
          {changing && <button type="button" onClick={() => { setChanging(false); setPassword(""); setAgain(""); setMismatch(""); }}>Keep the current password</button>}
        </fieldset> : <div><button type="button" onClick={() => { setChanging(true); setSaved(false); }}>Change backup password</button></div>}
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
    </section>
  );
}

type Source = { place: string; name: string; at: number };

function Browse({ onClose }: { onClose: () => void }) {
  const { data, error } = useApi<Shelf[]>("/api/app-backups/files", "appbackup");
  const [id, setID] = useState(""), [picked, setPicked] = useState<Source>(), [file, setFile] = useState(false);
  const shelf = data?.find((s) => s.id === id) ?? data?.[0];
  if (picked || file) return <Restore source={picked} upload="/api/app-backups/upload" send="/api/app-backups/restore" onClose={onClose} />;
  return (
    <Dialog title="Choose a Backup" wide onClose={onClose}>
      <div className="import-dialog">
        {error && <Problem>{error}</Problem>}
        {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Looking for backups.</p>}
        {data && data.length > 1 && <Choice label="Kept in" value={shelf!.id} onChange={setID} options={data.map((s) => ({ value: s.id, label: s.name }))} />}
        {shelf?.error && <Problem>{shelf.error}</Problem>}
        {shelf && !shelf.error && !shelf.files.length && <p className="muted">There are no backups in {shelf.name} yet.</p>}
        {!!shelf?.files.length && <ul className="rows">{shelf.files.map((f) => (
          <li key={f.name}>
            <div><strong>{moment(f.at)}</strong><p className="muted">{mb(f.size)}{!f.mine && ", made by another Cachearr"}</p></div>
            <div className="buttons">
              <a className="button" href={`/api/app-backups/files/${shelf.id}/${f.name}`} download aria-label={`Download the backup of ${moment(f.at)}`}>Download</a>
              <button aria-label={`Restore the backup of ${moment(f.at)}`} onClick={() => setPicked({ place: shelf.id, name: f.name, at: f.at })}>Restore</button>
            </div>
          </li>
        ))}</ul>}
        <div className="buttons"><button onClick={() => setFile(true)}>Use a backup file</button><button onClick={onClose}>Close</button></div>
      </div>
    </Dialog>
  );
}

// Cachearr is away for a moment while it starts again. It's back when nobody is signed in.
async function back() {
  for (let n = 0; n < 90; n++) {
    await new Promise((r) => setTimeout(r, 1000));
    const [me, status] = await Promise.all(["/api/me", "/api/status"].map((p) => fetch(p).catch(() => null)));
    if (me?.status === 401 && status?.ok && !(await status.json()).setupRequired) { location.href = "/"; return; }
  }
  throw new Error("Cachearr hasn't come back yet. Look at its container's log.");
}

export function Restore({ source, upload, send, fresh, onClose }: { source?: Source; upload: string; send: string; fresh?: boolean; onClose: () => void }) {
  const [file, setFile] = useState<File>(), [about, setAbout] = useState<{ at: number; version: string }>();
  const [password, setPassword] = useState(""), [doing, setDoing] = useState(""), [problem, setProblem] = useState("");
  const sent = useRef<File>(undefined);
  useEffect(() => { setAbout(undefined); }, [file]);
  const run = async () => {
    setProblem("");
    try {
      if (!source && file && sent.current !== file) {
        setDoing("Sending the file.");
        const r = await fetch(upload, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: file }).catch(() => { throw new ApiError("Couldn't send the file. Check that Cachearr is running.", 0); });
        const x = await r.json().catch(() => null);
        if (!r.ok) throw new Error(x?.error ?? "Couldn't send the file.");
        sent.current = file; setAbout(x);
      }
      setDoing("Checking the backup.");
      await api("POST", send, source ? { place: source.place, name: source.name, password } : { password });
      setDoing("Restoring. Cachearr is starting again, and you'll need to sign in.");
      await back();
    } catch (e) { setProblem(message(e)); setDoing(""); }
  };
  const when = source?.at ?? about?.at;
  return (
    <Dialog title={when ? `Restore the backup of ${moment(when)}?` : "Restore a Backup"} onClose={() => { if (!doing) onClose(); }}>
      <form onSubmit={(e) => { e.preventDefault(); void run(); }}>
        {!fresh && <p>Everything changed since then is undone, including users, settings and titles you added or removed. Everyone has to sign in again. The data you have now stays in Cachearr's data folder, in case you want it back.</p>}
        {!source && <div className="field"><label htmlFor="backup-file">Backup file</label><input id="backup-file" type="file" accept=".cachearr" disabled={!!doing} onChange={(e) => setFile(e.target.files?.[0])} /></div>}
        <Input label="Backup password" type="password" value={password} onChange={setPassword} help="The one this backup was made with." autoFocus={!!source} />
        <div role="status">{doing && <p><span className="spinner" aria-hidden="true" />{doing}</p>}</div>
        {problem && <Problem>{problem}</Problem>}
        <div className="buttons"><button type="submit" className={fresh ? "primary" : "danger"} disabled={!!doing || !password || !source && !file}>Restore</button><button type="button" disabled={!!doing} onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
