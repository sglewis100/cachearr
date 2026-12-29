import { expect, test } from "vitest";
import { single } from "./api";

test("a burst of hints asks once more, not once each", async () => {
  let asked = 0, running = 0, most = 0;
  const load = single(async () => {
    asked++; most = Math.max(most, ++running);
    await new Promise((r) => setTimeout(r, 5));
    running--;
  });
  await Promise.all(Array.from({ length: 200 }, load));
  expect([asked, most]).toEqual([2, 1]);
  await load();
  expect(asked).toBe(3);
});
