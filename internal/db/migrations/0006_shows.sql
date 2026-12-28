CREATE TABLE shows (
  id           TEXT PRIMARY KEY,
  tmdb_id      INTEGER NOT NULL UNIQUE,
  title        TEXT NOT NULL,
  year         INTEGER NOT NULL,
  data         TEXT NOT NULL,              -- details from TMDB
  profile      TEXT NOT NULL,
  kind         TEXT NOT NULL CHECK (kind IN ('standard','daily','anime')), -- how its releases are numbered
  follow       INTEGER NOT NULL,           -- 1 if newly announced episodes are wanted
  folder       TEXT NOT NULL DEFAULT '',
  refreshed_at INTEGER NOT NULL,
  created_at   INTEGER NOT NULL
);
CREATE TABLE seasons (
  show_id     TEXT NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
  number      INTEGER NOT NULL,            -- 0 holds the specials
  note        TEXT NOT NULL DEFAULT '',    -- how the latest search ended
  progress    TEXT NOT NULL DEFAULT '',    -- what the running search is doing
  working     INTEGER NOT NULL DEFAULT -1, -- the episode being searched for, 0 for the whole season, or -1
  searched_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (show_id, number)
);
CREATE TABLE episodes (
  show_id     TEXT NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
  season      INTEGER NOT NULL,
  number      INTEGER NOT NULL,
  title       TEXT NOT NULL,
  overview    TEXT NOT NULL,
  aired       TEXT NOT NULL,               -- the date, or empty
  air_at      INTEGER NOT NULL,            -- when it has finished airing, or 0 if unknown
  runtime     INTEGER NOT NULL,
  wanted      INTEGER NOT NULL,
  note        TEXT NOT NULL DEFAULT '',
  misses      INTEGER NOT NULL DEFAULT 0,
  searched_at INTEGER NOT NULL DEFAULT 0,
  next_at     INTEGER NOT NULL DEFAULT 0,
  link        TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (show_id, season, number)
);
CREATE INDEX episodes_due ON episodes(air_at, next_at) WHERE wanted = 1 AND link = '';

-- Every release linked for an episode. At most one per episode is current.
CREATE TABLE episode_copies (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  show_id    TEXT NOT NULL,
  season     INTEGER NOT NULL,
  number     INTEGER NOT NULL,
  service_id TEXT NOT NULL,
  service    TEXT NOT NULL,
  hash       TEXT NOT NULL,
  title      TEXT NOT NULL,
  target     TEXT NOT NULL,
  size       INTEGER NOT NULL,
  score      INTEGER NOT NULL,
  points     TEXT NOT NULL,
  manual     INTEGER NOT NULL DEFAULT 0,
  added      INTEGER NOT NULL,
  current    INTEGER NOT NULL DEFAULT 1,
  linked_at  INTEGER NOT NULL,
  FOREIGN KEY (show_id, season, number) REFERENCES episodes(show_id, season, number) ON DELETE CASCADE
);
CREATE UNIQUE INDEX episode_copies_current ON episode_copies(show_id, season, number) WHERE current = 1;

-- What the latest search of a season (number 0) or an episode found, best first.
CREATE TABLE episode_results (
  show_id TEXT NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
  season  INTEGER NOT NULL,
  number  INTEGER NOT NULL,
  place   INTEGER NOT NULL,
  hash    TEXT NOT NULL,
  title   TEXT NOT NULL,
  indexer TEXT NOT NULL,
  size    INTEGER NOT NULL,
  score   INTEGER NOT NULL,
  points  TEXT NOT NULL,
  service TEXT NOT NULL,
  reason  TEXT NOT NULL,
  covers  TEXT NOT NULL,                   -- the episodes in it, in plain words
  PRIMARY KEY (show_id, season, number, place)
);
