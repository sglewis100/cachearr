import { useEffect, useMemo, useRef, useState } from "react";

import type { Skin } from "./skins";

export type Permission = string;
export type User = { id: string; username: string; name: string; email: string; role: string; disabled: boolean; mode: "" | "auto" | "day" | "night"; skin: string; createdAt: number; twoFactor: boolean; recoveryKeysLeft: number; requestLimit: number; autoApprove: boolean; permissions?: Permission[] };
export type Role = { id: string; name: string; permissions: Permission[] };
export type Status = { setupRequired: boolean; appearance: { mode: "auto" | "day" | "night"; skin: string }; skin?: Skin | null; version: string };
export type Field = { key: string; label: string; type: "text" | "secret" | "url" | "number" | "bool" | "select" | "folder"; required: boolean; help?: string; link?: string; default?: string; options?: { value: string; label: string }[] };
export type Adapter = { kind: string; type: string; name: string; description: string; capabilities: string[]; fields: Field[] };
export type Health = { state: "unknown" | "ok" | "warning" | "error"; message?: string; fix?: string; details?: { label: string; value: string }[]; expiresAt?: number };
export type Integration = { id: string; kind: string; type: string; name: string; enabled: boolean; priority: number; settings: Record<string, string>; secretsSet: string[]; health: Health; checkedAt: number };
export type Point = { label: string; value: string; got: number; max: number };
export type Rule = { kind: string; value: string; block: boolean; points: number };
export type RuleKind = { id: string; label: string; options: { value: string; label: string }[] };
export type Profile = { id: string; name: string; description: string; base: string; maxGB: number; highest: number; lowest: number; target: number; preferred: string[]; rules: Rule[]; builtIn: boolean; changed: boolean; movies: number; shows: number; default: boolean };
export type HomeBlock = { id: string; on: boolean };
export type LibrarySettings = { folder: string; shows: string; profile: string; available: "digital" | "physical" | "cinema"; missing: string; missingShows: string; sportsOn: boolean; sports: string; missingSports: string };
export type Activity = { id: number; at: number; actor: string; action: string; subject: string; detail: string; actorName?: string; subjectName?: string; actorId?: string; subjectId?: string; title?: string; episode?: string };

export class ApiError extends Error {
  constructor(message: string, readonly status: number, readonly fields: Record<string, string> = {}) { super(message); }
}

export const signedOut = new EventTarget();

export async function api<T>(method: string, path: string, body?: unknown, signal?: AbortSignal, more?: Record<string, string>): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, { method, headers: { ...more, ...(body !== undefined && { "Content-Type": "application/json" }) }, body: body === undefined ? undefined : JSON.stringify(body), signal });
  } catch {
    throw new ApiError("Couldn't reach Cachearr. Check that it's running.", 0);
  }
  const data = await res.json().catch(() => null);
  if (res.ok) return data as T;
  if (res.status === 401 && path !== "/api/session") signedOut.dispatchEvent(new Event("out"));
  throw new ApiError(data?.error ?? "Something went wrong.", res.status, data?.fields);
}

export const message = (e: unknown) => (e instanceof Error ? e.message : "Something went wrong.");

// Live hints: the server names what changed, and pages showing it fetch it again.
const listeners = new Set<(topic: string) => void>();
export function startLive() {
  const s = new EventSource("/api/stream");
  let opened = false;
  s.onopen = () => { if (opened) listeners.forEach((l) => l("*")); opened = true; }; // catch up after a break
  s.onmessage = (e) => listeners.forEach((l) => l(e.data));
  return () => s.close();
}

// One at a time: however many calls come in while one runs, a single one follows it.
export function single(load: () => Promise<void>) {
  let now: Promise<void> | undefined, next: Promise<void> | undefined;
  const start = () => now = load().finally(() => { now = undefined; });
  return (): Promise<void> => now ? next ??= now.then(() => { next = undefined; return start(); }) : start();
}

// With several topics, separated by spaces, a hint about any of them counts.
export function useApi<T>(path: string, topic?: string) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState("");
  const latest = useRef(0);
  const reload = useMemo(() => single(async () => {
    if (!path) return; // nothing to ask for
    const n = ++latest.current;
    try {
      const d = await api<T>("GET", path);
      if (n === latest.current) { setData(d); setError(""); }
    } catch (e) { if (n === latest.current) setError(message(e)); }
  }), [path]);
  useEffect(() => {
    void reload();
    const l = (t: string) => { if (topic?.split(" ").includes(t) || t === "*") void reload(); };
    listeners.add(l);
    return () => { listeners.delete(l); latest.current++; };
  }, [reload, topic]);
  return { data, error, reload };
}
