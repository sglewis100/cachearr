import { useEffect, useRef, useState } from "react";
import { api, ApiError, message, useApi } from "./api";
import { ProofFields, unproven } from "./proof";
import { SaveLine, useUnsaved } from "./unsaved";
import { Choice, Dialog, Input, moment, Problem, useAction } from "./ui";

type Plan = { when: string; day: number; time: string; keep: number };
type Place = Plan & { id: string; name: string; type: string; next: number; at: number; size: number; error: string; tried: number };
type State = { password: boolean; zone: string; doing: string; places: Place[] };
type Shelf = { id: string; name: string; error: string; files: { name: string; size: number; at: number; mine: boolean }[] };

const mb = (n: number) => n >= 1e9 ? `${(n / 1e9).toFixed(1)} GB` : `${Math.max(n / 1e6, 0.1).toFixed(1)} MB`;
const days = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];

const clock = (t: string) => new Date(`2000-01-01T${t}`).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });
const planned = (p: Plan, zone: string) => p.when === "off" ? "No schedule" : `Every ${p.when === "daily" ? "day" : days[p.day]} at ${clock(p.time)} ${zone}, keeping ${p.keep}`;

export function AppBackups({ go }: { go: (p: string) => void }) {
  const { data, error, reload } = useApi<State>("/api/app-backups", "appbackup integrations");
  const [browsing, setBrowsing] = useState(false), [editing, setEditing] = useState<Place>(), [saved, setSaved] = useState(""), [making, setMaking] = useState("");
  const act = useAction();
  const off = !data?.password || !!data.doing || act.busy;
  const make = (id: string) => { setMaking(id); setSaved(""); void act.run(async () => { await api("POST", `/api/app-backups${id && `/places/${id}`}`); await reload(); }); };
  const doing = data?.doing && <p><span className="spinner" aria-hidden="true" />{data.doing}</p>;
  return (
    <>
      <section>
        <h2>App Backups</h2>
        <p className="muted">Encrypted copies of Cachearr's own data: your library list, users, settings, history and saved keys. Your movies and shows aren't in them, and neither are the links, which Cachearr makes again. Each place below has its own schedule.</p>
        {error && <Problem>{error}</Problem>}
        {data && !data.password && data.places.length > 0 && <p>Choose a backup password below first.</p>}
        {data && !data.places.length && <div className="empty"><p>First choose where to keep backups: any folder that Cachearr can write to, or S3 storage. Somewhere other than this server's own disk is best.</p></div>}
        {data && data.places.length > 0 && <ul className="rows">{data.places.map((p) => (
          <li key={p.id}>
            <div>
              <strong>{p.name}</strong>
              <p>{planned(p, data.zone)}</p>
              <p className="muted">{p.at ? `Last backup ${moment(p.at)}, ${mb(p.size)}.` : "No backup yet."}{p.next > 0 && ` Next one ${moment(p.next)}.`}</p>
              {p.error && <p className="problem">{p.tried > p.at && `The backup on ${moment(p.tried)} failed: `}{p.error}</p>}
              <div role="status">{making === p.id && doing}{saved === p.id && <p className="status ok">Saved</p>}</div>
            </div>
            <div className="buttons">
              <button aria-label={`Back up to ${p.name} now`} disabled={off} onClick={() => make(p.id)}>Back up now</button>
              <button aria-label={`Edit the schedule of ${p.name}`} aria-haspopup="dialog" disabled={!data.password} onClick={() => { setSaved(""); setEditing(p); }}>Edit schedule</button>
            </div>
          </li>
        ))}</ul>}
        {data && <div className="search-line">
          {data.places.length > 1 && <button disabled={off} onClick={() => make("")}>Back up to all now</button>}
          <button className={data.places.length ? undefined : "primary"} onClick={() => go("/settings/services/storage")}>Add a place</button>
          <div role="status">{!data.places.some((p) => p.id === making) && doing}</div>
        </div>}
        {act.error && <Problem>{act.error}</Problem>}
        {editing && <Schedule place={editing} zone={data!.zone} onClose={() => setEditing(undefined)} onSaved={async () => { await reload(); setSaved(editing.id); setEditing(undefined); }} />}
      </section>
      {data && <Password has={data.password} reload={reload} />}
      <section>
        <h2>Restore</h2>
        <p className="muted">Puts Cachearr's data back to how it was when a backup was made.</p>
        <button aria-haspopup="dialog" onClick={() => setBrowsing(true)}>Choose a backup</button>
        {browsing && <Browse onClose={() => setBrowsing(false)} />}
      </section>
    </>
  );
}

function Schedule({ place, zone, onClose, onSaved }: { place: Place; zone: string; onClose: () => void; onSaved: () => Promise<unknown> }) {
  const [v, setV] = useState<Plan>({ when: place.when, day: place.day, time: place.time, keep: place.keep });
  const act = useAction();
  const set = (x: Partial<Plan>) => setV({ ...v, ...x });
  return (
    <Dialog title={`Schedule for ${place.name}`} onClose={onClose}>
      <form noValidate onSubmit={act.submit(async () => { await api("PUT", `/api/app-backups/places/${place.id}`, v); await onSaved(); })}>
        <Choice label="Make backups" value={v.when} onChange={(when) => set({ when })} error={act.fields.when} options={[{ value: "off", label: "Only when I choose" }, { value: "daily", label: "Every day" }, { value: "weekly", label: "Every week" }]} />
        {v.when === "weekly" && <Choice label="On" value={String(v.day)} onChange={(d) => set({ day: Number(d) })} error={act.fields.day} options={days.map((label, n) => ({ value: String(n), label }))} />}
        {v.when !== "off" && <Input label="At" type="time" value={v.time} onChange={(time) => set({ time })} error={act.fields.time} help={`In the server's time zone, ${zone}. If Cachearr is off at that time, it makes the backup when it starts.`} />}
        <Input label="Backups to keep here" type="number" value={v.keep ? String(v.keep) : ""} onChange={(k) => set({ keep: Math.trunc(Number(k)) })} error={act.fields.keep} help="After each backup, the oldest are deleted when there are more, including ones you made by hand. Only backups made by this Cachearr count." />
        <p className="help">For a second schedule in the same storage, add it again under Services with another folder.</p>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>Save</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

function Password({ has, reload }: { has: boolean; reload: () => Promise<unknown> }) {
  const [password, setPassword] = useState(""), [again, setAgain] = useState(""), [proof, setProof] = useState(unproven);
  const [changing, setChanging] = useState(false), [saved, setSaved] = useState(false), [mismatch, setMismatch] = useState("");
  const act = useAction();
  const dirty = password !== "" || again !== "";
  const clear = () => { setProof(unproven); setPassword(""); setAgain(""); setMismatch(""); setChanging(false); };
  const save = () => {
    setMismatch("");
    if (password !== again) { setMismatch("The passwords don't match."); return Promise.resolve(false); }
    return act.run(async () => { await api("PUT", "/api/app-backups", { password, ...proof }); clear(); setSaved(true); await reload(); });
  };
  useUnsaved(dirty, save);
  return (
    <section>
      <h2>Backup Password</h2>
      {has && !changing ? <>
        <p className="muted">Every backup, in every place, is encrypted with this password.</p>
        <div className="search-line"><button onClick={() => { setChanging(true); setSaved(false); }}>Change backup password</button><div role="status">{saved && <p className="status ok">Saved</p>}</div></div>
      </> : <form noValidate className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <div className="note warning"><strong>Don't lose this password.</strong><p>Without it nobody can open the backups, not even you. Keep a copy somewhere outside Cachearr, such as in a password manager.{has && " Backups you already have still need the old password, so keep that one too."}</p></div>
        <Input label={has ? "New password" : "Password"} type="password" autoComplete="new-password" value={password} onChange={setPassword} error={act.fields.password} help="At least 10 characters. It isn't anyone's sign-in password, and all places share it." />
        <Input label="Password again" type="password" autoComplete="new-password" value={again} onChange={setAgain} error={mismatch} />
        <ProofFields value={proof} onChange={setProof} fields={act.fields} />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
        {has && <div><button type="button" onClick={clear}>Keep the current password</button></div>}
      </form>}
    </section>
  );
}

type Source = { place: string; name: string; at: number };

function Browse({ onClose }: { onClose: () => void }) {
  const { data, error } = useApi<Shelf[]>("/api/app-backups/files", "appbackup");
  const [id, setID] = useState(""), [picked, setPicked] = useState<Source>(), [file, setFile] = useState(false), [taking, setTaking] = useState<Source>();
  const shelf = data?.find((s) => s.id === id) ?? data?.[0];
  if (picked || file) return <Restore source={picked} upload="/api/app-backups/upload" send="/api/app-backups/restore" onClose={onClose} />;
  if (taking) return <Download source={taking} onClose={() => setTaking(undefined)} />;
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
              <button aria-label={`Download the backup of ${moment(f.at)}`} onClick={() => setTaking({ place: shelf.id, name: f.name, at: f.at })}>Download</button>
              <button aria-label={`Restore the backup of ${moment(f.at)}`} onClick={() => setPicked({ place: shelf.id, name: f.name, at: f.at })}>Restore</button>
            </div>
          </li>
        ))}</ul>}
        <div className="buttons"><button onClick={() => setFile(true)}>Use a backup file</button><button onClick={onClose}>Close</button></div>
      </div>
    </Dialog>
  );
}

function Download({ source, onClose }: { source: Source; onClose: () => void }) {
  const [proof, setProof] = useState(unproven);
  const act = useAction();
  const path = `/api/app-backups/files/${source.place}/${source.name}`;
  return (
    <Dialog title={`Download the backup of ${moment(source.at)}?`} onClose={onClose}>
      <form noValidate onSubmit={act.submit(async () => {
        const { ticket } = await api<{ ticket: string }>("POST", path, proof);
        const a = document.createElement("a"); a.href = `${path}?ticket=${ticket}`; a.download = source.name; a.click();
        onClose();
      })}>
        <p>It holds your saved keys and everyone's accounts, encrypted with the backup password.</p>
        <ProofFields value={proof} onChange={setProof} fields={act.fields} autoFocus />
        {act.error && !Object.keys(act.fields).length && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy || !proof.current}>{act.busy ? "Checking…" : "Download"}</button><button type="button" onClick={onClose}>Back</button></div>
      </form>
    </Dialog>
  );
}

// A new Cachearr shows this code only to people who can use its server.
export const SetupCode = (p: { name?: string; value?: string; onChange?: (v: string) => void; error?: string; autoFocus?: boolean }) =>
  <Input label="Setup code" most={20} {...p} help="The setup script shows it. You can also see it in the container's log, or run this on the server: docker exec cachearr cachearr setup-code" />;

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
  const [proof, setProof] = useState(unproven), [code, setCode] = useState("");
  const sent = useRef<File>(undefined);
  useEffect(() => { setAbout(undefined); }, [file]);
  const run = async () => {
    setProblem("");
    const door: Record<string, string> = fresh ? { "X-Setup-Code": code.replace(/[^\x21-\x7e]/g, "") } : {};
    try {
      if (!source && file && sent.current !== file) {
        setDoing("Sending the file.");
        const r = await fetch(upload, { method: "POST", headers: { ...door, "Content-Type": "application/octet-stream" }, body: file }).catch(() => { throw new ApiError("Couldn't send the file. Check that Cachearr is running.", 0); });
        const x = await r.json().catch(() => null);
        if (!r.ok) throw new Error(x?.error ?? "Couldn't send the file.");
        sent.current = file; setAbout(x);
      }
      setDoing("Checking the backup.");
      await api("POST", send, { ...(source && { place: source.place, name: source.name }), password, ...(!fresh && proof) }, undefined, door);
      setDoing("Restoring. Cachearr is starting again, and you'll need to sign in.");
      await back();
    } catch (e) { setProblem(message(e)); setDoing(""); }
  };
  const when = source?.at ?? about?.at;
  return (
    <Dialog title={when ? `Restore the backup of ${moment(when)}?` : "Restore a Backup"} onClose={() => { if (!doing) onClose(); }}>
      <form onSubmit={(e) => { e.preventDefault(); void run(); }}>
        {!fresh && <p>Everything changed since then is undone, including users, settings and titles you added or removed. Everyone has to sign in again. The data you have now stays in Cachearr's data folder, in case you want it back.</p>}
        {fresh && <SetupCode value={code} onChange={setCode} autoFocus />}
        {!source && <div className="field"><label htmlFor="backup-file">Backup file</label><input id="backup-file" type="file" accept=".cachearr" disabled={!!doing} onChange={(e) => setFile(e.target.files?.[0])} /></div>}
        <Input label="Backup password" type="password" value={password} onChange={setPassword} help="The one this backup was made with." autoFocus={!!source} />
        {!fresh && <ProofFields value={proof} onChange={setProof} />}
        <div role="status">{doing && <p><span className="spinner" aria-hidden="true" />{doing}</p>}</div>
        {problem && <Problem>{problem}</Problem>}
        <div className="buttons"><button type="submit" className={fresh ? "primary" : "danger"} disabled={!!doing || !password || !(fresh ? code : proof.current) || !source && !file}>Restore</button><button type="button" disabled={!!doing} onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
