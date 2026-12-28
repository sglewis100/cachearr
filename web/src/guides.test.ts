import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { expect, test } from "vitest";
import { guides, page, parts, script } from "./guides";

test("docs/services.md says the same as the app", () => {
  const file = "../docs/services.md";
  if (process.env.UPDATE) writeFileSync(file, page());
  if (existsSync("../docs")) expect(readFileSync(file, "utf8")).toBe(page()); // the image is built without it
});

test("setup.sh writes the same Docker examples", () => {
  const file = "../setup.sh", marks = /(# <examples>\n)[\s\S]*(\n# <\/examples>)/;
  if (!existsSync(file)) return;
  if (process.env.UPDATE) writeFileSync(file, readFileSync(file, "utf8").replace(marks, (_, a, b) => a + script() + b));
  expect(readFileSync(file, "utf8")).toContain("# <examples>\n" + script() + "\n# </examples>");
});

test("splits a line", () => {
  expect(parts("Set `a` to **On**, see [b](https://b.example).").map((p) => [p.kind, p.text])).toEqual([["text", "Set "], ["code", "a"], ["text", " to "], ["bold", "On"], ["text", ", see "], ["link", "b"], ["text", "."]]);
});

test.each(Object.entries(guides))("%s is complete", (_, g) => {
  expect(g.steps.length).toBeGreaterThan(1);
  for (const [, to] of g.links ?? []) expect(to).toMatch(/^https:\/\//);
  for (const t of [...g.steps, ...(g.before ?? [])]) expect(parts(t).filter((p) => p.kind === "text").map((p) => p.text).join("")).not.toMatch(/[`*[\]]/);
});
