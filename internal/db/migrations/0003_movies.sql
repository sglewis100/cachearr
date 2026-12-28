CREATE TABLE movies (
  id           TEXT PRIMARY KEY,
  tmdb_id      INTEGER NOT NULL UNIQUE,
  title        TEXT NOT NULL,
  year         INTEGER NOT NULL,
  data         TEXT NOT NULL,              -- details from TMDB
  profile      TEXT NOT NULL,
  status       TEXT NOT NULL CHECK (status IN ('waiting','wanted','working','available')),
  note         TEXT NOT NULL DEFAULT '',   -- what's happening, in plain words
  misses       INTEGER NOT NULL DEFAULT 0, -- completed searches that found nothing cached
  searched_at  INTEGER NOT NULL DEFAULT 0,
  next_at      INTEGER NOT NULL DEFAULT 0,
  refreshed_at INTEGER NOT NULL,
  folder       TEXT NOT NULL DEFAULT '',   -- where its files are, once there are any
  link         TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL
);
CREATE INDEX movies_due ON movies(status, next_at);

-- Every release Cachearr has linked. At most one per movie is current.
CREATE TABLE copies (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  movie_id   TEXT NOT NULL REFERENCES movies(id) ON DELETE CASCADE,
  service_id TEXT NOT NULL,
  service    TEXT NOT NULL,                -- its name at the time
  hash       TEXT NOT NULL,
  title      TEXT NOT NULL,
  target     TEXT NOT NULL,
  size       INTEGER NOT NULL,
  score      INTEGER NOT NULL,
  points     TEXT NOT NULL,
  manual     INTEGER NOT NULL DEFAULT 0,
  added      INTEGER NOT NULL,             -- 1 if Cachearr added it, 0 if it was already there
  current    INTEGER NOT NULL DEFAULT 1,
  linked_at  INTEGER NOT NULL
);
CREATE UNIQUE INDEX copies_current ON copies(movie_id) WHERE current = 1;

-- What the latest search found, best first.
CREATE TABLE results (
  movie_id TEXT NOT NULL REFERENCES movies(id) ON DELETE CASCADE,
  place    INTEGER NOT NULL,
  hash     TEXT NOT NULL,
  title    TEXT NOT NULL,
  indexer  TEXT NOT NULL,
  size     INTEGER NOT NULL,
  score    INTEGER NOT NULL,
  points   TEXT NOT NULL,
  service  TEXT NOT NULL,                  -- where it's cached, or empty
  reason   TEXT NOT NULL,                  -- why it can't be used, or empty
  PRIMARY KEY (movie_id, place)
);

-- Releases to leave alone on one kind of service. until = 0 means for good.
CREATE TABLE avoid (
  service TEXT NOT NULL,
  hash    TEXT NOT NULL,
  until   INTEGER NOT NULL,
  reason  TEXT NOT NULL,
  PRIMARY KEY (service, hash)
);

ALTER TABLE events ADD COLUMN ref TEXT NOT NULL DEFAULT ''; -- the movie an event is about
CREATE INDEX events_ref ON events(ref, id) WHERE ref <> '';
