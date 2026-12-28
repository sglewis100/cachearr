-- Titles chosen from Sonarr and Radarr, added to the library a few at a time.
CREATE TABLE imports (
  id         INTEGER PRIMARY KEY,
  source_id  TEXT NOT NULL,             -- the integration
  source     TEXT NOT NULL,             -- its name then
  outside_id INTEGER NOT NULL,          -- the title's number there
  show       INTEGER NOT NULL,
  tmdb_id    INTEGER NOT NULL,          -- or 0 until it's looked up
  tvdb_id    INTEGER NOT NULL,
  title      TEXT NOT NULL,
  year       INTEGER NOT NULL,
  profile    TEXT NOT NULL,
  get        TEXT NOT NULL,             -- for shows, which episodes to get
  monitored  INTEGER NOT NULL,
  follow     INTEGER NOT NULL,
  actor      TEXT NOT NULL,
  status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting','working','done','skipped','failed')),
  note       TEXT NOT NULL DEFAULT '',
  title_id   TEXT NOT NULL DEFAULT '',  -- in the library
  tries      INTEGER NOT NULL DEFAULT 0,
  next_at    INTEGER NOT NULL DEFAULT 0,
  told       INTEGER NOT NULL DEFAULT 0,  -- whether its end was part of the news
  created_at INTEGER NOT NULL,
  started_at INTEGER NOT NULL DEFAULT 0,
  ended_at   INTEGER NOT NULL DEFAULT 0,
  UNIQUE (source_id, outside_id)
);
CREATE INDEX imports_status ON imports(status);
CREATE INDEX imports_title ON imports(title_id);
