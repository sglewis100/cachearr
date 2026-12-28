-- Proven copies on other services, ready to take over. number and season are 0 for movies.
CREATE TABLE backups (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  title_id   TEXT NOT NULL,             -- a movie or a show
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
  added      INTEGER NOT NULL,          -- 1 if Cachearr added it
  health     TEXT NOT NULL DEFAULT '',  -- '' or suspect; one that's broken is removed
  trouble    TEXT NOT NULL DEFAULT '',
  since      INTEGER NOT NULL DEFAULT 0,
  ok_at      INTEGER NOT NULL,
  looked_at  INTEGER NOT NULL,
  check_at   INTEGER NOT NULL,
  passes     INTEGER NOT NULL DEFAULT 0,
  UNIQUE (title_id, season, number, service_id)
);

-- When a movie, or a season of a show, is next looked at for backups. No row means right away.
CREATE TABLE backup_searches (
  title_id TEXT NOT NULL,
  season   INTEGER NOT NULL,
  next_at  INTEGER NOT NULL,
  misses   INTEGER NOT NULL,
  note     TEXT NOT NULL,
  PRIMARY KEY (title_id, season)
) WITHOUT ROWID;

-- The episodes a release was tried for but doesn't have. It's set aside for those only. Empty means for everything.
ALTER TABLE avoid ADD COLUMN wanted TEXT NOT NULL DEFAULT '';
