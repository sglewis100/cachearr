-- Bazarr knows titles only by whole numbers, as Sonarr and Radarr give them. A number is never used twice.
CREATE TABLE numbers (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  title_id TEXT NOT NULL,              -- a movie or show
  season   INTEGER NOT NULL DEFAULT -1, -- of an episode, or -1 for the title itself
  number   INTEGER NOT NULL DEFAULT -1,
  UNIQUE (title_id, season, number)
);
