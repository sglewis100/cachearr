import { useState } from "react";
import { api } from "./api";
import { Choice, Dialog, Problem, useAction } from "./ui";

// Names in Latin letters come first, since most release names use those.
const plain = (s: string) => /^[\x20-\x7e’–—]*$/.test(s);

// Shows a title under another of the names TMDB has for it.
export function Retitle({ path, info, disabled, reload }: { path: string; info: { title: string; listedTitle?: string; originalTitle?: string; aliases?: string[] }; disabled: boolean; reload: () => Promise<unknown> }) {
  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState(info.title);
  const act = useAction();
  const own = info.listedTitle ?? info.title;
  const others = [...new Set([info.title, ...(info.aliases ?? [])])].filter((t) => t && t !== own).sort((a, b) => Number(plain(b)) - Number(plain(a)) || a.localeCompare(b));
  if (!others.length) return null;
  return (
    <>
      <button aria-haspopup="dialog" disabled={disabled} onClick={() => { setTitle(info.title); setOpen(true); }}>Change title</button>
      {open && <Dialog title={`Change the Title of ${info.title}?`} onClose={() => setOpen(false)}>
        <Choice label="Title" value={title} onChange={setTitle} error={act.fields.title} options={[{ value: own, label: `${own} (TMDB's title)` }, ...others.map((t) => ({ value: t, label: t }))]} />
        <p>Cachearr shows this title and searches for it first. The other names still count when it looks at releases.</p>
        <p className="muted">The folder and files you have keep their names. To change those too, use Naming in Settings. Your media server goes on using its own title.</p>
        {act.error && <Problem>{act.error}</Problem>}
        <div className="buttons"><button className="primary" disabled={act.busy || title === info.title} onClick={async () => { if (await act.run(async () => { await api("PUT", `${path}/title`, { title }); await reload(); })) setOpen(false); }}>{act.busy ? "Saving…" : "Use this title"}</button><button onClick={() => setOpen(false)}>Cancel</button></div>
      </Dialog>}
    </>
  );
}
