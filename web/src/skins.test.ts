import { readFileSync } from "node:fs";
import { expect, test } from "vitest";
import { colorNames, contrast, cssName, hard, readSkin, skins, type Colors } from "./skins";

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

test("every skin that comes with Cachearr passes the editor's own check", () => {
  for (const s of skins) expect([...hard(s.day), ...hard(s.night)]).toEqual([]);
  expect(colorNames.map(([k]) => k).sort()).toEqual(Object.keys(skins[0]!.day).sort());
});

test("the editor says what's hard to read", () => {
  const c = skins[0]!.day;
  expect(hard({ ...c, muted: c.bg })).toEqual(["“Quiet text” is hard to read on “Page”, “Menu and boxes” and “Highlighted rows”."]);
  expect(hard({ ...c, onAccent: c.accent })).toEqual(["The words on main buttons are hard to read."]);
  expect(hard({ ...c, warn: c.bad })).toEqual(["“Warning” and “Problem” look almost the same."]);
});

test("a skin file holds colors and nothing else", () => {
  const { day, night } = skins[1]!, file = { name: " Mine ", day: { ...day, bg: "#ABCDEF", css: "x" }, night, script: "x" };
  expect(readSkin(JSON.stringify(file))).toEqual({ name: "Mine", day: { ...day, bg: "#abcdef" }, night });
  expect(() => readSkin("hello")).toThrow("isn't a skin file");
  expect(() => readSkin("null")).toThrow("isn't a skin file");
  expect(() => readSkin(JSON.stringify({ day, night: { ...night, bad: "url(x)" } }))).toThrow("night color “Problem”");
});
