import { useEffect, useState } from "react";
import { api, useApi, type LibrarySettings } from "./api";
import { RequestSettings } from "./requests";
import { Quality } from "./movies";
import { Profiles } from "./profiles";
import { Choice, Input, Problem, useAction } from "./ui";

export function Settings() {
  const { data, error, reload } = useApi<LibrarySettings>("/api/settings/library", "profiles");
  const [v, setV] = useState<Omit<LibrarySettings, "missing" | "missingShows">>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  useEffect(() => { if (data && !v) { const { missing: _, missingShows: _s, ...rest } = data; setV(rest); } }, [data]);
  // Deleting the profile for new movies gives them another one.
  useEffect(() => { if (data) setV((v) => v && { ...v, profile: data.profile }); }, [data?.profile]);
  if (!v) return error ? <Problem>{error}</Problem> : null;
  const beside = v.folder.replace(/[^/]+$/, "shows");
  const change = (x: Partial<LibrarySettings>) => { setV({ ...v, ...x }); setSaved(false); };
  return (
    <>
      <header className="head"><div><h1>Settings</h1></div></header>
      <section>
        <h2>Library</h2>
        <form className="narrow" onSubmit={act.submit(async () => { setV(await api("PUT", "/api/settings/library", v)); setSaved(true); await reload(); })}>
          <Input label="Movies folder" value={v.folder} onChange={(folder) => change({ folder })} error={act.fields.folder} help="Where Cachearr puts its links, usually /library/movies. Your media server must see it at this same path. Don't use a folder that Radarr manages." />
          <Input label="Shows folder" value={v.shows} onChange={(shows) => change({ shows })} error={act.fields.shows} help="Where links for TV shows go. Your media server needs a TV library that covers this folder. Leave it empty if you only want movies, and don't use one that Sonarr manages." />
          {!v.shows && v.folder && beside !== v.folder && <button type="button" onClick={() => change({ shows: beside })}>Use {beside}</button>}
          <Quality value={v.profile} onChange={(profile) => change({ profile })} error={act.fields.profile} />
          <Choice label="Start looking for new movies" value={v.available} onChange={(available) => change({ available: available as LibrarySettings["available"] })} error={act.fields.available}
            options={[{ value: "digital", label: "When they're out to stream or buy (recommended)" }, { value: "physical", label: "When they're out on disc" }, { value: "cinema", label: "As soon as they're in theaters" }]} />
          {act.error && <Problem>{act.error}</Problem>}
          <button type="submit" className="primary" disabled={act.busy}>Save</button>
          <p role="status" className="muted">{saved && "Saved."}</p>
        </form>
      </section>
      <Profiles />
      <RequestSettings />
      <Address />
    </>
  );
}

// Where people open Cachearr, so messages can link to it.
function Address() {
  const { data, error } = useApi<{ address: string }>("/api/settings/address");
  const [address, setAddress] = useState<string>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  const value = address ?? data?.address;
  return (
    <section>
      <h2>Links in notifications</h2>
      {error && <Problem>{error}</Problem>}
      {value !== undefined && <form className="narrow" noValidate onSubmit={act.submit(async () => { setAddress((await api<{ address: string }>("PUT", "/api/settings/address", { address: value })).address); setSaved(true); })}>
        <Input label="Cachearr's address" value={value} onChange={(v) => { setAddress(v); setSaved(false); }} error={act.fields.address} help={<>What people type to open Cachearr, such as https://cachearr.example.com. Leave it empty for messages without links.{!value && <> This page is open at {location.origin}.</>}</>} />
        {act.error && <Problem>{act.error}</Problem>}
        <button type="submit" className="primary" disabled={act.busy}>Save</button>
        <p role="status" className="muted">{saved && "Saved."}</p>
      </form>}
    </section>
  );
}
