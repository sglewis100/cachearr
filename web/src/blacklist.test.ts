import { expect, test } from "vitest";
import { why } from "./blacklist";

test("says why a release is left alone, and that other services aren't affected", () => {
  const refused = { service: "realdebrid", reason: "Real-Debrid doesn't allow this release.", until: 0, kind: "good" as const };
  expect(why(refused, true)).toBe("Real-Debrid doesn't allow this release, so Cachearr won't try it there again. Your other services can still use it.");
  expect(why(refused, false)).toBe("Real-Debrid doesn't allow this release, so Cachearr won't try it there again.");
  expect(why({ ...refused, reason: "The debrid service doesn't allow this release." }, false)).toBe("Real-Debrid doesn't allow this release, so Cachearr won't try it there again.");
  expect(why({ ...refused, service: "torbox", reason: "TorBox removed it." }, false)).toBe("TorBox removed it. Never used on TorBox again.");
  expect(why({ ...refused, service: "*", kind: "wrong", reason: "sam reported it as wrong for Elf." }, true)).toBe("sam reported it as wrong for Elf.");
});
