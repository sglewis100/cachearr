import { useState } from "react";

export type Tally = { added: number; replaced: number; bytes: number; backups: number };
export type Day = { date: string; movies: Tally; shows: Tally; missing: { movies: number[] | null; shows: number[] | null } };

const day = (date: string, o: Intl.DateTimeFormatOptions) => new Date(date + "T00:00:00").toLocaleDateString(undefined, o);

// Lines over the last seven days, all on one scale. Pointing at a day shows its numbers in place of the totals,
// or of the latest ones for a running count. A day without a value wasn't counted, so its place stays empty.
export function Lines({ title, days, lines, say, running = false }: { running?: boolean; title: string; days: Day[]; lines: { name?: string; value: (d: Day) => number | undefined }[]; say: (n: number) => string }) {
  const [on, setOn] = useState<number>();
  const rows = lines.map((l) => days.map(l.value)), most = Math.max(0, ...rows.flat().map((n) => n ?? 0));
  const x = (n: number) => ((n + 0.5) / days.length) * 100, y = (n: number) => 100 - (most ? (n / most) * 100 : 0);
  const tell = (n?: number) => (n === undefined ? "Not counted" : say(n));
  const near = on === undefined ? undefined : days[on];
  return (
    <figure className="line" onPointerLeave={() => setOn(undefined)}>
      <figcaption>{title}</figcaption>
      <p aria-hidden="true" className="muted">
        {rows.map((r, l) => <span key={l}>{lines[l]!.name && <><svg viewBox="0 0 16 2" className="key"><path className={`l${l}`} d="M0 1H16" /></svg>{lines[l]!.name} </>}<strong>{tell(on !== undefined ? r[on] : running ? r.at(-1) : r.reduce<number>((a, b) => a + (b ?? 0), 0))}</strong></span>)}
        <span>{near ? day(near.date, { weekday: "short", month: "short", day: "numeric" }) : running ? "now" : "in 7 days"}</span>
      </p>
      <div aria-hidden="true" className="plot">
        <span className="top">{most > 0 && say(most)}</span>
        <svg viewBox="0 0 100 100" preserveAspectRatio="none">
          <path className="grid" d="M0 0H100M0 100H100" />
          {on !== undefined && <path className="grid" d={`M${x(on)} 0V100`} />}
          {rows.map((r, l) => <polyline key={l} className={`l${l}`} points={r.flatMap((n, i) => (n === undefined ? [] : [`${x(i)},${y(n)}`])).join(" ")} />).reverse()}
        </svg>
        {rows.map((r, l) => r.map((n, i) => n !== undefined && <span key={`${l}/${i}`} className={`dot d${l}${i === on ? " on" : ""}`} style={{ left: `${x(i)}%`, top: `${y(n)}%` }} />)).reverse()}
        <div className="days">{days.map((d, i) => <span key={d.date} onPointerEnter={() => setOn(i)} onPointerDown={() => setOn(i)} />)}</div>
      </div>
      <div aria-hidden="true" className="names">{days.map((d) => <span key={d.date}>{day(d.date, { weekday: "short" })}</span>)}</div>
      <div className="hidden"><table><caption>{title}, last 7 days</caption>
        {lines.length > 1 && <thead><tr><th scope="col">Day</th>{lines.map((l) => <th key={l.name} scope="col">{l.name}</th>)}</tr></thead>}
        <tbody>{days.map((d, i) => <tr key={d.date}><th scope="row">{day(d.date, { weekday: "long", month: "long", day: "numeric" })}</th>{rows.map((r, l) => <td key={l}>{tell(r[i])}</td>)}</tr>)}</tbody>
      </table></div>
    </figure>
  );
}
