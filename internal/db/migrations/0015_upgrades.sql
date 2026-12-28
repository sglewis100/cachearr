-- When a movie, or a season of a show, is next looked at for something better. No row means right away.
CREATE TABLE upgrade_searches (
  title_id TEXT NOT NULL,
  season   INTEGER NOT NULL,
  spare    INTEGER NOT NULL,            -- 1 for its backups, 0 for the linked files
  next_at  INTEGER NOT NULL,
  misses   INTEGER NOT NULL,
  PRIMARY KEY (title_id, season, spare)
) WITHOUT ROWID;

-- Releases a person reported as wrong. They're never used for that movie or episode again, unless a person says so.
CREATE TABLE wrong_releases (
  title_id TEXT NOT NULL,
  season   INTEGER NOT NULL,            -- 0 for movies, like the number
  number   INTEGER NOT NULL,
  hash     TEXT NOT NULL,
  title    TEXT NOT NULL,
  actor    TEXT NOT NULL,
  at       INTEGER NOT NULL,
  PRIMARY KEY (title_id, season, number, hash)
) WITHOUT ROWID;

-- Fetch the details of everything again soon, since they now include a title logo.
UPDATE movies SET refreshed_at=1;
UPDATE shows SET refreshed_at=1;
