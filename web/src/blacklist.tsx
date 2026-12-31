import { useEffect, useState } from "react";
import { api, useApi } from "./api";
import { Choice, Confirm, follow, Input, moment, Problem, useAction } from "./ui";

type Avoided = { service: string; hash: string; title: string; reason: string; until: number; strikes: number; kind: "now" | "wrong" | "good"; at: number; for: string };
const days = (n: number) => `${n} ${n === 1 ? "day" : "days"}`;

type Page = { others: boolean; counts: Record<Avoided["kind"], number>; total: number; items: Avoided[]; waits: number[] };
const services: Record<string, string> = { "*": "any service", torbox: "TorBox", realdebrid: "Real-Debrid", alldebrid: "AllDebrid", usenet: "Usenet" };

// Why a release is left alone, and for how long. A service that refuses one says nothing about the others.
export function why(a: Pick<Avoided, "service" | "reason" | "until" | "kind">, others: boolean): string {
  const service = services[a.service] ?? a.service;
  if (a.kind === "wrong") return a.reason;
  if (a.until) return `${a.reason} Not used on ${service} until ${moment(a.until)}.`;
  const refused = /doesn't allow this release\.$/.test(a.reason);
  return `${refused ? `${service} doesn't allow this release, so Cachearr won't try it there again.` : `${a.reason} Never used on ${service} again.`}${others && a.service !== "usenet" && a.service !== "*" ? " Your other services can still use it." : ""}`;
}

export function Blacklist({ go }: { go: (p: string) => void }) {
  const [text, setText] = useState("");
  const [query, setQuery] = useState("");
  const [kind, setKind] = useState("open");
  const [older, setOlder] = useState<Avoided[]>([]); // what "Show more" brought
  const [allow, setAllow] = useState<Avoided>();
  const [done, setDone] = useState("");
  const more = useAction();
  useEffect(() => { const t = setTimeout(() => setQuery(text.trim()), 250); return () => clearTimeout(t); }, [text]);
  const path = `/api/blacklist?kind=${kind}&q=${encodeURIComponent(query)}`;
  const { data, error, reload } = useApi<Page>(path, "health");
  useEffect(() => setOlder([]), [data]);
  const list = [...(data?.items ?? []), ...older], c = data?.counts;
  const n = (x?: number) => (x === undefined ? "" : ` (${x.toLocaleString()})`);
  return (
    <>
      <header className="head"><div><h1>Blacklist</h1><p>Releases that Cachearr leaves alone, and why.</p></div></header>
      <details className="explain"><summary>How releases get here</summary><ul className="bullets">
        <li><strong>It failed.</strong> A release whose file can't be read isn't used for {days(data?.waits[0] ?? 1)}. After a second failure that's {days(data?.waits[1] ?? 3)}, and after a third, {days(data?.waits[2] ?? 180)}.</li>
        <li><strong>Someone reported it as wrong.</strong> It's never used for that movie or episode again, unless you allow it here.</li>
        <li><strong>A service refused or removed it.</strong> Cachearr never adds it to that service again, which keeps your account in good standing. This can't be changed.</li>
      </ul></details>
      <section className="browse" aria-label="Search and filter the blacklist"><div className="filters roomy">
        <Input label="Search" type="search" most={250} value={text} onChange={setText} />
        <Choice label="Show" value={kind} onChange={setKind} options={[{ value: "open", label: `Failed or reported as wrong${n(c && c.now + c.wrong)}` }, { value: "now", label: `Only failed${n(c?.now)}` }, { value: "wrong", label: `Only reported as wrong${n(c?.wrong)}` }, { value: "good", label: `Refused or removed by a service${n(c?.good)}` }, { value: "", label: `Everything${n(c && c.now + c.wrong + c.good)}` }]} />
      </div></section>
      {error && <Problem>{error}</Problem>}
      <p role="status" className={done ? "status ok" : "muted"}>{done || (data && (data.total ? `${data.total.toLocaleString()} ${data.total === 1 ? "release" : "releases"}` : query ? "Nothing matches." : "Nothing here right now."))}</p>
      {list.length > 0 && <ul className="rows">{list.map((a, n) => (
        <li key={`${a.service} ${a.hash} ${a.for} ${a.reason} ${n}`}><span><strong className="release">{a.title}</strong><br /><span className="muted">{why(a, !!data?.others)}{a.at > 0 && ` Since ${moment(a.at)}.`}{a.for && <> <a href={`/${a.for}`} onClick={follow(`/${a.for}`, go)}>Open the title</a></>}</span></span>
          {a.kind !== "good" && <button aria-label={`Allow ${a.title}`} onClick={() => { setDone(""); setAllow(a); }}>Allow again</button>}</li>
      ))}</ul>}
      {more.error && <Problem>{more.error}</Problem>}
      {data && list.length < data.total && <button className="after" disabled={more.busy} onClick={() => more.run(async () => { const p = await api<Page>("GET", `${path}&skip=${list.length}`); setOlder([...older, ...p.items]); })}>{more.busy ? "Loading…" : "Show more"}</button>}
      {allow && <Confirm title="Allow this release again?" text={allow.kind === "wrong" ? `${allow.title} may be chosen again for everything it was reported for.` : `${allow.title} may be chosen again from the next search, and its earlier failures are forgotten.`} action="Allow it" plain
        onConfirm={async () => { await api("POST", "/api/blacklist/allow", { service: allow.service, hash: allow.hash }); setDone(`Allowed again: ${allow.title}`); await reload(); }} onClose={() => setAllow(undefined)} />}
    </>
  );
}
