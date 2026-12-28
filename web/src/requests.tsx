import { useEffect, useState } from "react";
import { api, useApi, type LibrarySettings, type User } from "./api";
import { can, Poster, Quality, type Info } from "./movies";
import { amounts } from "./shows";
import { person, requestState } from "./words";
import { Check, Choice, Dialog, Input, moment, Problem, useAction } from "./ui";

export type Kind = "movie" | "show";
export type Request = { id: string; kind: Kind; tmdbId: number; title: string; year: number; poster: string; get: string; status: "pending" | "approved" | "declined"; state: "" | "ready" | "looking" | "waiting" | "removed"; reason: string; titleId: string; createdAt: number; decidedAt: number; decidedBy: string; username: string; name: string; mine: boolean };
export type RequestPage = { list: Request[]; limit: number; used: number; auto: boolean };

const nouns = { movie: "movie", show: "show" };
const full = (r: { title: string; year: number }) => (r.year ? `${r.title} (${r.year})` : r.title);

export function Requests({ me, go }: { me: User; go: (p: string) => void }) {
  const { data, error, reload } = useApi<RequestPage>("/api/requests", "requests");
  const [asking, setAsking] = useState(false);
  const [open, setOpen] = useState<{ what: "approve" | "decline" | "withdraw"; r: Request }>();
  const [all, setAll] = useState(false);
  const approver = can(me, "requests.approve");
  const pending = data?.list.filter((r) => r.status === "pending") ?? [], done = data?.list.filter((r) => r.status !== "pending") ?? [];
  // How titles are getting on changes without a hint of its own.
  useEffect(() => { const t = setInterval(() => void reload(), 30_000); return () => clearInterval(t); }, [reload]);
  const row = (r: Request) => {
    const [text, tone] = requestState(r);
    return (
      <li key={r.id}>
        <Poster info={r} size="w185" />
        <div>
          <strong>{full(r)}</strong> <span className="muted">{r.kind === "show" ? "TV show" : "Movie"}</span>
          <p className="muted">{approver && `${r.mine ? "You" : person(r.username, r.name)}, `}{moment(r.createdAt)}{r.kind === "show" && `. ${amounts.find((a) => a.value === r.get)?.label ?? ""}`}</p>
          <p><span className={`status ${tone}`}>{text}</span>{r.status === "declined" && r.reason && <> {r.reason}</>}</p>
        </div>
        <div className="buttons">
          {r.status === "pending" && approver && <><button className="primary" aria-label={`Approve ${r.title}`} onClick={() => setOpen({ what: "approve", r })}>Approve</button><button aria-label={`Decline ${r.title}`} onClick={() => setOpen({ what: "decline", r })}>Decline</button></>}
          {r.status === "pending" && r.mine && <button aria-label={`Take back ${r.title}`} onClick={() => setOpen({ what: "withdraw", r })}>Take back</button>}
          {r.status === "approved" && r.state !== "removed" && <button aria-label={`Open ${r.title}`} onClick={() => go(`/${r.kind}s/${r.titleId}`)}>Open</button>}
        </div>
      </li>
    );
  };
  const close = () => { setOpen(undefined); void reload(); };
  return (
    <>
      <header className="head"><div><h1>Requests</h1>{data && data.limit > 0 && <p>You've used {data.used} of your {data.limit} requests for this week.</p>}</div>{data && <button className={approver ? undefined : "primary"} onClick={() => setAsking(true)}>Request a title</button>}</header>
      {error && <Problem>{error}</Problem>}
      {data?.list.length === 0 && <div className="empty"><h2>No requests yet</h2><p>{approver ? "When someone requests a movie or show, you can approve or decline it here." : "Ask for a movie or show, and you'll see here when it's ready to watch."}</p></div>}
      {pending.length > 0 && <section><h2>Waiting for approval</h2><ul className="requests">{pending.map(row)}</ul></section>}
      {done.length > 0 && <section><h2>{approver ? "Decided" : "Answered"}</h2><ul className="requests">{(all ? done : done.slice(0, 10)).map(row)}</ul>{!all && done.length > 10 && <button onClick={() => setAll(true)}>Show all {done.length}</button>}</section>}
      {asking && <Ask go={go} onClose={() => { setAsking(false); void reload(); }} />}
      {open?.what === "approve" && <Approve r={open.r} onClose={close} />}
      {open?.what === "decline" && <Decline r={open.r} onClose={close} />}
      {open?.what === "withdraw" && <Withdraw r={open.r} onClose={close} />}
    </>
  );
}

function Approve({ r, onClose }: { r: Request; onClose: () => void }) {
  const set = useApi<LibrarySettings>("/api/settings/library");
  const [profile, setProfile] = useState<string>();
  const [get, setGet] = useState(r.get);
  const act = useAction();
  const value = profile ?? set.data?.profile;
  return (
    <Dialog title={`Approve ${full(r)}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => { await api("POST", `/api/requests/${r.id}/approve`, { profile: value, get }); onClose(); })}>
        <p>Cachearr adds it to the library and starts looking.</p>
        {r.kind === "show" && <Choice label="Episodes to get" value={get} onChange={setGet} options={amounts} error={act.fields.get} />}
        {value && <Quality value={value} onChange={setProfile} error={act.fields.profile} />}
        {(act.error || set.error) && <Problem>{act.error || set.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy || !value}>{act.busy ? "Adding…" : "Approve"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

function Decline({ r, onClose }: { r: Request; onClose: () => void }) {
  const [reason, setReason] = useState("");
  const act = useAction();
  return (
    <Dialog title={`Decline ${full(r)}?`} onClose={onClose}>
      <form onSubmit={act.submit(async () => { await api("POST", `/api/requests/${r.id}/decline`, { reason }); onClose(); })}>
        <Input label="Reason" value={reason} onChange={setReason} error={act.fields.reason} help={r.mine ? "Optional." : `Optional. ${r.name || r.username} will see it.`} autoFocus />
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="danger" disabled={act.busy}>Decline</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

function Withdraw({ r, onClose }: { r: Request; onClose: () => void }) {
  const act = useAction();
  return (
    <Dialog title={`Take back your request for ${full(r)}?`} onClose={onClose}>
      <p>You can request it again later.</p>
      {act.error && <Problem>{act.error}</Problem>}
      <div className="buttons"><button className="danger" disabled={act.busy} onClick={async () => { if (await act.run(() => api("DELETE", `/api/requests/${r.id}`))) onClose(); }}>Take back</button><button onClick={onClose}>Cancel</button></div>
    </Dialog>
  );
}

// Finds a title and asks for it. With pick, the title is already chosen.
export function Ask({ kind: only, pick, go, onClose }: { kind?: Kind; pick?: Info; go: (p: string) => void; onClose: () => void }) {
  const [kind, setKind] = useState<Kind>(only ?? "movie");
  const [q, setQ] = useState("");
  const [found, setFound] = useState<(Info & { id?: string })[]>();
  const [picked, setPicked] = useState(pick);
  const [get, setGet] = useState("all");
  const [made, setMade] = useState<Request>();
  const act = useAction();
  if (made)
    return (
      <Dialog key="made" title={made.status === "approved" ? `${made.title} is approved` : `You requested ${made.title}`} onClose={onClose}>
        <p role="status">{made.status === "approved" ? "Cachearr is looking for it now." : "It's waiting for approval."} You can follow it on the Requests page.</p>
        <div className="buttons"><button className="primary" autoFocus onClick={onClose}>Close</button></div>
      </Dialog>
    );
  if (picked)
    return (
      <Dialog key="pick" title={`Request ${picked.title}?`} onClose={onClose}>
        <form onSubmit={act.submit(async () => setMade(await api<Request>("POST", "/api/requests", { kind, tmdbId: picked.tmdbId, get: kind === "show" ? get : "" })))}>
          <div className="picked"><Poster info={picked} size="w185" /><div><strong>{full(picked)}</strong><p className="muted">{picked.overview}</p></div></div>
          {kind === "show" && <Choice label="Episodes to get" value={get} onChange={setGet} options={amounts} error={act.fields.get} />}
          {act.error && <Problem>{act.error}</Problem>}
          <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Sending…" : "Request it"}</button><button type="button" onClick={() => (pick ? onClose() : setPicked(undefined))}>{pick ? "Cancel" : "Back"}</button></div>
        </form>
      </Dialog>
    );
  return (
    <Dialog key="find" title={only ? `Request a ${nouns[only]}` : "Request a title"} onClose={onClose}>
      <form onSubmit={act.submit(async () => { if (q.trim()) setFound(await api("GET", `/api/lookup/${kind}s?q=${encodeURIComponent(q.trim())}`)); })}>
        <Input label="Title" value={q} onChange={setQ} help="Add the year to narrow it down." autoFocus />
        {!only && <div className="segments" role="radiogroup" aria-label="Kind">{(["movie", "show"] as const).map((k) => <label key={k}><input type="radio" name="kind" checked={kind === k} onChange={() => { setKind(k); setFound(undefined); }} /><span>{k === "movie" ? "Movie" : "TV show"}</span></label>)}</div>}
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="primary" disabled={act.busy}>{act.busy ? "Searching…" : "Search"}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
      <div aria-live="polite">{found?.length === 0 && <p className="after">Nothing found. Check the spelling.</p>}</div>
      {!!found?.length && <ul className="found">{found.map((m) => (
        <li key={m.tmdbId}><button onClick={() => (m.id ? go(`/${kind}s/${m.id}`) : setPicked(m))}><Poster info={m} size="w185" /><span><strong>{m.title}</strong><span className="muted">{m.year || "Year unknown"}{m.id && ", already in the library"}</span></span></button></li>
      ))}</ul>}
      <p className="help after">This product uses the TMDB API but is not endorsed or certified by TMDB.</p>
    </Dialog>
  );
}

// How many requests wait for an answer, for whoever may give one.
export function usePending(me: User) {
  const [n, setN] = useState(0);
  const approver = can(me, "requests.approve");
  const { data } = useApi<RequestPage | null>(approver ? "/api/requests" : "", "requests");
  useEffect(() => setN(data?.list.filter((r) => r.status === "pending").length ?? 0), [data]);
  return n;
}

export function RequestSettings() {
  const { data, error } = useApi<{ limit: number; auto: boolean }>("/api/settings/requests");
  const [v, setV] = useState<{ limit: string; auto: boolean }>();
  const [saved, setSaved] = useState(false);
  const act = useAction();
  useEffect(() => { if (data && !v) setV({ limit: String(data.limit), auto: data.auto }); }, [data]);
  const change = (x: Partial<NonNullable<typeof v>>) => { setV({ ...v!, ...x }); setSaved(false); };
  return (
    <section>
      <h2>Requests</h2>
      <p className="muted">For people with the Limited role. You can set something else for one person under Users.</p>
      {error && <Problem>{error}</Problem>}
      {v && <form className="narrow" noValidate onSubmit={act.submit(async () => { await api("PUT", "/api/settings/requests", { limit: Math.trunc(Number(v.limit || 0)), auto: v.auto }); setSaved(true); })}>
        <Input label="Requests a week for each person" type="number" value={v.limit} onChange={(limit) => change({ limit })} error={act.fields.limit} help="0 means any number. Declined ones don't count." />
        <Check label="Approve every request automatically" checked={v.auto} onChange={(auto) => change({ auto })} />
        {act.error && <Problem>{act.error}</Problem>}
        <button type="submit" className="primary" disabled={act.busy}>Save</button>
        <p role="status" className="muted">{saved && "Saved."}</p>
      </form>}
    </section>
  );
}
