import { useState } from "react";
import { api } from "./api";
import { Problem, useAction } from "./ui";

export type Suspect = { id: number; season: number; number: number; service: string; file: string };

// After a person replaces files, their backups may still hold what was wrong before.
export function WrongBackups({ show, ids, list, onDone }: { show: string; ids: number[]; list?: Suspect[]; onDone?: () => Promise<unknown> }) {
  const [done, setDone] = useState<"forgotten" | "kept">();
  const [doing, setDoing] = useState("");
  const [asked, setAsked] = useState(ids); // the list on the page is empty once it's answered
  if (ids.join() !== asked.join() && (!done || ids.length > 0)) { setAsked(ids); setDone(undefined); } // others have turned up
  const act = useAction(), one = asked.length === 1;
  const answer = (what: "forget" | "keep") => { setDoing(what); void act.run(async () => { await api("POST", `/api/shows/${show}/backups/${what}`, { ids }); setDone(what === "forget" ? "forgotten" : "kept"); await onDone?.(); }); };
  if (!asked.length) return null;
  return (
    <div className="doubt" role="status">
      {done === "forgotten" ? <p><strong className="status ok">Forgotten.</strong> Cachearr looks for new backups of {one ? "that episode" : "those episodes"} by itself.</p>
        : done ? <p><strong className="status ok">Kept.</strong> {one ? "It stays a backup copy." : "They stay backup copies."}</p> : <>
        <p>{one ? "1 backup copy seems" : `${asked.length} backup copies seem`} to hold the same wrong {one ? "episode" : "episodes"} as the files you replaced.</p>
        {list && <details><summary>{one ? "Show it" : "Show them"}</summary><ul className="rows">{list.map((x) => <li key={x.id}><span><strong>S{String(x.season).padStart(2, "0")}E{String(x.number).padStart(2, "0")}</strong> on {x.service}<br /><span className="muted release">{x.file}</span></span></li>)}</ul></details>}
        <div className="buttons"><button disabled={act.busy} onClick={() => answer("forget")}>{act.busy && doing === "forget" ? "Forgetting…" : one ? "Forget it" : `Forget all ${asked.length}`}</button>
          <button disabled={act.busy} onClick={() => answer("keep")}>{act.busy && doing === "keep" ? "Saving…" : one ? "Keep it" : "Keep them"}</button></div>
        <p className="help">Forgetting deletes nothing from your debrid accounts.</p>
      </>}
      {act.error && <Problem>{act.error}</Problem>}
    </div>
  );
}

// The same question on the show's page, until someone answers it.
export const Suspects = ({ show, list, reload }: { show: string; list: Suspect[]; reload: () => Promise<unknown> }) => <WrongBackups show={show} ids={list.map((x) => x.id)} list={list} onDone={reload} />;
