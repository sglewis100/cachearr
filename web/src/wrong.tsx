import { useState } from "react";
import { api } from "./api";
import { Problem, useAction } from "./ui";

// After a person replaces files, their backups may still hold what was wrong before.
export function WrongBackups({ show, ids }: { show: string; ids: number[] }) {
  const [done, setDone] = useState<number>();
  const act = useAction(), one = ids.length === 1;
  return (
    <div className="doubt" role="status">
      {done !== undefined ? <p><strong className="status ok">Forgotten.</strong> Cachearr looks for new backups of {one ? "that episode" : "those episodes"} by itself.</p> : <>
        <p>{one ? "1 backup copy seems" : `${ids.length} backup copies seem`} to hold the same wrong {one ? "episode" : "episodes"} as the files you just replaced.</p>
        <div className="buttons"><button disabled={act.busy} onClick={() => act.run(async () => setDone((await api<{ forgotten: number }>("POST", `/api/shows/${show}/backups/forget`, { ids })).forgotten))}>{act.busy ? "Forgetting…" : one ? "Forget it" : `Forget all ${ids.length}`}</button></div>
        <p className="help">Nothing is deleted from your debrid accounts.</p>
      </>}
      {act.error && <Problem>{act.error}</Problem>}
    </div>
  );
}
