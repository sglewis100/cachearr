import { useState } from "react";
import { api, useApi } from "./api";
import { Confirm, Problem } from "./ui";

type Link = { key: string; movies: string; shows: string };

// What to enter in Bazarr. It can only read a library from Radarr and Sonarr, so Cachearr answers as both.
export function ConnectBazarr() {
  const { data, error, reload } = useApi<Link>("/api/bazarr");
  const [shown, setShown] = useState(false);
  const [asking, setAsking] = useState(false);
  if (error) return <Problem>{error}</Problem>;
  if (!data) return null;
  const port = location.port || (location.protocol === "https:" ? "443" : "80");
  return (
    <div className="connect">
      <h3>Connect Bazarr to Cachearr</h3>
      <ol>
        <li><p>Give Bazarr's container the same paths that Cachearr has: <code>{data.movies}</code> and <code>{data.shows}</code>, both writable because subtitles are saved beside each video, and your debrid mount, which can be read-only.</p></li>
        <li>
          <p>In Bazarr, turn on <strong>Radarr</strong> for movies and <strong>Sonarr</strong> for TV shows under Settings, and enter these. Cachearr answers in their place.</p>
          <dl>
            <div><dt>Address</dt><dd><code>{location.hostname}</code>, or <code>cachearr</code> if both are on the same Docker network</dd></div>
            <div><dt>Port</dt><dd><code>{port}</code>, or <code>8484</code> on the same Docker network</dd></div>
            <div><dt>Base URL</dt><dd><code>radarr</code> on the Radarr page, <code>sonarr</code> on the Sonarr page. Bazarr adds the slash in front itself.</dd></div>
            <div><dt>API key</dt><dd>{shown ? <code>{data.key}</code> : <button onClick={() => setShown(true)}>Show key</button>}</dd></div>
          </dl>
        </li>
        <li><p>In Bazarr, choose your languages and subtitle providers. New files are then picked up within seconds.</p></li>
      </ol>
      <p className="help">Bazarr can follow only one Radarr and one Sonarr. If yours already follows real ones, run a second Bazarr for Cachearr.</p>
      <div className="buttons"><button onClick={() => setAsking(true)}>Replace key</button></div>
      {asking && <Confirm plain title="Replace the key?" text="Bazarr loses access until you enter the new key on both its Radarr and Sonarr pages." action="Replace key" onConfirm={async () => { await api("POST", "/api/bazarr/key"); await reload(); setShown(true); }} onClose={() => setAsking(false)} />}
    </div>
  );
}
