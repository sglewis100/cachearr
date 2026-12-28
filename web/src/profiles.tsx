import { useState } from "react";
import { api, useApi, type Profile, type Rule, type RuleKind } from "./api";
import { Choice, Confirm, Dialog, Input, Problem, useAction } from "./ui";
import { summary } from "./rules";

const bases = [{ value: "best4k", label: "4K - Best" }, { value: "moderate4k", label: "4K - Moderate" }, { value: "balanced", label: "1080p - Balanced" }, { value: "small", label: "Low Bandwidth - Smallest Files" }];
const sizes = [{ value: "0", label: "No limit" }, { value: "2160", label: "2160p (4K)" }, { value: "1080", label: "1080p" }, { value: "720", label: "720p" }, { value: "480", label: "480p" }];
const common: { label: string; rule: Rule }[] = [
  { label: "Block remux", rule: { kind: "source", value: "Remux", block: true, points: 0 } },
  { label: "Avoid Dolby Vision only", rule: { kind: "hdr", value: "DV", block: false, points: 40 } },
  { label: "Block AV1", rule: { kind: "codec", value: "AV1", block: true, points: 0 } },
];

const blank: Profile = { id: "", name: "", description: "", base: "balanced", maxGB: 20, highest: 1080, lowest: 0, target: 80, preferred: [], rules: [{ kind: "source", value: "CAM", block: true, points: 0 }], builtIn: false, changed: false, movies: 0, shows: 0, default: false };
const uses = (p: Profile) => [p.movies ? `${p.movies} ${p.movies === 1 ? "movie" : "movies"}` : "", p.shows ? `${p.shows} ${p.shows === 1 ? "show" : "shows"}` : "", p.default ? "new titles" : ""].filter(Boolean).join(", ").replace(/, ([^,]*)$/, " and $1");

export function Profiles() {
  const list = useApi<Profile[]>("/api/profiles", "profiles");
  const kinds = useApi<RuleKind[]>("/api/profiles/kinds");
  const [open, setOpen] = useState<Profile>();
  const [deleting, setDeleting] = useState<Profile>();
  const [resetting, setResetting] = useState<Profile | "all">();
  const error = list.error || kinds.error;
  const copy = (p: Profile): Profile => {
    const taken = new Set(list.data?.map((x) => x.name.toLowerCase()));
    let name = `${p.name} copy`.slice(0, 40);
    for (let n = 2; taken.has(name.toLowerCase()); n++) name = `${p.name.slice(0, 30)} copy ${n}`;
    return { ...p, id: "", name, builtIn: false, changed: false, movies: 0, shows: 0, default: false };
  };
  return (
    <section>
      <div className="head">
        <div><h2>Quality Profiles</h2><p>A profile decides which release Cachearr picks. Each movie and show uses one, and you can change it on its page.</p></div>
        <div className="buttons"><button onClick={() => setResetting("all")}>Restore defaults</button><button className="primary" disabled={!kinds.data} onClick={() => setOpen(blank)}>Add profile</button></div>
      </div>
      {error && <Problem>{error}</Problem>}
      <ul className="rows">
        {kinds.data && list.data?.map((p) => (
          <li key={p.id}>
            <div className="profile"><strong>{p.name}</strong>{p.description && <span className="muted">{p.description}</span>}<span className="muted">{summary(p, kinds.data!)}{uses(p) && ` Used by ${uses(p)}.`}</span></div>
            <div className="buttons">
              <button onClick={() => setOpen(p)} aria-label={`Edit ${p.name}`}>Edit</button>
              <button onClick={() => setOpen(copy(p))} aria-label={`Copy ${p.name}`}>Copy</button>
              {p.changed && <button onClick={() => setResetting(p)} aria-label={`Reset ${p.name}`}>Reset</button>}
              {list.data!.length > 1 && <button onClick={() => setDeleting(p)} aria-label={`Delete ${p.name}`}>Delete</button>}
            </div>
          </li>
        ))}
      </ul>
      {open && kinds.data && <ProfileForm profile={open} kinds={kinds.data} onClose={() => setOpen(undefined)} onSaved={() => { setOpen(undefined); void list.reload(); }} />}
      {deleting && <DeleteProfile profile={deleting} others={list.data!.filter((p) => p.id !== deleting.id)} onClose={() => setDeleting(undefined)} onDone={() => { setDeleting(undefined); void list.reload(); }} />}
      {resetting === "all" && <Confirm title="Restore the original profiles?" action="Restore defaults"
        text="The four profiles that come with Cachearr go back to how they were, including any you deleted. Changes you made to them are lost. Profiles you added stay, and movies and shows keep their files."
        onConfirm={async () => { await api("POST", "/api/profiles/restore", {}); await list.reload(); }} onClose={() => setResetting(undefined)} />}
      {resetting && resetting !== "all" && <Confirm title={`Reset ${resetting.name}?`} action="Reset profile" text="Its name, limits, groups and rules go back to how they came. Movies keep the files they have."
        onConfirm={async () => { await api("POST", `/api/profiles/${resetting.id}/reset`, {}); await list.reload(); }} onClose={() => setResetting(undefined)} />}
    </section>
  );
}

function DeleteProfile({ profile: p, others, onClose, onDone }: { profile: Profile; others: Profile[]; onClose: () => void; onDone: () => void }) {
  const [to, setTo] = useState((others.find((x) => x.default) ?? others[0])!.id);
  const act = useAction();
  const used = uses(p);
  return (
    <Dialog title={`Delete ${p.name}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => { await api("DELETE", `/api/profiles/${p.id}${used ? `?to=${encodeURIComponent(to)}` : ""}`); onDone(); })}>
        <p>{used && `It's used by ${used}. `}{p.builtIn ? "Restore defaults can bring it back as it came." : "This can't be undone."} No movies, shows or files are removed.</p>
        {used && <Choice label="Use this profile instead" value={to} onChange={setTo} options={others.map((x) => ({ value: x.id, label: x.name }))} error={act.fields.to} />}
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="danger" disabled={act.busy}>Delete profile</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

function ProfileForm({ profile, kinds, onClose, onSaved }: { profile: Profile; kinds: RuleKind[]; onClose: () => void; onSaved: () => void }) {
  const [p, setP] = useState(profile);
  const [size, setSize] = useState(String(profile.maxGB));
  const [target, setTarget] = useState(String(profile.target));
  const [groups, setGroups] = useState(profile.preferred.join(", "));
  // Each rule keeps a number of its own, so removing one doesn't disturb what's typed in the others.
  const [rules, setRules] = useState(() => profile.rules.map((r, id) => ({ ...r, id })));
  const act = useAction();
  const change = (x: Partial<Profile>) => setP({ ...p, ...x });
  const add = (r: Rule) => setRules([...rules, { ...r, id: Math.max(-1, ...rules.map((x) => x.id)) + 1 }]);
  const edit = (id: number, x: Partial<Rule>) => setRules(rules.map((r) => (r.id === id ? { ...r, ...x } : r)));
  const save = async () => {
    const { movies: _m, shows: _s, default: _d, ...rest } = p;
    const body = { ...rest, maxGB: Number(size) || 0, target: Math.trunc(Number(target)) || -1, preferred: groups.split(",").map((g) => g.trim()).filter(Boolean), rules: rules.map(({ id: _, ...r }) => ({ ...r, points: Math.round(r.points) || 0 })) };
    await api(p.id ? "PUT" : "POST", p.id ? `/api/profiles/${p.id}` : "/api/profiles", body);
    onSaved();
  };
  return (
    <Dialog title={profile.id ? `Edit ${profile.name}` : "Add a quality profile"} onClose={onClose} wide>
      <form onSubmit={act.submit(save)} noValidate>
        <div className="pair">
          <Input label="Name" value={p.name} onChange={(name) => change({ name })} error={act.fields.name} />
          <Input label="Largest file, in GB" type="number" value={size} onChange={setSize} error={act.fields.maxGB} help="Anything bigger is turned down. For shows, this is per episode." />
        </div>
        <div className="pair">
          <Choice label="Highest resolution" value={String(p.highest)} onChange={(v) => change({ highest: Number(v) })} options={sizes} error={act.fields.highest} />
          <Choice label="Lowest resolution" value={String(p.lowest)} onChange={(v) => change({ lowest: Number(v) })} options={sizes} error={act.fields.lowest} />
        </div>
        <p className="help">Releases outside these are never picked, even if nothing else is found. Within them, higher points win.</p>
        <Input label="Description" value={p.description} onChange={(description) => change({ description })} error={act.fields.description} />
        {!p.builtIn && <Choice label="Scores like" value={p.base} onChange={(base) => change({ base })} options={bases} error={act.fields.base} />}
        <Input label="Good enough at, in points" type="number" value={target} onChange={setTarget} error={act.fields.target} help="Cachearr stops looking for a better file once one scores this much." />
        <Input label="Preferred release groups" value={groups} onChange={setGroups} error={act.fields.preferred} help="Separate names with commas. Their releases get 5 extra points." />
        <fieldset>
          <legend>Rules</legend>
          <p className="help">A penalty takes points off, so a release is less likely to be picked. A block rules it out completely, so a movie could end up with no file.</p>
          {rules.length > 0 && <ul className="rules">
            {rules.map((r, n) => {
              const kind = kinds.find((k) => k.id === r.kind), bad = act.fields[`rules.${n}`];
              return (
                <li key={r.id}>
                  <select aria-label={`Rule ${n + 1}: what to look for`} value={r.kind} onChange={(e) => edit(r.id, { kind: e.target.value, value: kinds.find((k) => k.id === e.target.value)?.options[0]?.value ?? "" })}>
                    {kinds.map((k) => <option key={k.id} value={k.id}>{k.label}</option>)}
                  </select>
                  {kind?.options.length
                    ? <select aria-label={`Rule ${n + 1}: ${kind.label}`} value={r.value} onChange={(e) => edit(r.id, { value: e.target.value })}>{kind.options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}</select>
                    : <input aria-label={`Rule ${n + 1}: ${kind?.label}`} value={r.value} onChange={(e) => edit(r.id, { value: e.target.value })} aria-invalid={!!bad} spellCheck={false} autoComplete="off" />}
                  <select aria-label={`Rule ${n + 1}: what to do`} value={r.block ? "block" : "penalty"} onChange={(e) => edit(r.id, e.target.value === "block" ? { block: true } : { block: false, points: r.points || 20 })}>
                    <option value="penalty">Penalty</option><option value="block">Block</option>
                  </select>
                  {r.block ? <span /> : <input type="number" min={1} max={100} aria-label={`Rule ${n + 1}: points to take off`} value={r.points || ""} onChange={(e) => edit(r.id, { points: Number(e.target.value) })} aria-invalid={!!bad} />}
                  <button type="button" onClick={() => setRules(rules.filter((x) => x.id !== r.id))} aria-label={`Remove rule ${n + 1}`}>Remove</button>
                  {bad && <p className="problem" role="alert">{bad}</p>}
                </li>
              );
            })}
          </ul>}
          {rules.some((r) => r.block && r.kind === "source" && r.value === "Remux") && <p className="help">Some other releases are just as big as a remux. On a slow connection, lower the largest file size too.</p>}
          {act.fields.rules && <Problem>{act.fields.rules}</Problem>}
          <div className="buttons">
            <button type="button" onClick={() => add({ kind: "group", value: "", block: false, points: 20 })}>Add a rule</button>
            {common.filter((c) => !rules.some((r) => r.kind === c.rule.kind && r.value === c.rule.value)).map((c) => <button type="button" key={c.label} onClick={() => add(c.rule)}>{c.label}</button>)}
          </div>
        </fieldset>
        <p className="help">Changes apply the next time a movie is searched. Files you already have stay until something better is found.</p>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{profile.id ? "Save" : "Add profile"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}
