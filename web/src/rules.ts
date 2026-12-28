import type { Profile, Rule, RuleKind } from "./api";

const name = (r: Rule, kinds: RuleKind[]) => kinds.find((k) => k.id === r.kind)?.options.find((o) => o.value === r.value)?.label ?? (r.kind === "word" ? `“${r.value}”` : r.value);
const few = (names: string[]) => (names.length > 3 ? `${names.slice(0, 3).join(", ")} and ${names.length - 3} more` : names.join(", "));

export const resolution = (n: number) => (n === 2160 ? "4K" : n === 480 ? "480p" : `${n}p`);

function limits({ highest, lowest }: Profile) {
  if (highest && highest === lowest) return `Only ${resolution(highest)}.`;
  if (highest && lowest) return `${resolution(lowest)} to ${resolution(highest)}.`;
  return highest ? `Up to ${resolution(highest)}.` : lowest ? `${resolution(lowest)} or higher.` : "Any resolution.";
}

// One line about what a profile does, for the list.
export function summary(p: Profile, kinds: RuleKind[]) {
  const blocks = p.rules.filter((r) => r.block).map((r) => name(r, kinds));
  const penalties = p.rules.filter((r) => !r.block).map((r) => `${name(r, kinds)} (\u2212${r.points})`);
  return [limits(p), `Files up to ${p.maxGB} GB.`, `Good enough at ${p.target} points.`, blocks.length && `Blocks: ${few(blocks)}.`, penalties.length && `Penalties: ${few(penalties)}.`, p.preferred.length && `Prefers: ${few(p.preferred)}.`].filter(Boolean).join(" ");
}
