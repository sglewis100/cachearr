import { useRef, useState } from "react";
import { useApi } from "./api";
import { guides, orderSetting, parts, stepsFor, type EpisodeOrder, type Guide } from "./guides";
import { listed } from "./words";
import { Problem, useAction } from "./ui";

export const Rich = ({ text }: { text: string }) => <>{parts(text).map((p, n) =>
  p.kind === "code" ? <code key={n}>{p.text}</code> : p.kind === "bold" ? <strong key={n}>{p.text}</strong> : p.kind === "link" ? <a key={n} href={p.to} target="_blank" rel="noreferrer">{p.text}</a> : p.text)}</>;

// Browsers only offer their clipboard on HTTPS, and a new install rarely has that, so there's an older way too.
export function CodeBlock({ text, label }: { text: string; label: string }) {
  const [note, setNote] = useState("");
  const box = useRef<HTMLPreElement>(null);
  const copy = async () => {
    try {
      if (navigator.clipboard) await navigator.clipboard.writeText(text);
      else {
        const range = document.createRange(), sel = getSelection()!;
        range.selectNodeContents(box.current!);
        sel.removeAllRanges(); sel.addRange(range);
        if (!document.execCommand("copy")) throw new Error();
        sel.removeAllRanges();
      }
      setNote("Copied.");
    } catch { setNote("Couldn't copy. Select the text instead."); }
  };
  return (
    <div className="codeblock">
      <div><span className="muted">{label}</span><span role="status" className="muted">{note}</span><button type="button" onClick={copy}>Copy</button></div>
      <pre ref={box} tabIndex={0} aria-label={label}>{text}</pre>
    </div>
  );
}

const Steps = ({ list }: { list: string[] }) => <ol className="bullets">{list.map((s) => <li key={s}><Rich text={s} /></li>)}</ol>;

export function Instructions({ type }: { type: string }) {
  const g: Guide | undefined = guides[type];
  const { data } = useApi<{ order: EpisodeOrder }>(["plex", "emby", "jellyfin", "silo"].includes(type) ? "/api/shows/order" : "", "order");
  if (!g) return null;
  return (
    <div className="instructions">
      {g.note && <p><Rich text={g.note} /></p>}
      {g.links && <p className="links">{g.links.map(([name, to]) => <a key={to} href={to} target="_blank" rel="noreferrer">{name}</a>)}</p>}
      {(g.docker || g.volumes) && <details>
        <summary>{g.docker ? `Docker example for ${g.name}` : "Volumes to add"}</summary>
        {g.docker && <><p>Not running it yet? Add this under <code>services:</code> in your <code>compose.yaml</code>. It uses the folders in your <code>.env</code>.</p><CodeBlock label="compose.yaml" text={g.docker} /></>}
        {g.before && <><p>Before the first start:</p><Steps list={g.before} /></>}
        {g.docker && <><p>Then start it:</p><CodeBlock label="Command" text="docker compose up -d" /></>}
        {g.volumes && <><p>{g.docker ? "Already running it?" : ""} Add these to its <code>volumes</code>. Without them, titles show up but don't play.</p><CodeBlock label="volumes" text={g.volumes} /></>}
      </details>}
      <Steps list={stepsFor(type, data?.order)} />
      {g.also && <details><summary>If an indexer is behind Cloudflare</summary><Instructions type={g.also} /></details>}
      {g.careful && <Careful careful={g.careful} />}
    </div>
  );
}

const Careful = ({ careful: c }: { careful: NonNullable<Guide["careful"]> }) => (
  <div className="careful" role="note">
    <strong>Turn these off first</strong>
    <p>{c.text}</p>
    <ul className="bullets">{c.settings.map(([where, what]) => <li key={where + what}><strong>{where}:</strong> <Rich text={what} />.</li>)}</ul>
  </div>
);

type ServerSetup = { id: string; name: string; movies: boolean; shows: boolean; wide: string[]; libraries: { name: string; settings: string[] }[]; type: string; order: EpisodeOrder; orders: { name: string; order: EpisodeOrder }[]; error?: string };
const trash = "Empty trash automatically after every scan";

// What each media server says about its own libraries and risky settings. Cachearr only reads them.
export function ServerCheck() {
  const { data, error, reload } = useApi<ServerSetup[]>("/api/media-servers/setup", "integrations order");
  const act = useAction();
  if (error) return <Problem>{error}</Problem>;
  if (data && !data.length) return null;
  return (
    <section className="server-check">
      <h2>Settings Check</h2>
      <p className="muted">Cachearr reads these from each media server and never changes them.</p>
      {!data && <p role="status"><span className="spinner" aria-hidden="true" />Reading the settings.</p>}
      <ul className="rows">{data?.map((s) => {
        const heavy = s.wide.filter((x) => x !== trash), folders = [!s.movies && "movies", !s.shows && "TV shows"].filter((x) => x !== false);
        const fine = !s.error && !s.wide.length && !s.libraries.length && !s.orders.length && !folders.length;
        return (
          <li key={s.id}><div>
            <strong>{s.name}</strong>
            {s.error && <p className="problem">Couldn't read its settings. {s.error}</p>}
            {fine && <p className="status ok">Nothing risky is on, and its libraries cover your folders and use Cachearr's episode order.</p>}
            {!s.error && folders.length > 0 && <p className="note warning"><strong>No library covers your {listed(folders)} folder{folders.length > 1 ? "s" : ""} yet.</strong> Add {folders.length > 1 ? "them" : "it"} in {s.name}, at the same path as in Cachearr.</p>}
            {(heavy.length > 0 || s.libraries.length > 0) && <div className="note warning"><strong>These read whole files from your debrid service. Turn them off:</strong>
              <ul className="bullets">{heavy.map((x) => <li key={x}>{x}</li>)}{s.libraries.map((l) => <li key={l.name}>{l.name} library: {listed(l.settings)}</li>)}</ul></div>}
            {s.orders.length > 0 && <div className="note warning"><strong>{listed(s.orders.map((l) => l.name))} number{s.orders.length > 1 ? "" : "s"} episodes like {s.orders[0]!.order}, but Cachearr uses {s.order}.</strong>
              <p>Some episodes can get the wrong title or picture. <Rich text={orderSetting(s.type, s.order)} /></p></div>}
            {s.wide.includes(trash) && <p className="note warning"><strong>{trash} is on.</strong> Turn it off, or Plex can drop titles while a mount is briefly down.</p>}
          </div></li>
        );
      })}</ul>
      <div className="buttons"><button disabled={act.busy || !data} onClick={() => act.run(reload)}>{act.busy ? "Checking…" : "Check again"}</button></div>
    </section>
  );
}
