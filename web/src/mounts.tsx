import { useApi, type Integration } from "./api";
import { listed } from "./words";
import { Problem } from "./ui";

export type Spread = { type: string; service: string; mount: string; with: string[]; also: string[]; files: number; waiting: number };
export type Start = { name: string; values: Record<string, string> };

// What to fill in for a Decypharr that serves only one debrid service.
export function ownDecypharr(x: Spread, saved: Integration[]): Start {
  const near = saved.find((i) => i.type === "decypharr")?.settings.mount_path ?? "/media/decypharr/torbox";
  return {
    name: `Decypharr for ${x.service}`.slice(0, 64),
    values: { url: `http://decypharr-${x.type}:8282`, mount_path: `${near.replace(/\/+[^/]*\/*$/, "")}/${x.type}`, torbox: "", [x.type]: x.type },
  };
}

// Another Decypharr has another address and folder, so the usual ones would be wrong.
export function anotherDecypharr(saved: Integration[]): Start | undefined {
  const near = saved.find((i) => i.type === "decypharr")?.settings.mount_path;
  if (near === undefined) return undefined;
  const names = saved.map((i) => i.name.toLowerCase());
  let n = 2;
  while (names.includes(`decypharr ${n}`)) n++;
  return { name: `Decypharr ${n}`, values: { url: "", mount_path: near.replace(/\/+[^/]*\/*$/, "") + "/" } };
}

// Which mount each debrid service uses, and what changes with one Decypharr for each.
export function MountUse({ saved, onOwn }: { saved: Integration[]; onOwn: (start: Start) => void }) {
  const list = useApi<Spread[]>("/api/mounts", "integrations");
  if (list.error) return <Problem>{list.error}</Problem>;
  if (!list.data || list.data.length < 2) return null;
  const shared = list.data.some((x) => x.with.length > 0);
  return (
    <section className="mount-use">
      <h2>Which Mount Each Service Uses</h2>
      <ul className="rows">{list.data.map((x) => (
        <li key={x.type}>
          <span><strong>{x.service}</strong><br /><span className="muted">
            {!x.mount ? "No mount adds to it yet." : x.with.length ? `${x.mount}, shared with ${listed(x.with)}` : `${x.mount}, on its own`}
            {x.also.length > 0 && `. ${listed(x.also)} also ${x.also.length > 1 ? "list" : "lists"} it, but isn't used for it. ${x.waiting ? "Once everything has moved, you can take" : "You can take"} it out there.`}
          </span>
          {x.waiting > 0 && <><br /><span role="status">Moving to {x.mount}: {x.files - x.waiting} of {x.files} files done. What isn't there yet is looked for again every 10 minutes.</span></>}</span>
          {x.with.length > 0 && x.type !== "torbox" && <button onClick={() => onOwn(ownDecypharr(x, saved))}>Give it its own</button>}
        </li>
      ))}</ul>
      <h3>One Decypharr or several?</h3>
      <p>Both work, and you can change it at any time. A Decypharr shows each release only once, whichever service it's on.</p>
      <ul className="bullets">
        <li><strong>One for all services</strong> is less to run. A backup is then always a different release, so its quality or subtitles can differ from the file it replaces.</li>
        <li><strong>One for each service</strong> lets a backup be the same release on another service, so nothing changes when it takes over. If one Decypharr stops, files on the others still play. Each one is another container to run and update.</li>
      </ul>
      {shared && <details><summary>How to give a service its own Decypharr</summary>
        <ol className="bullets">
          <li>Start a second Decypharr with its own settings folder and its own mount folder, next to the one you have. The README has an example.</li>
          <li>In its settings, add only that debrid service. Leave its repair and Hearsay off.</li>
          <li>Choose <strong>Give it its own</strong> above, and enter its address, token and mount folder.</li>
          <li>Cachearr then moves the paths of what's already there. Nothing is downloaded or added again. When that's finished, take the service out of the first Decypharr.</li>
        </ol>
      </details>}
    </section>
  );
}
