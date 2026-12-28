import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { cssName, skins, type Colors } from "./skins";

const lum = (hex: string) => {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0]! + 0.7152 * c[1]! + 0.0722 * c[2]!;
};
const contrast = (a: string, b: string) => {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x! + 0.05) / (y! + 0.05);
};

for (const s of skins)
  for (const when of ["day", "night"] as const)
    test(`${s.name} is readable in ${when} mode`, () => {
      const c: Colors = s[when];
      for (const v of Object.values(c)) expect(v).toMatch(/^#[0-9a-f]{6}$/);
      const poor: string[] = [];
      for (const fg of ["text", "muted", "accent", "good", "warn", "bad"] as const)
        for (const bg of ["bg", "surface", "raised"] as const)
          if (contrast(c[fg], c[bg]) < 4.5) poor.push(`${fg} on ${bg} ${contrast(c[fg], c[bg]).toFixed(2)}`);
      if (contrast(c.onAccent, c.accent) < 4.5) poor.push("onAccent on accent");
      expect(poor).toEqual([]);
    });

// A movie's backdrop shows through at 8% behind its text, and could be any color.
const over = (top: string, bottom: string, share: number) => "#" + [1, 3, 5].map((i) => Math.round(parseInt(top.slice(i, i + 2), 16) * share + parseInt(bottom.slice(i, i + 2), 16) * (1 - share)).toString(16).padStart(2, "0")).join("");
for (const s of skins)
  for (const when of ["day", "night"] as const)
    test(`${s.name} is readable over a backdrop in ${when} mode`, () => {
      const c = s[when], poor: string[] = [];
      for (const [name, fg] of Object.entries({ text: c.text, muted: over(c.text, c.bg, 0.85), good: c.good, warn: c.warn, bad: c.bad, accent: c.accent }))
        for (const picture of ["#000000", "#ffffff"]) {
          const x = contrast(fg, over(picture, c.bg, 0.08));
          if (x < 4.5) poor.push(`${name} over ${picture} ${x.toFixed(2)}`);
        }
      expect(poor).toEqual([]);
    });

test("pages use named colors only", () => {
  const css = readFileSync(new URL("./app.css", import.meta.url), "utf8");
  expect(css.match(/#[0-9a-f]{3,8}\b|rgba?\(|hsla?\(/gi) ?? []).toEqual([]);
  const known = new Set(Object.keys(skins[0]!.day).map(cssName));
  const used = [...css.matchAll(/var\((--[a-z-]+)/g)].map((m) => m[1]!);
  expect(used.filter((n) => !known.has(n))).toEqual([]);
});
