// The one place colors are defined. Pages use the names, never a fixed color.
export type Colors = {
  bg: string; surface: string; raised: string; line: string; text: string; muted: string;
  accent: string; onAccent: string; good: string; warn: string; bad: string; logoStandby: string; logoLinked: string;
};
export type Skin = { id: string; name: string; day: Colors; night: Colors };

// Status colors are shared, so good, warning and failed look the same in every skin.
const dayStatus = { good: "#17663a", warn: "#8a4b00", bad: "#b3261e" };
const nightStatus = { good: "#6fd694", warn: "#f3b75c", bad: "#ff9b92" };

export const skins: Skin[] = [
  {
    id: "standby", name: "Standby",
    day: { bg: "#eef3f2", surface: "#ffffff", raised: "#e2ebe9", line: "#c5d3d0", text: "#12211f", muted: "#4d615d", accent: "#0f6b64", onAccent: "#ffffff", ...dayStatus, logoStandby: "#0f766e", logoLinked: "#e08a1e" },
    night: { bg: "#0d1518", surface: "#142026", raised: "#1d2c33", line: "#30444c", text: "#e6efee", muted: "#9db1b0", accent: "#2dc5b4", onAccent: "#05201d", ...nightStatus, logoStandby: "#2dc5b4", logoLinked: "#f6ae4a" },
  },
  {
    id: "slate", name: "Slate",
    day: { bg: "#f0f2f5", surface: "#ffffff", raised: "#e4e8ee", line: "#c8cfd9", text: "#171c24", muted: "#525d6d", accent: "#2f5fb3", onAccent: "#ffffff", ...dayStatus, logoStandby: "#6b7a90", logoLinked: "#2f5fb3" },
    night: { bg: "#101318", surface: "#181d24", raised: "#232a34", line: "#38424f", text: "#e8ecf2", muted: "#a3aebd", accent: "#8bb4ff", onAccent: "#0a1a35", ...nightStatus, logoStandby: "#7f8fa6", logoLinked: "#8bb4ff" },
  },
  {
    id: "marquee", name: "Marquee",
    day: { bg: "#f7f1ec", surface: "#fffdfb", raised: "#efe4db", line: "#dac8bb", text: "#2a1a17", muted: "#6b5550", accent: "#9b2c3f", onAccent: "#ffffff", ...dayStatus, logoStandby: "#9b2c3f", logoLinked: "#d9902f" },
    night: { bg: "#180f11", surface: "#23171a", raised: "#322125", line: "#4d353a", text: "#f6eae6", muted: "#c0a6a3", accent: "#ff94a3", onAccent: "#3a0a14", ...nightStatus, logoStandby: "#e06478", logoLinked: "#f6b85a" },
  },
  {
    id: "contrast", name: "High contrast",
    day: { bg: "#ffffff", surface: "#ffffff", raised: "#ececec", line: "#5c5c5c", text: "#000000", muted: "#333333", accent: "#003fa8", onAccent: "#ffffff", good: "#0b4d28", warn: "#6b3800", bad: "#8f1410", logoStandby: "#000000", logoLinked: "#003fa8" },
    night: { bg: "#000000", surface: "#000000", raised: "#1f1f1f", line: "#a6a6a6", text: "#ffffff", muted: "#d6d6d6", accent: "#ffe14d", onAccent: "#000000", good: "#8dfab3", warn: "#ffc56b", bad: "#ffb3ac", logoStandby: "#ffffff", logoLinked: "#ffe14d" },
  },
];

export type Mode = "auto" | "day" | "night";
export type Appearance = { mode: Mode | ""; skin: string };

// The skins people made, besides the ones above.
export type Custom = Skin & { shared: boolean; mine: boolean; by: string };
let custom: Skin[] = [];
let trying: { day: Colors; night: Colors } | undefined; // what the editor shows on the whole app

// How far apart two colors are, from 1 to 21. Text needs 4.5 to be easy to read.
const lum = (hex: string) => {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0]! + 0.7152 * c[1]! + 0.0722 * c[2]!;
};
export const contrast = (a: string, b: string) => {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p);
  return (x! + 0.05) / (y! + 0.05);
};

export const colorNames: [keyof Colors, string, string][] = [
  ["bg", "Page", "Behind everything"], ["surface", "Menu and boxes", "The menu, windows and cards"], ["raised", "Highlighted rows", "What you point at, and blocks that stand out"], ["line", "Lines", "Borders and dividers"],
  ["text", "Text", "Titles and most text"], ["muted", "Quiet text", "Dates, explanations and details"], ["accent", "Accent", "Links, chosen options and main buttons"], ["onAccent", "Text on accent", "The words on main buttons"],
  ["good", "Good", "Working, ready, saved"], ["warn", "Warning", "Worth a look"], ["bad", "Problem", "Failed or broken"], ["logoStandby", "Logo, front", ""], ["logoLinked", "Logo, back", ""],
];
const called = Object.fromEntries(colorNames.map(([k, name]) => [k, name])) as Record<keyof Colors, string>;

// What would be hard to read or tell apart in a skin.
export function hard(c: Colors): string[] {
  const out: string[] = [];
  const few = (list: string[]) => (list.length > 1 ? `${list.slice(0, -1).join(", ")} and ${list.at(-1)}` : list[0]!);
  for (const fg of ["text", "muted", "accent", "good", "warn", "bad"] as const) {
    const on = (["bg", "surface", "raised"] as const).filter((bg) => contrast(c[fg], c[bg]) < 4.5);
    if (on.length) out.push(`“${called[fg]}” is hard to read on ${few(on.map((k) => `“${called[k]}”`))}.`);
  }
  if (contrast(c.onAccent, c.accent) < 4.5) out.push("The words on main buttons are hard to read.");
  const rgb = (x: string) => [1, 3, 5].map((i) => parseInt(x.slice(i, i + 2), 16)), far = (a: string, b: string) => Math.hypot(...rgb(a).map((v, i) => v - rgb(b)[i]!));
  for (const [a, b] of [["good", "warn"], ["good", "bad"], ["warn", "bad"]] as const) if (far(c[a], c[b]) < 40) out.push(`“${called[a]}” and “${called[b]}” look almost the same.`);
  return out;
}

// Reads a skin from a file. It says what's wrong if it isn't one.
export function readSkin(text: string): { name: string; day: Colors; night: Colors } {
  let x: Record<string, unknown>;
  try { x = JSON.parse(text); } catch { throw new Error("This isn't a skin file."); }
  const take = (when: "day" | "night") => {
    const from = x?.[when] as Record<string, unknown> | undefined;
    return Object.fromEntries(colorNames.map(([k, name]) => {
      const v = typeof from?.[k] === "string" ? (from[k] as string).trim().toLowerCase() : "";
      if (!/^#[0-9a-f]{6}$/.test(v)) throw new Error(from ? `The ${when} color “${name}” is missing or isn't like #1a2b3c.` : "This isn't a skin file.");
      return [k, v];
    })) as Colors;
  };
  return { name: typeof x?.name === "string" ? x.name.trim().slice(0, 40) : "", day: take("day"), night: take("night") };
}

export const cssName = (k: string) => "--" + k.replace(/[A-Z]/g, (c) => "-" + c.toLowerCase());

let current: Appearance = { mode: "auto", skin: "standby" };
const dark = () => window.matchMedia("(prefers-color-scheme: dark)");

function paint() {
  const night = current.mode === "night" || (current.mode !== "day" && dark().matches);
  const skin = trying ?? [...skins, ...custom].find((s) => s.id === current.skin) ?? skins[0]!;
  const root = document.documentElement.style;
  for (const [k, v] of Object.entries(night ? skin.night : skin.day)) root.setProperty(cssName(k), v);
  root.colorScheme = night ? "dark" : "light";
  document.documentElement.dataset.mode = night ? "night" : "day";
}

// The browser remembers the last look only to avoid a flash while the page loads.
export function show(a: Appearance) {
  current = a;
  remember();
  paint();
}

export function setCustom(list: Skin[]) {
  custom = list;
  remember();
  paint();
}

// Shows a skin on the whole app without keeping it, until it's called with nothing.
export function tryOn(s?: { day: Colors; night: Colors }) {
  trying = s;
  paint();
}

export const isNight = () => document.documentElement.dataset.mode === "night";

function remember() {
  const own = custom.find((s) => s.id === current.skin);
  try { localStorage.setItem("appearance", JSON.stringify({ ...current, own })); } catch { /* storage may be off */ }
}

export function startAppearance() {
  try {
    const saved = JSON.parse(localStorage.getItem("appearance") ?? "null");
    if (typeof saved?.mode === "string" && typeof saved?.skin === "string") {
      current = { mode: saved.mode, skin: saved.skin };
      if (saved.own) custom = [{ id: saved.skin, ...readSkin(JSON.stringify(saved.own)) }];
    }
  } catch { /* use the default */ }
  dark().addEventListener("change", paint);
  paint();
}
