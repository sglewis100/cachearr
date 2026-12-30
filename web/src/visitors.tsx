import { useEffect, useState } from "react";
import { api, useApi } from "./api";
import { Choice, Input, Problem, useAction } from "./ui";
import { SaveLine, useUnsaved } from "./unsaved";

type View = { proxies: string[]; through: string; you: string };

export type ReachView = { api: "everywhere" | "lan" | "off"; mcp: "everywhere" | "lan" | "off" };
const from = [{ value: "everywhere", label: "On (Everywhere)" }, { value: "lan", label: "On (LAN Only)" }, { value: "off", label: "Off" }];

// Where other apps may connect from, for the API and the MCP server apart.
export function Reach() {
  const { data, error, reload } = useApi<ReachView>("/api/settings/reach");
  const [v, setV] = useState<ReachView>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  useEffect(() => { if (data) setV(data); }, [data]);
  const dirty = !!v && !!data && (v.api !== data.api || v.mcp !== data.mcp);
  const save = () => act.run(async () => { await api("PUT", "/api/settings/reach", v); setSaved(true); await reload(); });
  useUnsaved(dirty, save);
  if (!v) return error ? <Problem>{error}</Problem> : null;
  return (
    <section className="after-list">
      <h2>API and MCP</h2>
      <p className="muted">Where other apps can use Cachearr from. They always need an API key as well, which each person makes in My Profile. Your own pages in a browser and Bazarr aren't affected.</p>
      <form className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <Choice label="API, for scripts and dashboards" value={v.api} onChange={(x) => setV({ ...v, api: x as ReachView["api"] })} options={from} error={act.fields.api} />
        <Choice label="MCP server, for AI apps" value={v.mcp} onChange={(x) => setV({ ...v, mcp: x as ReachView["mcp"] })} options={from} error={act.fields.mcp} />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
      <details><summary>What counts as LAN</summary>
        <p>Addresses that only exist on private networks: 192.168.x.x, 10.x.x.x and 172.16.x.x to 172.31.x.x, their IPv6 counterparts, and the server itself. Tailscale's own addresses (100.x.x.x) don't count.</p>
        <p>Visitors who come through a reverse proxy only count if the proxy is named below, because Cachearr can't tell where they are otherwise. On doesn't open Cachearr to the internet by itself: your router or proxy decides that.</p>
      </details>
    </section>
  );
}

// Which reverse proxies are believed about who's visiting, so wrong passwords count against the right person.
export function TrustedProxies() {
  const { data, error, reload } = useApi<View>("/api/settings/proxies");
  const [v, setV] = useState("");
  const [kept, setKept] = useState("");
  const [saved, setSaved] = useState(false);
  const act = useAction();
  useEffect(() => { if (data) { setV(data.proxies.join(", ")); setKept(data.proxies.join(", ")); } }, [data]);
  const dirty = v !== kept;
  const save = () => act.run(async () => { await api("PUT", "/api/settings/proxies", { proxies: v.split(/[\s,]+/).filter(Boolean) }); setSaved(true); await reload(); });
  useUnsaved(dirty, save);
  if (!data) return error ? <Problem>{error}</Problem> : null;
  return (
    <section className="after-list">
      <h2>Reverse Proxy</h2>
      <p className="muted">Cachearr slows down anyone who keeps entering wrong passwords, by their address. Behind a reverse proxy such as SWAG or Traefik, everyone seems to have the proxy's address, so one person's mistakes slow down everybody. Name your proxy here, and Cachearr counts by each visitor's own address. Leave it empty if you don't use one.</p>
      {data.through && <p className="note warning"><strong>You're coming in through a proxy at {data.through} that isn't named here.</strong> Until it is, a stranger who keeps guessing passwords can keep everyone from signing in. <button type="button" className="linklike" onClick={() => setV([v, data.through].filter(Boolean).join(", "))}>Add {data.through}</button></p>}
      <form className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <Input label="Trusted proxies" value={v} onChange={setV} error={act.fields.proxies} placeholder="swag" help="The proxy's container name, such as swag, or its address. A container's address can change, so its name is better. Separate several with commas. Only name proxies that are yours." />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
      <p className="muted">Your own address, as Cachearr sees it now: {data.you}</p>
    </section>
  );
}
