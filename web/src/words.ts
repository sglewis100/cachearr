import type { Activity } from "./api";

// Someone's name with the username they sign in with, or just the username.
export const person = (username: string, name?: string) => (name && name !== username ? `${name} (${username})` : username);

// The same for someone in the history, who may be gone by now.
export const former = (username: string, name: string | undefined, deleted: boolean) => person(username, name) + (deleted ? " (Deleted)" : "");
export const actor = (e: Activity) => former(e.actor, e.actorName, !e.actorId && e.actor !== "Cachearr");

// How much of a show is there, as in "204 episodes ready (0 episodes missing, 7 specials missing)".
// Specials are off unless asked for, so all that have aired without a file count as missing.
export function tally(list: { season: number; status: string; airAt: number; copy?: { health: string } | null }[], now = Date.now() / 1000) {
  const count = (n: number, one: string) => `${n} ${one}${n === 1 ? "" : "s"}`;
  const episodes = list.filter((e) => e.season > 0), specials = list.filter((e) => e.season === 0);
  const has = (l: typeof list, status: string) => l.filter((e) => e.status === status).length;
  const aired = (e: { airAt: number }) => e.airAt !== 0 && e.airAt <= now;
  const old = has(episodes, "old");
  const skipped = episodes.filter((e) => e.status === "skipped" && aired(e)).length;
  const ready = [count(has(episodes, "ready"), "episode"), has(specials, "ready") && count(has(specials, "ready"), "special")].filter(Boolean).join(" and ");
  const broken = list.filter((e) => e.copy?.health === "broken" || e.copy?.health === "wrong").length;
  const lacking = [broken && `${broken} with a broken file`, `${count(has(episodes, "missing"), "episode")} missing`, skipped && `${count(skipped, "episode")} not wanted`, old && `${count(old, "older episode")} not kept`,
    specials.length > 0 && `${count(specials.filter((e) => e.status !== "ready" && aired(e)).length, "special")} missing`].filter(Boolean).join(", ");
  return `${ready} ready (${lacking})`;
}

// How a search for everything missing went. When nothing turned up, the reason noted for the first episode says why.
export function outcome(wanted: number, left: { note: string }[]) {
  const found = wanted - left.length;
  if (!left.length) return wanted === 1 ? "Found the missing episode." : `Found all ${wanted} missing episodes.`;
  if (!found) return `${left[0]!.note || "Nothing found yet."} Cachearr will keep looking.`;
  return `Found ${found} of ${wanted} missing episodes. Cachearr will keep looking for the rest.`;
}

// The line about what airs next, as in "Season 2, Episode 3 - The Man Arrives airs on Tuesday, 3/12/2026".
export function upcoming(e: { season: number; number: number; title: string; aired: string }, now = new Date(), locale?: string) {
  const at = new Date(e.aired + "T00:00:00"), today = new Date(now.getFullYear(), now.getMonth(), now.getDate());
  const title = /^(tba|tbd|episode \d+)?$/i.test(e.title.trim()) ? "" : ` - ${e.title.trim()}`;
  const day = `${at.toLocaleDateString(locale, { weekday: "long" })}, ${at.toLocaleDateString(locale)}`;
  return `Season ${e.season}, Episode ${e.number}${title} ${at < today ? "aired" : "airs"} on ${day}`;
}

// A time in a video, such as 1:02:09.
export function clock(seconds: number) {
  const s = Math.max(0, Math.floor(seconds)), two = (n: number) => String(n).padStart(2, "0");
  return s >= 3600 ? `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}` : `${Math.floor(s / 60)}:${two(s % 60)}`;
}

// "English" for a file's "eng".
export function language(tag: string) {
  if (!tag) return "";
  try { return new Intl.DisplayNames(undefined, { type: "language" }).of(tag) ?? tag; } catch { return tag; }
}

// A length far from the expected one hints at the wrong video. Listed times often include ads, so a little shorter is normal.
export function lengthNote(seconds: number, minutes: number) {
  const runs = seconds / 60;
  if (!(minutes > 0 && runs > 0) || Math.abs(runs - minutes) < 5 || (runs > minutes * 0.65 && runs < minutes * 1.35)) return "";
  return `This runs ${Math.round(runs)} min, but it should be about ${minutes} min. It may be the wrong video.`;
}

// "TorBox and Real-Debrid", or "A, B and C".
export const listed = (names: string[]) => (names.length > 1 ? `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}` : names.join());

// How much reading the checks do. Each one reads three small pieces of a file.
export function pace(total: number, days: number) {
  if (!(days >= 1)) return "";
  const n = Math.ceil(total / days);
  return `That's about ${n} ${n === 1 ? "file" : "files"} a day. Each check reads the start, the end and two random places in between, not the whole file. New files are checked sooner, and files on TorBox at least every 21 days, so TorBox keeps them.`;
}

// How each kind of event reads after the name of whoever did it.
export const words: Record<string, (e: Activity) => string> = {
  "user.created": (e) => `added the user ${person(e.subject, e.subjectName)}`,
  "user.signed_in": () => "signed in",
  "user.signed_out": () => "signed out",
  "user.role_changed": (e) => `changed the role of ${person(e.subject, e.subjectName)}: ${e.detail}`,
  "user.disabled": (e) => `turned off sign-in for ${person(e.subject, e.subjectName)}`,
  "user.enabled": (e) => `turned on sign-in for ${person(e.subject, e.subjectName)}`,
  "user.password_reset": (e) => `set a new password for ${person(e.subject, e.subjectName)}`,
  "user.password_changed": () => "changed their password",
  "user.two_factor_on": () => "turned on two-step sign-in",
  "user.two_factor_off": (e) => (e.actor === e.subject ? "turned off two-step sign-in" : `turned off two-step sign-in for ${person(e.subject, e.subjectName)}`),
  "user.unlocked": (e) => `ended the wait after wrong passwords for ${person(e.subject, e.subjectName)}`,
  "user.recovery_key_used": () => "used a recovery key",
  "user.recovery_keys_renewed": () => "got new recovery keys",
  "user.key_added": (e) => `made the API key ${e.detail}`,
  "user.key_removed": (e) => `deleted the API key ${e.detail}`,
  "user.details_changed": (e) => (e.actor === e.subject ? `changed their ${e.detail}` : `changed the ${e.detail} of ${person(e.subject, e.subjectName)}`),
  "user.viewer_linked": (e) => `linked ${e.detail} to ${person(e.subject, e.subjectName)}`,
  "user.viewer_unlinked": (e) => `unlinked ${e.detail} from ${person(e.subject, e.subjectName)}`,
  "user.deleted": (e) => `removed the user ${person(e.subject, e.subjectName)}`,
  "integration.added": (e) => `added the service ${e.subject}`,
  "integration.changed": (e) => `changed the service ${e.subject}`,
  "integration.removed": (e) => `removed the service ${e.subject}`,
  "integration.reordered": () => "changed the order of services",
  "integration.health_ok": (e) => `found that ${e.subject} is working`,
  "integration.health_warning": (e) => `found a warning for ${e.subject}: ${e.detail}`,
  "integration.health_error": (e) => `found a problem with ${e.subject}: ${e.detail}`,
  "settings.library_changed": () => "changed the library settings",
  "profile.added": (e) => `added the quality profile ${e.subject}`,
  "profile.changed": (e) => `changed the quality profile ${e.subject}`,
  "profile.restored": () => "restored the original quality profiles",
  "profile.reset": (e) => `reset the quality profile ${e.subject}`,
  "profile.removed": (e) => `deleted the quality profile ${e.subject}`,
  "naming.added": (e) => `added the naming profile ${e.subject}`,
  "naming.changed": (e) => `changed the naming profile ${e.subject}`,
  "naming.removed": (e) => `deleted the naming profile ${e.subject}`,
  "naming.chosen": (e) => `chose the naming profile ${e.subject} for ${e.detail}`,
  "library.order": (e) => `set the episode order to ${e.subject}`,
  "library.switching": () => `started renaming shows to the other episode order`,
  "library.renaming": (e) => `started renaming ${e.subject}`,
  "library.unrenaming": (e) => `started giving ${e.subject} their old names back`,
  "settings.sports_changed": () => "changed the sports settings",
  "sport.archives": (e) => `asked for old events of ${e.subject}: ${e.detail}`,
  "sport.followed": (e) => `followed ${e.subject}${e.detail ? `: ${e.detail}` : ""}`,
  "sport.unfollowed": (e) => `stopped following ${e.subject}${e.detail ? ` in ${e.detail}` : ""}`,
  "sport.changed": (e) => `changed what to get of ${e.subject}${e.detail ? `: ${e.detail}` : ""}`,
  "sport.program_deleted": (e) => `deleted the sports program ${e.subject}`,
  "sport.linked": (e) => `linked ${e.subject}: ${e.detail}`,
  "sport.lost": (e) => `found that a file of ${e.subject} is gone: ${e.detail}`,
  "sport.expired": (e) => `removed ${e.subject}, as it got too old`,
  "sport.removed": (e) => `removed ${e.subject}`,
  "sport.picture": (e) => `changed the picture of ${e.subject}`,
  "movie.added": (e) => `added ${e.subject}`,
  "movie.refreshed": (e) => `refreshed the metadata of ${e.subject}`,
  "show.refreshed": (e) => `refreshed the metadata of ${e.subject}`,
  "movie.removed": (e) => `removed ${e.subject}`,
  "movie.retitled": (e) => `changed the title of ${e.subject} to ${e.detail}`,
  "movie.profile_changed": (e) => `changed the quality of ${e.subject} to ${e.detail}`,
  "movie.backup_upgraded": (e) => `replaced a backup copy of ${e.subject} with a better one: ${e.detail}`,
  "show.backup_upgraded": (e) => `replaced backup copies of ${e.subject} with better ones. ${e.detail}`,
  "movie.upgraded": (e) => `upgraded ${e.subject} to a better file: ${e.detail}`,
  "show.upgraded": (e) => `upgraded ${e.subject} to a better file. ${e.detail}`,
  "movie.linked": (e) => `linked ${e.subject}: ${e.detail}`,
  "movie.release_failed": (e) => `skipped a release of ${e.subject}. ${e.detail}`,
  "movie.releases_failed": (e) => { const [n, ...why] = e.detail.split("\n"); return `skipped ${n} releases of ${e.subject}. ${why.join(" ")}`; },
  "movie.wanted": (e) => `chose to get ${e.subject}`,
  "movie.unwanted": (e) => `chose not to look for ${e.subject}`,
  "show.confirmed": (e) => `confirmed that the file of ${e.detail} of ${e.subject} is right`,
  "show.completed": (e) => `added the missing parts of an episode of ${e.subject}. ${e.detail}`,
  "show.backups_forgotten": (e) => `forgot ${e.detail} backup ${e.detail === "1" ? "copy" : "copies"} of ${e.subject} that held the wrong episode`,
  "movie.server_told": (e) => `told ${e.detail} about the change`,
  "movie.server_failed": (e) => `couldn't update ${e.detail}`,
  "movie.imported": (e) => `imported ${e.subject}`,
  "show.imported": (e) => `imported ${e.subject}`,
  "import.started": (e) => `started importing ${e.detail} from ${e.subject}`,
  "import.finished": (e) => `finished an import. ${e.detail}`,
  "show.added": (e) => `added ${e.subject}`,
  "show.removed": (e) => `removed ${e.subject}`,
  "show.linked": (e) => `linked ${e.subject}. ${e.detail}`,
  "movie.found": (e) => `added a file from the folder of ${e.subject}: ${e.detail}`,
  "show.found": (e) => `added a file from the folder of ${e.subject}. ${e.detail}`,
  "movie.dropped": (e) => `let go of the file of ${e.subject} to look for another`,
  "show.dropped": (e) => `let go of files of ${e.subject} to look for others. ${e.detail}`,
  "show.taken_out": (e) => `took files of ${e.subject} out of the library. ${e.detail}`,
  "show.kind_changed": (e) => `set ${e.subject} to be searched by ${e.detail}`,
  "show.keep_changed": (e) => `set ${e.subject} to keep ${e.detail}`,
  "show.trimmed": (e) => `removed older episodes of ${e.subject}: ${e.detail}`,
  "show.followed": (e) => `turned on new episodes of ${e.subject}`,
  "show.unfollowed": (e) => `turned off new episodes of ${e.subject}`,
  "show.kept": (e) => `chose to get ${e.detail} of ${e.subject} and always keep it`,
  "show.unkept": (e) => `stopped always keeping ${e.detail} of ${e.subject}`,
  "show.wanted": (e) => `chose to get ${e.detail} of ${e.subject}`,
  "show.unwanted": (e) => `chose not to get ${e.detail} of ${e.subject}`,
  "movie.backup": (e) => `added a backup copy of ${e.subject}: ${e.detail}`,
  "movie.switched": (e) => `switched ${e.subject} to its backup copy: ${e.detail}`,
  "movie.backup_lost": (e) => `found that a backup copy of ${e.subject} is broken: ${e.detail}`,
  "show.backup": (e) => `added backup copies of ${e.subject}. ${e.detail}`,
  "show.reordered": (e) => `put episodes of ${e.subject} in the right order. ${e.detail}`,
  "show.switched": (e) => `switched ${e.subject} to its backup copy. ${e.detail}`,
  "show.backup_lost": (e) => `found that a backup copy of ${e.subject} is broken. ${e.detail}`,
  "movie.stood_in": (e) => `switched ${e.subject} to its backup copy while repairs are paused: ${e.detail}`,
  "show.stood_in": (e) => `switched ${e.subject} to its backup copy while repairs are paused. ${e.detail}`,
  "movie.broken": (e) => `found that the file of ${e.subject} is broken: ${e.detail}`,
  "movie.recovered": (e) => `found that the file of ${e.subject} works again`,
  "movie.reported": (e) => `reported the file of ${e.subject} as wrong: ${e.detail}`,
  "movie.relinked": (e) => `put back the deleted link of ${e.subject}`,
  "show.broken": (e) => `found a broken file of ${e.subject}. ${e.detail}`,
  "show.recovered": (e) => `found that a file of ${e.subject} works again: ${e.detail}`,
  "show.reported": (e) => `reported a file of ${e.subject} as wrong. ${e.detail}`,
  "show.relinked": (e) => `put back a deleted link of ${e.subject}: ${e.detail}`,
  "health.paused": (e) => `paused automatic repairs. ${e.detail}`,
  "health.help": (e) => `kept automatic repairs paused, and needs your help. ${e.detail}`,
  "health.stood_in": (e) => `switched to backups while repairs are paused. ${e.detail.charAt(0).toUpperCase() + e.detail.slice(1)}`,
  "health.continued": (e) => `started automatic repairs again. ${e.detail}`,
  "health.recovered": () => "started automatic repairs again, because the files can be read",
  "health.moved": (e) => `moved ${e.detail} ${e.detail === "1" ? "file" : "files"} on ${e.subject} to the mount it uses now`,
  "health.astray": (e) => `gave up on ${e.detail} backup ${e.detail === "1" ? "copy" : "copies"} that a new mount doesn't have, and will look for new ones`,
  "health.resumed": () => "started automatic repairs again",
  "release.allowed": (e) => `allowed a release again: ${e.subject}`,
  "movie.not_found": (e) => `found nothing for ${e.subject} after several searches. ${e.detail}`,
  "show.not_found": (e) => `found nothing for ${e.detail} of ${e.subject} after several searches`,
  "movie.repair_failed": (e) => `found no replacement for the broken file of ${e.subject} yet. ${e.detail}`,
  "show.repair_failed": (e) => `found no replacement for ${e.detail} of ${e.subject} yet`,
  "release.blocked": (e) => `blocked the release ${e.subject}: ${e.detail}`,
  "request.created": (e) => `requested ${e.subject}`,
  "request.approved": (e) => `approved a request for ${e.subject}`,
  "request.declined": (e) => `declined a request for ${e.subject}${e.detail && `: ${e.detail}`}`,
  "request.withdrawn": (e) => `took back a request for ${e.subject}`,
  "user.requests_changed": (e) => `changed the request settings of ${person(e.subject, e.subjectName)}`,
  "bazarr.key_changed": () => "replaced the key that Bazarr uses",
  "integration.expiring": (e) => `found that the plan for ${e.subject} ends soon. ${e.detail}`,
  "integration.notices_changed": (e) => `changed what ${e.subject} sends`,
  "settings.requests_changed": () => "changed the request settings",
  "app_backup.made": (e) => `backed up Cachearr to ${e.subject}`,
  "app_backup.failed": (e) => `couldn't back up Cachearr to ${e.subject}: ${e.detail}`,
  "app_backup.restored": (e) => `restored the backup of Cachearr from ${new Date(e.detail).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" })}`,
  "app_backup.settings_changed": (e) => e.subject ? `changed the backup schedule of ${e.subject}` : e.detail === "The password." ? "changed the backup password" : "changed the backup settings",
  "settings.inbox_changed": () => "changed what the Notifications page shows",
  "settings.address_changed": (e) => (e.detail ? `set Cachearr's address to ${e.detail}` : "removed Cachearr's address"),
  "settings.reach_changed": (e) => `changed where apps can connect from: ${e.detail}`,
  "settings.proxies_changed": (e) => (e.detail ? `set the trusted proxies to ${e.detail}` : "removed the trusted proxies"),
  "skin.shared": (e) => `shared the skin ${e.subject} with everyone`,
  "skin.changed": (e) => `changed the shared skin ${e.subject}`,
  "skin.removed": (e) => `deleted the shared skin ${e.subject}`,
  "settings.lists_changed": () => "changed which lists there are",
  "settings.timing_changed": () => "changed the timing settings",
  "settings.health_changed": () => "changed the file check settings",
  "settings.appearance_changed": () => "changed the default theme",
  "settings.home_changed": () => "changed what Home shows",
};

// What an entry says, cut around the person or title it's about, so that name can be a link.
export function around(e: Activity): { before: string; name: string; after: string } {
  const say = words[e.action], user = e.action.startsWith("user.");
  if (!say) return { before: `${e.action} ${e.subject}`, name: "", after: "" };
  if (!e.subject || (user && e.actor === e.subject)) return { before: say(e), name: "", after: "" };
  const [before = "", after] = say({ ...e, subject: "\u0001", subjectName: undefined }).split("\u0001");
  return after === undefined ? { before: say(e), name: "", after: "" } : { before, name: user ? former(e.subject, e.subjectName, !e.subjectId && e.action !== "user.deleted") : e.subject, after };
}

// Kinds of activity to choose from, by the start of their actions. The first that fits counts.
const kindsOf: [string, RegExp][] = [
  ["Requests", /^request\./],
  ["Signing in and passwords", /^user\.(signed|password|two_factor|recovery|key|unlocked)/],
  ["Users", /^user\./],
  ["Titles added, changed or removed", /^import\.|^(movie|show)\.(added|imported|removed|refreshed|retitled|profile_changed|kind_changed|keep_changed|followed|unfollowed|kept|unkept|wanted|unwanted|trimmed|found|dropped|taken_out)$/],
  ["Sports", /^sport\.|^settings\.sports/],
  ["Broken files and repairs", /^health\.|\.(broken|recovered|reported|relinked|switched|repair_failed|backup_lost)$/],
  ["Backups and upgrades", /\.(backup|backup_upgraded|upgraded)$/],
  ["Backups of Cachearr", /^app_backup\./],
  ["Services", /^(integration|bazarr)\.|\.server_/],
  ["Finding and linking files", /^(movie|show|release)\./],
  ["Settings and profiles", /^(settings|profile|naming|library|skin)\./],
];
export const activityKinds = kindsOf.map(([name]) => name);
export const activityKind = (action: string) => kindsOf.find(([, r]) => r.test(action))?.[0];
export const actionsOf = (kind: string) => Object.keys(words).filter((a) => activityKind(a) === kind);

// The words of a search, each with the actions that are described with it.
export function searchWords(text: string) {
  const blank: Activity = { id: 0, at: 0, action: "", actor: "", subject: "", detail: "" };
  return [...new Set(text.toLowerCase().split(/\s+/).filter(Boolean))].slice(0, 12).map((w) => ({ text: w, actions: Object.keys(words).filter((a) => words[a]!(blank).toLowerCase().includes(w)) }));
}

// How a request is getting on, and the color for it.
export function requestState(r: { status: string; state: string; kind: string }): [string, string] {
  if (r.status === "pending") return ["Waiting for approval", "warning"];
  if (r.status === "declined") return ["Declined", "error"];
  if (r.state === "ready") return [r.kind === "show" ? "Episodes are ready to watch" : "Ready to watch", "ok"];
  if (r.state === "waiting") return ["Approved, not released yet", "unknown"];
  if (r.state === "later") return ["Approved, not being looked for yet", "unknown"];
  if (r.state === "removed") return ["Approved, but no longer in the library", "unknown"];
  return ["Approved, looking for it", "accent"];
}

// What a show has and lacks, for its card in the list: a line for the episodes, and one for the specials if any are wanted.
export function counts(s: { working: boolean; ready: number; missing: number; specialsReady: number; specialsMissing: number; searching: number; specialsSearching: number; broken: number; next: unknown; unaired?: number }): [string, string][] {
  const line = (ready: number, missing: number, searching: number, one: string): [string, string] => [`${ready} ${one}${ready === 1 ? "" : "s"} ready, ${searching ? `${searching}\u00a0searching, ` : ""}${missing - searching}\u00a0missing`, missing ? "warning" : "ok"];
  const episodes = s.ready - s.specialsReady, lacking = s.missing - s.specialsMissing, specials = s.specialsReady + s.specialsMissing > 0;
  const lines: [string, string][] = [];
  if (s.working) lines.push(["Working on it", "accent"]);
  if (s.broken) lines.push([`${s.broken} broken`, "error"]);
  if (episodes + lacking > 0) lines.push(line(episodes, lacking, s.searching - s.specialsSearching, "episode"));
  if (specials) lines.push(line(s.specialsReady, s.specialsMissing, s.specialsSearching, "special"));
  return lines.length ? lines : [s.next ? ["Not aired yet", "unknown"] : ["Nothing chosen yet", "unknown"]];
}

// Whether a picture's visible part is nearly white ("light"), nearly black ("dark"), or neither. It takes red, green, blue and opacity in turn.
export function brightness(data: ArrayLike<number>): "light" | "dark" | "" {
  let sum = 0, seen = 0;
  for (let n = 0; n < data.length; n += 4) {
    const a = data[n + 3]! / 255;
    sum += (a * (0.2126 * data[n]! + 0.7152 * data[n + 1]! + 0.0722 * data[n + 2]!)) / 255;
    seen += a;
  }
  const mean = seen ? sum / seen : 0.5;
  return mean > 0.7 ? "light" : mean < 0.25 ? "dark" : "";
}

export type News = { changed: boolean; added: number; updated: number };

// What a refresh of a title's details brought.
export function news(n: News) {
  const parts = [n.added && `${n.added} new ${n.added === 1 ? "episode" : "episodes"}`, n.updated && `${n.updated} ${n.updated === 1 ? "episode" : "episodes"} updated`].filter(Boolean).join(", ");
  return parts ? `${parts}.` : n.changed ? "The details were updated." : "Nothing had changed.";
}

// How long something takes, as in "10 minutes" or "6 hours".
export const length = (seconds: number) => {
  const [n, one] = seconds % 3600 === 0 ? [seconds / 3600, "hour"] : [Math.round(seconds / 60), "minute"];
  return `${n} ${one}${n === 1 ? "" : "s"}`;
};

const hour = (d: Date) => d.toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit" });
const day = (d: Date) => d.toLocaleDateString(undefined, { month: "short", day: "numeric" });

// A time that has been: only the time if it's today.
export const when = (at: number, now = new Date()) => { const d = new Date(at * 1000); return d.toDateString() === now.toDateString() ? hour(d) : `${day(d)}, ${hour(d)}`; };

// A time that's coming.
export const soon = (at: number, now = new Date()) => {
  const d = new Date(at * 1000), minutes = Math.ceil((d.getTime() - now.getTime()) / 60_000);
  if (minutes < 1) return "any moment";
  if (minutes < 60) return `in ${minutes} ${minutes === 1 ? "minute" : "minutes"}`;
  const next = new Date(now); next.setDate(now.getDate() + 1);
  return d.toDateString() === now.toDateString() ? `at ${hour(d)}` : d.toDateString() === next.toDateString() ? `tomorrow, ${hour(d)}` : `${day(d)}, ${hour(d)}`;
};
