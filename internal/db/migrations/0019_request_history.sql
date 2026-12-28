-- Requests that were decided outlive the person who asked, so this no longer deletes them along with the user.
CREATE TABLE requests_new (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,             -- may be someone who's gone
  username   TEXT NOT NULL DEFAULT '',  -- who they were, once they're gone
  name       TEXT NOT NULL DEFAULT '',
  kind       TEXT NOT NULL,             -- movie or show
  tmdb_id    INTEGER NOT NULL,
  title      TEXT NOT NULL,
  year       INTEGER NOT NULL,
  poster     TEXT NOT NULL,
  get        TEXT NOT NULL,             -- the episodes asked for, for shows
  status     TEXT NOT NULL,             -- pending, approved or declined
  reason     TEXT NOT NULL DEFAULT '',
  title_id   TEXT NOT NULL DEFAULT '',  -- the movie or show, once approved
  created_at INTEGER NOT NULL,
  decided_at INTEGER NOT NULL DEFAULT 0,
  decided_by TEXT NOT NULL DEFAULT '',
  ready_at   INTEGER NOT NULL DEFAULT 0 -- when something could first be watched
);
INSERT INTO requests_new(id,user_id,kind,tmdb_id,title,year,poster,get,status,reason,title_id,created_at,decided_at,decided_by,ready_at)
  SELECT id,user_id,kind,tmdb_id,title,year,poster,get,status,reason,title_id,created_at,decided_at,decided_by,ready_at FROM requests ORDER BY rowid;
DROP TABLE requests;
ALTER TABLE requests_new RENAME TO requests;
CREATE UNIQUE INDEX requests_open ON requests(user_id,kind,tmdb_id) WHERE status='pending';
CREATE INDEX requests_title ON requests(kind,tmdb_id);
