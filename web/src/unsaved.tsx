import { useEffect, useRef, useState } from "react";
import { Dialog } from "./ui";

// The forms on screen with changes that haven't been saved, by how to save each.
const forms = new Set<() => Promise<boolean>>();
export const unsaved = () => forms.size > 0;

// Warns before a form's changes are lost. Saving says whether it worked.
export function useUnsaved(dirty: boolean, save: () => Promise<boolean>) {
  const latest = useRef(save);
  latest.current = save;
  useEffect(() => {
    if (!dirty) return;
    const form = () => latest.current(), warn = (e: BeforeUnloadEvent) => e.preventDefault();
    forms.add(form);
    window.addEventListener("beforeunload", warn);
    return () => { forms.delete(form); window.removeEventListener("beforeunload", warn); };
  }, [dirty]);
}

export const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

// The button and message at the end of a form.
export function SaveLine({ dirty, saved, busy }: { dirty: boolean; saved: boolean; busy: boolean }) {
  return <div className="search-line"><button type="submit" className="primary" disabled={busy}>{busy ? "Saving…" : "Save"}</button><p role="status" className={dirty ? "status warning" : "status ok"}>{dirty ? "Not saved yet" : saved && "Saved"}</p></div>;
}

export function Leaving({ onLeave, onStay }: { onLeave: () => void; onStay: () => void }) {
  const [busy, setBusy] = useState(false);
  const save = async () => {
    setBusy(true);
    const done = await Promise.all([...forms].map((f) => f()));
    if (done.every(Boolean)) onLeave(); else onStay(); // the form shows what's wrong
  };
  return (
    <Dialog title="Save your changes?" onClose={onStay}>
      <p>You've changed something on this page that isn't saved yet.</p>
      <div className="buttons"><button className="primary" disabled={busy} onClick={save}>{busy ? "Saving…" : "Save"}</button><button className="danger" disabled={busy} onClick={onLeave}>Don't save</button><button disabled={busy} onClick={onStay}>Stay here</button></div>
    </Dialog>
  );
}
