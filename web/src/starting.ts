import type { Adapter, Integration } from "./api";
import { anotherDecypharr, ownDecypharr, type Spread, type Start } from "./mounts";

// Fills in what the earlier steps already tell: which debrid services there are, and what still needs a mount.
export function starting(a: Pick<Adapter, "type" | "name">, all: Pick<Integration, "kind" | "type" | "name" | "settings">[], spread: Spread[]): Start | undefined {
  const mounts = all.filter((i) => i.kind === "mount") as Integration[], debrid = [...new Set(all.filter((i) => i.kind === "debrid" && i.type !== "usenet").map((i) => i.type))];
  const bare = spread.find((x) => !x.mount);
  if (a.type === "decypharr") {
    if (!mounts.some((m) => m.type === "decypharr")) return debrid.length ? { name: a.name, values: { mount_path: `/mounts/${debrid[0]}`, ...Object.fromEntries(["torbox", "realdebrid", "alldebrid"].map((d) => [d, debrid.includes(d) ? d : ""])) } } : undefined;
    return bare ? ownDecypharr(bare, mounts) : anotherDecypharr(mounts);
  }
  if (a.type === "rdtclient") {
    const service = bare?.type ?? debrid[0];
    return service ? { name: a.name, values: { service, mount_path: service === "torbox" ? "/mounts/torbox-webdav" : `/mounts/${service}` } } : undefined;
  }
  return undefined;
}
