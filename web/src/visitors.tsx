import { useEffect, useState } from "react";
import { api, useApi } from "./api";
import { Input, Problem, useAction } from "./ui";
import { SaveLine, useUnsaved } from "./unsaved";

type View = { proxies: string[]; through: string; you: string };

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
      {data.through && <p className="note warning"><strong>You're coming in through a proxy at {data.through} that isn't named here.</strong> <button type="button" className="linklike" onClick={() => setV([v, data.through].filter(Boolean).join(", "))}>Add {data.through}</button></p>}
      <form className="narrow" onSubmit={(e) => { e.preventDefault(); void save(); }}>
        <Input label="Trusted proxies" value={v} onChange={setV} error={act.fields.proxies} placeholder="swag" help="The proxy's container name, such as swag, or its address. A container's address can change, so its name is better. Separate several with commas. Only name proxies that are yours." />
        {act.error && <Problem>{act.error}</Problem>}
        <SaveLine dirty={dirty} saved={saved} busy={act.busy} />
      </form>
      <p className="muted">Your own address, as Cachearr sees it now: {data.you}</p>
    </section>
  );
}
