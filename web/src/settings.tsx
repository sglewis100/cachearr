import { useEffect, useState } from "react";
import { api, message, useApi, type HomeBlock, type LibrarySettings, type Status } from "./api";
import { AppearancePicker } from "./pages";
import { RequestSettings } from "./requests";
import { Quality } from "./movies";
import { Profiles } from "./profiles";
import { Choice, Input, PathInput, Problem, Tabs, useAction } from "./ui";
import type { Appearance } from "./skins";
import { same, SaveLine, useUnsaved } from "./unsaved";

const tabs = [
  { path: "/settings", name: "Library" }, { path: "/settings/services", name: "Services" }, { path: "/settings/users", name: "Users" },
  { path: "/settings/profiles", name: "Quality Profiles" }, { path: "/settings/requests", name: "Requests" },
  { path: "/settings/home", name: "Home" }, { path: "/settings/theme", name: "Theme" }, { path: "/settings/links", name: "Links" },
];

const tabOf = (path: string) => tabs.find((t) => t.path === path || (t.path !== "/settings" && path.startsWith(t.path + "/")))?.path ?? "/settings";

// Services and Users are tabs too, each with a component of its own.
export const SettingsTop = ({ path, go }: { path: string; go: (p: string) => void }) => (
  <>
    <header className="head"><div><h1>Settings</h1></div></header>
    <Tabs label="Settings" tabs={tabs} now={tabOf(path)} go={go} />
  </>
);

export function Settings({ path, status, onStatus }: { path: string; status: Status; onStatus: (s: Status) => void }) {
  const now = tabOf(path);
  return (
    <>
      {now === "/settings" && <Library />}
      {now === "/settings/profiles" && <Profiles />}
      {now === "/settings/requests" && <RequestSettings />}
      {now === "/settings/links" && <Address />}
      {now === "/settings/home" && <HomeLayout />}
      {now === "/settings/theme" && <Theme {...{ status, onStatus }} />}
    </>
  );
}

type Values = Omit<LibrarySettings, "missing" | "missingShows">;
const values = ({ missing: _, missingShows: _s, ...rest }: LibrarySettings): Values => rest;

function Library() {
  const { data, error, reload } = useApi<LibrarySettings>("/api/settings/library", "profiles");
  const [v, setV] = useState<Values>();
  const [kept, setKept] = useState<Values>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  useEffect(() => { if (data && !v) { setV(values(data)); setKept(values(data)); } }, [data]);
  // Deleting the profile for new movies gives them another one.
  useEffect(() => { if (data) { const set = (x?: Values) => x && { ...x, profile: data.profile }; setV(set); setKept(set); } }, [data?.profile]);
  const dirty = !!v && !same(v, kept);
  const save = () => act.run(async () => { const x = values(await api<LibrarySettings>("PUT", "/api/settings/library", v)); setV(x); setKept(x); setSaved(true); await reload(); });
  useUnsaved(dirty, save);
  if (!v) return error ? <Problem>{error}</Problem> : null;
  const beside = v.folder.replace(/[^/]+$/, "shows");
  const change = (x: Partial<Values>) => setV({ ...v, ...x });
  return (
    <section>
      <h2>Library</h2>
      <form className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <PathInput label="Movies folder" value={v.folder} onChange={(folder) => change({ folder })} error={act.fields.folder} help="Where Cachearr puts its links, usually /library/movies. Your media server must see it at this same path. Don't use a folder that Radarr manages." />
        <PathInput label="Shows folder" value={v.shows} onChange={(shows) => change({ shows })} error={act.fields.shows} help="Where links for TV shows go. Your media server needs a TV library that covers this folder. Leave it empty if you only want movies, and don't use one that Sonarr manages." />
        {!v.shows && v.folder && beside !== v.folder && <button type="button" onClick={() => change({ shows: beside })}>Use {beside}</button>}
        <Quality value={v.profile} onChange={(profile) => change({ profile })} error={act.fields.profile} />
        <Choice label="Start looking for new movies" value={v.available} onChange={(available) => change({ available: available as LibrarySettings["available"] })} error={act.fields.available}
          options={[{ value: "digital", label: "When they're out to stream or buy (recommended)" }, { value: "physical", label: "When they're out on disc" }, { value: "cinema", label: "As soon as they're in theaters" }]} />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
    </section>
  );
}

const blocks: Record<string, [string, string]> = {
  playing: ["Now Playing", "What's playing on your media servers. Shown to people who can manage the library."],
  coming: ["Coming Up", "The next episodes of your shows."],
  services: ["Service Health", "Whether each service works. Shown to admins."],
  library: ["Library Statistics", "Counts and charts for movies and TV shows."],
};

// What Home shows, and in which order.
function HomeLayout() {
  const { data, error, reload } = useApi<HomeBlock[]>("/api/settings/home");
  const [mine, setMine] = useState<HomeBlock[]>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const list = mine ?? data;
  const save = async (next: HomeBlock[]) => {
    setMine(next); // show it at once, and go back if saving fails
    setSaved(false);
    if (await act.run(() => api("PUT", "/api/settings/home", next))) setSaved(true); else { setMine(undefined); void reload(); }
  };
  const move = (from: number, by: number) => { const next = [...list!]; next.splice(from + by, 0, ...next.splice(from, 1)); void save(next); };
  return (
    <section>
      <h2>Home</h2>
      <p className="muted">Choose what Home shows, and in which order. This is the same for everyone. Anything that needs attention always stays at the top.</p>
      {error && <Problem>{error}</Problem>}
      {list && <ol className="rows arrange">{list.map((b, n) => {
        const [name, about] = blocks[b.id] ?? [b.id, ""];
        return (
          <li key={b.id}>
            <label className="check"><input type="checkbox" checked={b.on} disabled={act.busy} onChange={() => save(list.map((x) => (x === b ? { ...b, on: !b.on } : x)))} /><span><strong>{name}</strong><br /><span className="muted">{about}</span></span></label>
            <div className="buttons"><button disabled={act.busy || n === 0} aria-label={`Move ${name} up`} onClick={() => move(n, -1)}>Up</button><button disabled={act.busy || n === list.length - 1} aria-label={`Move ${name} down`} onClick={() => move(n, 1)}>Down</button></div>
          </li>
        );
      })}</ol>}
      <p role="status">{act.busy ? <><span className="spinner" aria-hidden="true" />Saving.</> : saved && "Saved."}</p>
      {act.error && <Problem>{act.error}</Problem>}
    </section>
  );
}

// The look of the sign-in page, and of Cachearr for people who haven't chosen their own.
function Theme({ status, onStatus }: { status: Status; onStatus: (s: Status) => void }) {
  const [state, setState] = useState<{ saving?: boolean; error?: string }>();
  const pick = async (a: Appearance) => {
    setState({ saving: true });
    try { onStatus({ ...status, appearance: await api("PUT", "/api/settings/appearance", a) }); setState({}); } catch (e) { setState({ error: message(e) }); }
  };
  return (
    <section>
      <h2>Default Theme</h2>
      <p className="muted">Used on the sign-in page, and for people who haven't chosen their own. Your own theme is in My Profile. Auto follows each person's device.</p>
      <AppearancePicker legend="Default theme" value={status.appearance} onChange={pick} />
      <p role="status">{state?.saving ? <><span className="spinner" aria-hidden="true" />Saving.</> : state && !state.error && "Saved."}</p>
      {state?.error && <Problem>{state.error}</Problem>}
    </section>
  );
}

// Where people open Cachearr, so messages can link to it.
function Address() {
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
