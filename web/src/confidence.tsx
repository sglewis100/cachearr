import { useState } from "react";
import { useApi } from "./api";
import { longDay, level, moved, scoreText, shortDay, tells, dayOf, type Why } from "./sportwords";
import { Dialog, Problem } from "./ui";

export const Meter = ({ low, high }: { low: number; high: number }) => (
  <><span className="conf-bar" aria-hidden="true">{Array.from({ length: 10 }, (_, n) => <i key={n} className={n < low ? "on" : n < high ? "some" : undefined} />)}</span><span>{scoreText(low, high)}</span></>
);

// What moved a program's score, and what may move it next.
export function Reasons({ w }: { w: Why }) {
  const up = Math.min(10, w.low + 1), down = Math.max(0, w.low - 1), from = `${w.start} of 10, ${level(w.start)}`;
  return (
    <div className="stack">
      <h3>How It Got Here</h3>
      <p>{w.off ? `It starts at ${from}, the estimate for ${w.league}. It's off, so no event moves it.` : w.moves.length ? `It started at ${from}, the estimate from before you followed it. These are the latest events:` : `It starts at ${from}. No event has moved it yet.`}</p>
      {w.moves.length > 0 && <ul className="track-record">{moved(w.moves, w.start).map((m, n) => <li key={n} title={m.name}><span>{shortDay(m.day)}</span><span className={`status ${m.found ? "ok" : "error"}`}>{m.found ? "Found" : "Not found"}</span><strong>{m.text}</strong></li>)}</ul>}
      {w.next && !w.off && <p>Next: {w.next.name}, {longDay(dayOf(w.next))}. If a cached file turns up within 3 days, the score {up === w.low ? `stays at ${up}` : `goes up to ${up}`}. If not, it {down === w.low ? `stays at ${down}` : `goes down to ${down}`}.</p>}
    </div>
  );
}

function Window({ id: first, onClose }: { id: string; onClose: () => void }) {
  const [id, setId] = useState(first);
  const { data: w, error } = useApi<Why>(`/api/sports/confidence/${encodeURIComponent(id)}`, "sports");
  const shown = w?.id === id ? w : undefined, whole = !!shown && shown.id === shown.leagueId;
  return (
    <Dialog wide title={shown ? `Confidence: ${shown.name}` : "Confidence"} onClose={onClose}>
      {error && <Problem>{error}</Problem>}
      {shown && <div className="stack">
        <p className="conf"><Meter low={shown.low} high={shown.high} /></p>
        <p>{whole ? "Every program here has its own score. This shows the lowest and the highest of those you get." : tells[level(shown.low)]}</p>
        {whole ? <ul className="rows plain">{shown.programs.map((p) => <li key={p.id}><strong>{p.name}</strong><button className="conf" onClick={() => setId(p.id)}><Meter low={p.low} high={p.high} />{p.off && <span className="muted">Off</span>}</button></li>)}</ul> : <Reasons w={shown} />}
      </div>}
      <HowItWorks />
      <div className="buttons"><button className="primary" onClick={onClose}>Close</button>{shown && !whole && <button onClick={() => setId(shown.leagueId)}>All of {shown.league}</button>}</div>
    </Dialog>
  );
}

const HowItWorks = () => (
  <details className="after"><summary>How scores work</summary><ul className="points-list">
    <li>Each event that ends has 3 days for a cached file to turn up. Found adds 1, not found takes 1 away. A score is never below 0 or above 10.</li>
    <li>0 is none, 1 to 3 low, 4 to 7 medium, 8 to 10 high.</li>
    <li>Anything that's off, and highlights, never move a score.</li>
    <li>A low score never stops Cachearr from looking.</li>
    <li>Scores are worked out on your own server and never shared.</li>
  </ul></details>
);

// A score, which explains itself when it's chosen.
export function Confidence({ id, low, high = low }: { id: string; low: number; high?: number }) {
  const [open, setOpen] = useState(false);
  return <><button type="button" className="conf" aria-haspopup="dialog" title="Why this score?" onClick={() => setOpen(true)}><Meter low={low} high={high} /></button>{open && <Window id={id} onClose={() => setOpen(false)} />}</>;
}

// The score of something that isn't followed yet.
export function Estimate({ name, score }: { name: string; score: number }) {
  const [open, setOpen] = useState(false);
  if (score < 0) return <span className="muted">No estimate</span>;
  return <>
    <button type="button" className="conf" aria-haspopup="dialog" title="Why this score?" onClick={() => setOpen(true)}><Meter low={score} high={score} /></button>
    {open && <Dialog wide title={`Confidence: ${name}`} onClose={() => setOpen(false)}>
      <div className="stack"><p className="conf"><Meter low={score} high={score} /></p><p>{tells[level(score)]}</p>
        <p>This is an estimate for {name}: {score} of 10, {level(score)}. You don't follow it yet, so no event has moved it. It starts to move once you do.</p></div>
      <HowItWorks />
      <div className="buttons"><button className="primary" onClick={() => setOpen(false)}>Close</button></div>
    </Dialog>}
  </>;
}
