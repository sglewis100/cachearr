import { expect, test } from "vitest";
import type { Profile, RuleKind } from "./api";
import { summary } from "./rules";

const kinds: RuleKind[] = [{ id: "group", label: "Release group", options: [] }, { id: "hdr", label: "HDR", options: [{ value: "DV", label: "Dolby Vision only" }] }, { id: "word", label: "Word", options: [] }];
const p: Profile = { id: "x", name: "X", description: "", base: "small", maxGB: 5, highest: 1080, lowest: 0, target: 80, preferred: [], rules: [], builtIn: false, changed: false, movies: 0, shows: 0, default: false };

test("a profile is summed up in one line", () => {
  expect(summary(p, kinds)).toBe("Up to 1080p. Files up to 5 GB. Good enough at 80 points.");
  expect(summary({ ...p, preferred: ["A", "B", "C", "D", "E"], rules: [{ kind: "group", value: "YTS", block: true, points: 0 }, { kind: "hdr", value: "DV", block: false, points: 40 }, { kind: "word", value: "HC", block: true, points: 0 }] }, kinds))
    .toBe("Up to 1080p. Files up to 5 GB. Good enough at 80 points. Blocks: YTS, “HC”. Penalties: Dolby Vision only (−40). Prefers: A, B, C and 2 more.");
});

test("the resolutions a profile allows are spelled out", () => {
  const says = (highest: number, lowest: number) => summary({ ...p, highest, lowest }, kinds).split(".")[0];
  expect([says(0, 0), says(2160, 0), says(0, 720), says(2160, 1080), says(1080, 1080)]).toEqual(["Any resolution", "Up to 4K", "720p or higher", "1080p to 4K", "Only 1080p"]);
});
