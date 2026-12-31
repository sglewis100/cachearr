-- Lists from other sites. Cachearr keeps one copy of each for everybody, so it's rarely asked for.
CREATE TABLE list_copies (
  key     TEXT PRIMARY KEY,             -- which list, with the choices made for it
  items   TEXT NOT NULL DEFAULT '[]',
  at      INTEGER NOT NULL DEFAULT 0,   -- when it was read, 0 if it never was
  tried   INTEGER NOT NULL DEFAULT 0,
  used    INTEGER NOT NULL,             -- when someone last looked at it
  trouble TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

-- What's shown of a title that's not in the library.
CREATE TABLE cards (
  kind     TEXT NOT NULL,               -- movie or show
  tmdb_id  INTEGER NOT NULL,
  title    TEXT NOT NULL,               -- empty if TMDB doesn't have it
  year     INTEGER NOT NULL,
  poster   TEXT NOT NULL,
  genres   TEXT NOT NULL,
  released TEXT NOT NULL,
  at       INTEGER NOT NULL,
  PRIMARY KEY(kind, tmdb_id)
) WITHOUT ROWID;

-- Collections: those of titles in the library, some well-known ones, and any that someone opened.
CREATE TABLE collections (
  id     TEXT PRIMARY KEY,              -- tmdb- or mdblist-, and its number there
  name   TEXT NOT NULL,
  poster TEXT NOT NULL,
  items  TEXT NOT NULL DEFAULT '[]',
  known  INTEGER NOT NULL DEFAULT 0,    -- shown even if nothing of it is in the library
  at     INTEGER NOT NULL DEFAULT 0,
  tried  INTEGER NOT NULL DEFAULT 0
) WITHOUT ROWID;

-- The titles whose collections were looked up.
CREATE TABLE collection_looks (
  source  TEXT NOT NULL,                -- tmdb or mdblist
  kind    TEXT NOT NULL,
  tmdb_id INTEGER NOT NULL,
  at      INTEGER NOT NULL,
  PRIMARY KEY(source, kind, tmdb_id)
) WITHOUT ROWID;

-- The order someone gave the lists, those they turned off, and what they last chose for each.
ALTER TABLE users ADD COLUMN lists TEXT NOT NULL DEFAULT '';
