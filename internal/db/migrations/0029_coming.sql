-- Releases that were added, but that a slow mount doesn't show yet.
CREATE TABLE coming (
  title_id TEXT    NOT NULL,             -- the movie or show
  season   INTEGER NOT NULL DEFAULT -1,  -- -1 for movies
  number   INTEGER NOT NULL DEFAULT 0,
  service  TEXT    NOT NULL,             -- its type
  name     TEXT    NOT NULL,             -- what the service is called
  hash     TEXT    NOT NULL,
  release  TEXT    NOT NULL,
  since    INTEGER NOT NULL,
  until    INTEGER NOT NULL,             -- when to stop waiting
  PRIMARY KEY (title_id, season, number)
);
