import { expect, test } from "vitest";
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
