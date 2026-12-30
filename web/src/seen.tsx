import { useApi } from "./api";

type Seen = { movies: string[]; shows: string[]; episodes: Record<string, string[]> };

// What the person signed in has watched of the library. It's empty if they don't want marks.
export const useSeen = () => useApi<Seen>("/api/me/seen", "viewing").data;

// The mark in the corner of a poster.
export const SeenMark = () => <span className="seen"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 8.5 6.5 12 13 4.5" /></svg><span className="hidden">Watched</span></span>;
