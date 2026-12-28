import { useState } from "react";
import { api } from "./api";
import { news, type News } from "./words";
import { useAction } from "./ui";

// Getting a title's details again, with a button and what came of it.
export function useRefresh(path: string, reload: () => Promise<unknown>) {
  const act = useAction();
  const [done, setDone] = useState<News>();
  const run = async () => {
    setDone(undefined);
    const n = await api<News>("POST", `${path}/refresh`, {});
    await reload();
    setDone(n);
  };
  return {
    busy: act.busy, error: act.error,
    button: (blocked: boolean) => <button disabled={act.busy || blocked} onClick={() => act.run(run)}>{act.busy ? "Refreshing…" : "Refresh metadata"}</button>,
    note: act.busy ? <p><span className="spinner" aria-hidden="true" />Getting the latest details from TMDB.</p> : done && <p><strong className="status ok">Metadata refreshed.</strong> {news(done)}</p>,
  };
}
