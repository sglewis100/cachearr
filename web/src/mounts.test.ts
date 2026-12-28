import { expect, test } from "vitest";
import { starting } from "./starting";
import type { Integration } from "./api";
import { anotherDecypharr, ownDecypharr } from "./mounts";

const saved = [{ type: "decypharr", name: "Decypharr", settings: { mount_path: "/mnt/debrid/torbox/" } }, { type: "decypharr", name: "decypharr 2", settings: {} }] as unknown as Integration[];

test("another Decypharr starts beside the first, with no debrid service named", () => {
  expect(anotherDecypharr([])).toBeUndefined();
  expect(anotherDecypharr(saved)).toEqual({ name: "Decypharr 3", values: { url: "", mount_path: "/mnt/debrid/" } });
});

test("one for a service names only that service", () => {
  const x = { type: "alldebrid", service: "AllDebrid", mount: "Decypharr", with: ["TorBox"], also: [], files: 0, waiting: 0 };
  expect(ownDecypharr(x, saved).values).toEqual({ url: "http://decypharr-alldebrid:8282", mount_path: "/mnt/debrid/alldebrid", torbox: "", alldebrid: "alldebrid" });
});

test("the wizard fills in what it already knows", () => {
  const has = (kind: string, type: string, settings = {}) => ({ kind, type, name: type, settings });
  const rd = has("debrid", "realdebrid"), tb = has("debrid", "torbox"), dec = { type: "decypharr", name: "Decypharr" };
  const spread = (type: string, mount: string) => ({ type, service: type, mount, with: [], also: [], files: 0, waiting: 0 });
  expect(starting(dec, [], [])).toBeUndefined();
  expect(starting(dec, [rd], [spread("realdebrid", "")])?.values).toEqual({ mount_path: "/mounts/realdebrid", torbox: "", realdebrid: "realdebrid", alldebrid: "" });
  const one = has("mount", "decypharr", { mount_path: "/mounts/torbox" });
  expect(starting(dec, [tb, rd, one], [spread("torbox", "Decypharr"), spread("realdebrid", "")])?.values.mount_path).toBe("/mounts/realdebrid");
  expect(starting({ type: "rdtclient", name: "rdt-client" }, [tb], [spread("torbox", "")])?.values).toEqual({ service: "torbox", mount_path: "/mounts/torbox-webdav" });
  expect(starting({ type: "plex", name: "Plex" }, [tb], [])).toBeUndefined();
});
