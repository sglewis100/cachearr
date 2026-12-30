import { useState } from "react";
import { api, useApi, type Adapter } from "./api";
import { orderSetting, type EpisodeOrder } from "./guides";
import { Rich } from "./instructions";
import { Pair } from "./naming";
import { ServiceForm } from "./services";
import { listed } from "./words";
import { Choice, Dialog, Input, Problem, useAction } from "./ui";

type Note = { title: string; note: string };
type Planned = { id: string; title: string; year: number; moved: number; renamed: number; files?: { old: string; new: string }[]; stays: string };
type Plan = { order: EpisodeOrder; at: number; done: number; total: number; error: string; shows: Planned[]; titled: number; same: number; files: number; servers: { name: string; type: string; orders: { name: string; order: string }[]; others: string; error: string }[]; behind: boolean; affected: number };
type Run = { running: boolean; at: number; total: number; done: number; files: number; now: string; failed: Note[]; waiting: Note[] };
export type Numbering = { order: EpisodeOrder; shows: number; ready: boolean; apart: { id: string; title: string; year: number; order: string; why: string }[]; plan: Plan | null; last: Run | null; marks: { total: number; done: number; waiting: Note[]; failed: Note[] } | null };

const plural = (n: number, what: string) => `${n.toLocaleString()} ${what}${n === 1 ? "" : "s"}`;
const other = (o: EpisodeOrder): EpisodeOrder => (o === "TMDB" ? "TheTVDB" : "TMDB");
const named = (x: { title: string; year: number }) => `${x.title}${x.year ? ` (${x.year})` : ""}`;
const when = (s: number) => new Date(s * 1000).toLocaleString(undefined, { month: "long", day: "numeric", hour: "numeric", minute: "2-digit" });
const Busy = ({ text, done, total, label }: { text: string; done?: number; total?: number; label?: string }) => <>
  <p><span className="spinner" aria-hidden="true" />{text}</p>{!!total && <progress max={total} value={done} aria-label={label} />}</>;
const Notes = ({ title, list }: { title: string; list: Note[] }) => list.length ? <details><summary>{title}</summary><ul className="rows">{list.map((x, n) => <li key={n}><strong>{x.title}</strong><span className="muted">{x.note}</span></li>)}</ul></details> : null;

// Whose episode numbers the library follows. With shows in it, a change is checked first, then shown, then made.
export function EpisodeOrderSetting({ adapters }: { adapters: Adapter[] }) {
  const { data: d, error, reload } = useApi<Numbering>("/api/shows/order", "order integrations shows");
  const [adding, setAdding] = useState(false);
  const act = useAction();
  const adapter = adapters.find((a) => a.type === "tvdb");
  const pick = (to: EpisodeOrder) => act.run(async () => {
    await api(d!.shows ? "POST" : "PUT", d!.shows ? "/api/shows/order/check" : "/api/shows/order", { order: to });
    await reload();
  });
  const want = (to: EpisodeOrder) => { if (to === "TheTVDB" && !d!.ready) setAdding(true); else void pick(to); };
  if (error) return <Problem>{error}</Problem>;
  if (!d) return <p role="status"><span className="spinner" aria-hidden="true" />Reading the episode order.</p>;
  const run = d.last, next = other(d.order), plan = d.plan, checking = !!plan && !plan.at && !plan.error;
  const past = run && !run.running && Date.now() / 1000 - run.at < 14 * 86400;
  return (
    <section className="naming episode-order">
      <div><h3>Episode Order</h3><p className="muted">TMDB and TheTVDB count some episodes differently. For example, one lists a two-part first episode as one, and the other as two, so every later number shifts. Cachearr numbers and names your episodes like the one you choose. It compares downloads with both either way.</p></div>
      {!d.shows ? <Choice label="Number episodes like" value={d.order} onChange={(v) => { if (v !== d.order) want(v as EpisodeOrder); }} options={["TMDB", "TheTVDB"].map((v) => ({ value: v, label: v }))} help="Your media server's TV library should use the same order." />
        : !run?.running && <p>Your library follows <strong>{d.order}</strong>.</p>}
      {d.order === "TheTVDB" && !d.ready && <div className="note warning"><strong>TheTVDB isn't connected.</strong><p>Your shows keep the episodes they have, but new ones don't arrive in the right order until you connect it again{d.shows > 0 && ", or switch back to TMDB"}.</p></div>}
      <div role="status">
        {act.busy && !checking && <Busy text="Working." />}
        {run?.running && <Busy text={`Switching to ${d.order}: ${run.done + run.failed.length} of ${plural(run.total, "show")}${run.now ? `, now ${run.now}` : ""}. You can leave this page.`} done={run.done + run.failed.length} total={run.total} label="Switching" />}
        {past && <p><strong className={`status ${run.failed.length ? "warning" : "ok"}`}>{run.failed.length ? "Some shows couldn't be switched." : `Switched to ${d.order}.`}</strong> {plural(run.files, "file")} renamed, {when(run.at)}.</p>}
        {(run?.running || past) && d.marks && <Marks marks={d.marks} />}
        {checking && <Busy text={plan.total ? plan.done < plan.total ? `Comparing your shows with ${plan.order}: ${plan.done} of ${plan.total}. Nothing changes yet.` : "Asking your media servers." : "Starting to compare your shows."} done={plan.done} total={plan.total} label="Comparing" />}
      </div>
      {run && <><Notes title={`${plural(run.waiting.length, "show")} waiting`} list={run.waiting} /><Notes title={`${plural(run.failed.length, "show")} not switched`} list={run.failed} /></>}
      {!run?.running && d.apart.length > 0 && <details><summary>{plural(d.apart.length, "show")} {d.apart.length === 1 ? "follows" : "follow"} {next} instead</summary>
        <ul className="rows">{d.apart.map((x) => <li key={x.id}><a href={`/shows/${x.id}`}>{named(x)}</a><span className="muted">{x.why}</span></li>)}</ul>
        <button disabled={act.busy || checking} onClick={() => want(d.order)}>Try these again</button></details>}
      {act.error && <Problem>{act.error}</Problem>}
      {plan?.error && <Problem>{`Couldn't compare your shows. ${plan.error}`}</Problem>}
      {plan && plan.at > 0 && !run?.running && <Found plan={plan} busy={act.busy} again={() => want(plan.order)} reload={reload} />}
      {d.shows > 0 && !run?.running && !checking && !(plan && plan.at > 0) && <div className="buttons"><button disabled={act.busy} onClick={() => want(next)}>{past ? `Undo: switch back to ${next}` : `Switch to ${next}`}</button><span className="muted">First shows what would change.</span></div>}
      {adding && adapter && <ServiceForm adapter={adapter} onClose={() => setAdding(false)} onSaved={() => { setAdding(false); void pick("TheTVDB"); }} />}
    </section>
  );
}

function Marks({ marks: m }: { marks: NonNullable<Numbering["marks"]> }) {
  const left = m.waiting.length;
  return <>
    {left > 0 ? <Busy text={`Putting back what people watched: ${m.done} of ${m.total} done. Your media server has to find the new names first, which can take a while.`} done={m.done} total={m.total} label="Putting back what people watched" />
      : <p><strong className={`status ${m.failed.length ? "warning" : "ok"}`}>{m.failed.length ? "Some watched marks couldn't be put back." : "Watched marks are back."}</strong></p>}
    <Notes title={`${plural(m.failed.length, "show")} without ${m.failed.length === 1 ? "its" : "their"} watched marks`} list={m.failed} />
  </>;
}

// What a check found, and what's still in the way.
function Found({ plan: p, busy, again, reload }: { plan: Plan; busy: boolean; again: () => void; reload: () => Promise<unknown> }) {
  const [step, setStep] = useState<"look" | "warn" | "type">();
  const moved = p.shows.filter((x) => !x.stays), stay = p.shows.filter((x) => x.stays);
  const behind = p.servers.filter((s) => s.orders.length), broken = p.servers.filter((s) => s.error), losing = p.servers.filter((s) => s.others);
  const blocked = behind.length + broken.length > 0;
  const start = async (acknowledged: string) => { await api("POST", "/api/shows/order/switch", { order: p.order, acknowledged }); await reload(); };
  const go = p.behind ? "warn" as const : undefined;
  return (
    <div className="order-found">
      <h4>Switching to {p.order}</h4>
      <ul className="bullets">
        {moved.length > 0 && <li><strong>{plural(moved.length, "show")}</strong> {moved.length === 1 ? "gets" : "get"} other episode numbers, for {plural(p.affected, "file")}: {listed(moved.slice(0, 5).map((x) => x.title).concat(moved.length > 5 ? [`${moved.length - 5} more`] : []))}.</li>}
        {p.titled > 0 && <li>{plural(p.titled, "show")} only {p.titled === 1 ? "gets" : "get"} other episode titles in file names.</li>}
        {p.same > 0 && <li>{plural(p.same, "show")} {p.same === 1 ? "keeps its" : "keep their"} names.</li>}
        {stay.length > 0 && <li>{plural(stay.length, "show")} can't be switched and {stay.length === 1 ? "stays" : "stay"} on {other(p.order)}. <details><summary>See which</summary><ul className="rows">{stay.map((x) => <li key={x.id}><strong>{named(x)}</strong><span className="muted">{x.stays}</span></li>)}</ul></details></li>}
        {!p.shows.length && !p.titled && !p.same && <li>There's nothing to switch.</li>}
      </ul>
      {behind.map((s) => <div key={s.name} className="note warning"><strong>Change {s.name} first.</strong><p>Its {listed(s.orders.map((o) => o.name))} {s.orders.length > 1 ? "libraries number" : "library numbers"} episodes like {s.orders[0]!.order}. <Rich text={orderSetting(s.type, p.order)} /> Do this right before you switch.</p></div>)}
      {broken.map((s) => <div key={s.name} className="note error"><strong>{s.name} can't be read right now.</strong><p>{s.error}</p></div>)}
      {!blocked && <p>{moved.length ? p.behind ? "Watched marks move along with each episode, but not for everyone. You'll see for whom before anything changes. " : "Watched marks and where people stopped move along with each episode. " : ""}Videos aren't downloaded again, and you can switch back at any time.</p>}
      <div className="buttons">
        {!blocked && p.shows.length + p.titled + p.same > 0 && <button className="primary" disabled={busy} onClick={() => setStep("look")}>Review and switch</button>}
        <button className={blocked ? "primary" : ""} disabled={busy} onClick={again}>Check again</button>
      </div>
      {step === "look" && <Review plan={p} last={!go} onClose={() => setStep(undefined)} onNext={async () => { if (go) setStep(go); else { await start(""); setStep(undefined); } }} />}
      {step === "warn" && <Dialog title="Some People Lose Their Place" onClose={() => setStep(undefined)}>
        <p>Cachearr can't move what these people watched:</p>
        <ul className="bullets">{losing.map((s) => <li key={s.name}>{s.others}</li>)}</ul>
        <p>For them, {plural(p.affected, "episode file")} of {plural(moved.length, "show")} may look unwatched, or watched when they weren't. Affected: {listed(moved.map((x) => `${x.title} (${x.moved})`))}.</p>
        <div className="buttons"><button className="primary" onClick={() => setStep("type")}>OK</button><button onClick={() => setStep(undefined)}>Cancel</button></div>
      </Dialog>}
      {step === "type" && <Acknowledge files={p.affected} order={p.order} onClose={() => setStep(undefined)} onSwitch={start} />}
    </div>
  );
}

function Acknowledge({ files, order, onClose, onSwitch }: { files: number; order: string; onClose: () => void; onSwitch: (typed: string) => Promise<void> }) {
  const [typed, setTyped] = useState("");
  const act = useAction();
  return (
    <Dialog title={`Switch to ${order} Anyway?`} onClose={onClose}>
      <form onSubmit={(e) => { e.preventDefault(); void act.run(() => onSwitch(typed)); }}>
        <p>Those people's progress on {plural(files, "episode file")} will be wrong after this. Switching back doesn't repair what they watch in between.</p>
        <Input label="Type “I Acknowledge” to go on" value={typed} onChange={setTyped} autoFocus />
        {act.busy && <p role="status"><span className="spinner" aria-hidden="true" />Copying Cachearr's database, then starting.</p>}
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button type="submit" className="danger" disabled={act.busy || typed.trim().toLowerCase() !== "i acknowledge"}>Switch to {order}</button><button type="button" onClick={onClose}>Cancel</button></div>
      </form>
    </Dialog>
  );
}

const shown = 50; // a long list is searched, not scrolled

function Review({ plan, last, onClose, onNext }: { plan: Plan; last: boolean; onClose: () => void; onNext: () => Promise<unknown> }) {
  const { data, error } = useApi<Plan>("/api/shows/order/changes");
  const [q, setQ] = useState("");
  const act = useAction();
  const moved = data?.shows.filter((x) => !x.stays) ?? [], hits = moved.filter((x) => x.title.toLowerCase().includes(q.trim().toLowerCase()));
  return (
    <Dialog title={`Switch to ${plan.order}?`} onClose={onClose} wide>
      <p>{plural(plan.files, "file")} would get another name. Subtitles and details are renamed with their video. Links keep leading to the same files, and nothing on your debrid accounts changes. Cachearr copies its database first.</p>
      {error && <Problem>{error}</Problem>}
      {!data && !error && <p role="status"><span className="spinner" aria-hidden="true" />Reading the list.</p>}
      {moved.length > 8 && <Input label="Find a show" value={q} onChange={setQ} />}
      {moved.length > 0 && <ul className="rows renames">{hits.slice(0, shown).map((x) => <li key={x.id}><details><summary><strong>{named(x)}</strong> <span className="muted">{plural(x.renamed, "file")}</span></summary>{x.files?.map((f) => <Pair key={f.old} {...f} />)}</details></li>)}</ul>}
      {hits.length > shown && <p className="muted">And {hits.length - shown} more. Search to find one.</p>}
      {plan.titled > 0 && <p className="muted">{plural(plan.titled, "more show")} only {plan.titled === 1 ? "gets" : "get"} other episode titles in file names.</p>}
      {act.busy && <p role="status"><span className="spinner" aria-hidden="true" />Copying Cachearr's database, then starting.</p>}
      {act.error && <Problem>{act.error}</Problem>}
      <div className="buttons"><button className="primary" disabled={act.busy || !data} onClick={() => act.run(onNext)}>{last ? `Switch to ${plan.order}` : "Continue"}</button><button onClick={onClose}>Cancel</button></div>
    </Dialog>
  );
}

// Before TheTVDB is removed from a library that follows it.
export const useOrder = () => useApi<Numbering>("/api/shows/order", "order integrations").data?.order;
