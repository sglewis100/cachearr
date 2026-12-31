import { useEffect, useState } from "react";
import { api, message, useApi, type HomeBlock, type LibrarySettings, type Status } from "./api";
import { AppearancePicker } from "./pages";
import { Blocks } from "./home";
import { ListSettings } from "./lists";
import { SportSettings } from "./sportsettings";
import { TimingSettings } from "./timing";
import { RequestSettings } from "./requests";
import { Quality } from "./movies";
import { Naming } from "./naming";
import { Profiles } from "./profiles";
import { AppBackups } from "./appbackups";
import { Import } from "./imports";
import { Check, Choice, follow, PathInput, Problem, Tabs, useAction } from "./ui";
import type { Appearance } from "./skins";
import { same, SaveLine, useUnsaved } from "./unsaved";

const tabs = [
  { path: "/settings", name: "Library" }, { path: "/settings/sports", name: "Sports" }, { path: "/settings/services", name: "Services" }, { path: "/settings/users", name: "Users" },
  { path: "/settings/profiles", name: "Quality Profiles" }, { path: "/settings/naming", name: "Naming" }, { path: "/settings/requests", name: "Requests" },
  { path: "/settings/import", name: "Import" }, { path: "/settings/backups", name: "App Backups" }, { path: "/settings/home", name: "Home" }, { path: "/settings/lists", name: "Lists" }, { path: "/settings/theme", name: "Theme" }, { path: "/settings/timing", name: "Timing" },
];

const tabOf = (path: string) => tabs.find((t) => t.path === path || (t.path !== "/settings" && path.startsWith(t.path + "/")))?.path ?? "/settings";

// Services and Users are tabs too, each with a component of its own.
export const SettingsTop = ({ path, go }: { path: string; go: (p: string) => void }) => {
  const sports = useApi<LibrarySettings>("/api/settings/library", "integrations").data?.sportsOn;
  return (
    <>
      <header className="head"><div><h1>Settings</h1></div></header>
      <Tabs label="Settings" tabs={tabs.filter((t) => sports || t.path !== "/settings/sports")} now={tabOf(path)} go={go} />
    </>
  );
};

export function Settings({ path, status, onStatus, go }: { path: string; status: Status; onStatus: (s: Status) => void; go: (p: string) => void }) {
  const now = tabOf(path);
  return (
    <>
      {now === "/settings" && <><Library /><section><h2>Setup Wizard</h2><p className="muted">Goes through every service again, with instructions for each. What you have now stays.</p><button onClick={() => go("/wizard")}>Open the setup wizard</button></section></>}
      {now === "/settings/sports" && <SportsTab go={go} />}
      {now === "/settings/profiles" && <Profiles />}
      {now === "/settings/naming" && <Naming />}
      {now === "/settings/requests" && <RequestSettings />}
      {now === "/settings/import" && <Import go={go} />}
      {now === "/settings/backups" && <AppBackups go={go} />}
      {now === "/settings/home" && <HomeLayout go={go} />}
      {now === "/settings/timing" && <TimingSettings />}
      {now === "/settings/lists" && <ListSettings go={go} />}
      {now === "/settings/theme" && <Theme {...{ status, onStatus, go }} />}
    </>
  );
}

function SportsTab({ go }: { go: (p: string) => void }) {
  const { data } = useApi<LibrarySettings>("/api/settings/library", "integrations");
  return !data ? null : data.sportsOn ? <SportSettings folder={data.sports} /> : <section><h2>Sports Are Off</h2><p>Turn on Enable Sports under Library.</p><button onClick={() => go("/settings")}>Open Library</button></section>;
}

type Values = Omit<LibrarySettings, "missing" | "missingShows" | "missingSports">;
const values = ({ missing: _, missingShows: _s, missingSports: _p, ...rest }: LibrarySettings): Values => rest;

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
        <div><Check label="Enable Sports (experimental)" checked={v.sportsOn} onChange={(sportsOn) => change({ sportsOn, sports: v.sports || (sportsOn ? v.folder.replace(/[^/]+$/, "sports") : "") })} /><p className="help">Adds sports to Library, Home, Calendar, Watch History and these settings. Turning it off hides them again. Nothing you have is deleted.</p></div>
        {v.sportsOn && <PathInput label="Sports folder" value={v.sports} onChange={(sports) => change({ sports })} error={act.fields.sports} help="Where links for sports go. It has to be separate from movies and shows, because sports bring their own pictures and details." />}
        <Quality value={v.profile} onChange={(profile) => change({ profile })} error={act.fields.profile} />
        <Choice label="Start looking for new movies" value={v.available} onChange={(available) => change({ available: available as LibrarySettings["available"] })} error={act.fields.available}
          options={[{ value: "digital", label: "When they're out to stream or buy (recommended)" }, { value: "physical", label: "When they're out on disc" }, { value: "cinema", label: "As soon as they're in theaters" }]} />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
    </section>
  );
}

function HomeLayout({ go }: { go: (p: string) => void }) {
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
  return (
    <section>
      <h2>Default Home</h2>
      <p className="muted">What Home shows, and in which order, for people who haven't chosen their own. Your own Home is in <a href="/profile/home" onClick={follow("/profile/home", go)}>My Profile</a>. Anything that needs attention always stays at the top.</p>
      {error && <Problem>{error}</Problem>}
      {list && <Blocks list={list} busy={act.busy} onChange={(l) => void save(l)} />}
      <p role="status">{act.busy ? <><span className="spinner" aria-hidden="true" />Saving.</> : saved && "Saved."}</p>
      {act.error && <Problem>{act.error}</Problem>}
    </section>
  );
}

// The look of the sign-in page, and of Cachearr for people who haven't chosen their own.
function Theme({ status, onStatus, go }: { status: Status; onStatus: (s: Status) => void; go: (p: string) => void }) {
  const [state, setState] = useState<{ saving?: boolean; error?: string }>();
  const pick = async (a: Appearance) => {
    setState({ saving: true });
    try { await api("PUT", "/api/settings/appearance", a); onStatus(await api<Status>("GET", "/api/status")); setState({}); } catch (e) { setState({ error: message(e) }); }
  };
  return (
    <section>
      <h2>Default Theme</h2>
      <p className="muted">Used on the sign-in page, and for people who haven't chosen their own. Your own theme is in My Profile. Auto follows each person's device. To use a skin of your own here, make it in <a href="/profile/theme" onClick={follow("/profile/theme", go)}>My Profile</a> and share it with everyone.</p>
      <AppearancePicker legend="Default theme" value={status.appearance} onChange={pick} />
      <p role="status">{state?.saving ? <><span className="spinner" aria-hidden="true" />Saving.</> : state && !state.error && "Saved."}</p>
      {state?.error && <Problem>{state.error}</Problem>}
    </section>
  );
}
