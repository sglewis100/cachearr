import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, message, useApi } from "./api";
import { Check, Choice, Dialog, Problem, useAction } from "./ui";
import { clock, language, lengthNote } from "./words";

type Track = { language: string; title: string; codec: string; channels?: number };
type Info = { seconds: number; width: number; height: number; codec: string; range: string; audio: Track[]; subtitles: Track[]; title: string; minutes: number; length: number; hardware: { name: string; note: string } };
type Clip = { id: string; at: number; with: string };

const sound = (t: Track) => [language(t.language) || "Unknown language", t.codec.toUpperCase(), t.channels && (t.channels > 2 ? `${t.channels - 1}.1` : t.channels === 2 ? "stereo" : "mono"), t.title].filter(Boolean).join(", ");
const places: [string, number][] = [["Start", 0], ["Quarter", 0.25], ["Middle", 0.5], ["Three quarters", 0.75], ["Near the end", 0.95]];

// Plays short clips from anywhere in a file. path is the movie's or show's address in the API.
export function Preview({ what, path, query = "", about, busy, onWrong, onClose }: { what: string; path: string; query?: string; about?: ReactNode; busy: boolean; onWrong: () => Promise<unknown>; onClose: () => void }) {
  const { data: i, error: unread } = useApi<Info>(`${path}/preview${query}`);
  const [at, setAt] = useState<number>();
  const [audio, setAudio] = useState(0);
  const [long, setLong] = useState(false);
  const [clip, setClip] = useState<Clip>();
  const [error, setError] = useState("");
  const [waited, setWaited] = useState(0);
  const [asking, setAsking] = useState(false);
  const act = useAction();
  const player = useRef<HTMLVideoElement>(null);
  const start = at ?? (i ? i.seconds * 0.25 : undefined);

  useEffect(() => {
    if (start === undefined) return;
    const stop = new AbortController(), began = Date.now();
    setClip(undefined); setError(""); setWaited(0);
    const tick = setInterval(() => setWaited(Math.round((Date.now() - began) / 1000)), 1000);
    api<Clip>("POST", `${path}/preview${query}`, { at: start, audio, long }, stop.signal)
      .then((c) => { if (!stop.signal.aborted) setClip(c); }, (e) => { if (!stop.signal.aborted) setError(message(e)); })
      .finally(() => clearInterval(tick));
    return () => { stop.abort(); clearInterval(tick); };
  }, [path, query, start, audio, long]);

  if (!i) return <Dialog read title={`Preview of ${what}`} onClose={onClose}>{unread ? <Problem>{unread}</Problem> : <p role="status"><span className="spinner" aria-hidden="true" />Opening the file.</p>}</Dialog>;
  const note = lengthNote(i.seconds, i.minutes), length = long ? 60 : i.length, next = (clip?.at ?? 0) + length;
  return (
    <Dialog read title={`Preview of ${what}`} onClose={onClose}>
      <div className="screen">
        {clip ? <video key={clip.id} ref={player} src={`/api/clips/${clip.id}`} controls autoPlay playsInline onError={() => { setClip(undefined); setError("This browser couldn't play the clip."); }} />
          : <div role="status">{error ? <p className="problem">{error}</p> : <p><span className="spinner" aria-hidden="true" />Making a {length}-second clip from {clock(start ?? 0)}.{waited >= 5 && ` ${waited} seconds so far. Large files take longer.`}</p>}</div>}
      </div>
      <div className="buttons" role="group" aria-label="Part of the video">
        {places.map(([name, share]) => { const t = Math.floor(share * i.seconds); return <button key={name} aria-pressed={at === undefined ? share === 0.25 : at === t} onClick={() => setAt(t)}>{name}</button>; })}
        {clip && next < i.seconds - 1 && <button onClick={() => setAt(next)}>Next {length} seconds</button>}
      </div>
      <Check label="Longer clips, one minute each" checked={long} onChange={setLong} />
      {about}
      {i.audio.length > 1 && <Choice label="Sound" value={String(audio)} onChange={(v) => setAudio(Number(v))} options={i.audio.map((t, n) => ({ value: String(n), label: sound(t) }))} />}
      <p className="release">{i.title}</p>
      {note && <p className="status warning">{note}</p>}
      <dl className="facts">
        <div><dt>Length</dt><dd>{clock(i.seconds)}</dd></div>
        <div><dt>Picture</dt><dd>{i.width} × {i.height}, {i.codec.toUpperCase()}{i.range && `, ${i.range}`}</dd></div>
        <div><dt>Sound</dt><dd>{i.audio.length > 1 ? `${i.audio.length} tracks` : i.audio.map(sound).join() || "None"}</dd></div>
        <div><dt>Subtitles</dt><dd>{[...new Set(i.subtitles.map((t) => language(t.language) || "Unknown"))].join(", ") || "None"}</dd></div>
        {clip && <div><dt>Converted by</dt><dd>{clip.with || "Processor"}</dd></div>}
      </dl>
      <p className="muted">Clips are small and simplified. Your media server plays the original.</p>
      {i.hardware.note && <p className="muted">{i.hardware.note}</p>}
      {act.error && <Problem>{act.error}</Problem>}
      {asking ? <div role="alert"><p>Cachearr will use a different release, from a backup if there is one, and set this one aside. The current file stays until a new one has been read successfully.</p><div className="buttons"><button className="primary" disabled={act.busy} onClick={async () => { if (await act.run(onWrong)) onClose(); }}>Replace it</button><button onClick={() => setAsking(false)}>Keep it</button></div></div>
        : <div className="buttons"><button disabled={busy} onClick={() => { player.current?.pause(); setAsking(true); }}>Wrong title or bad copy</button></div>}
    </Dialog>
  );
}
