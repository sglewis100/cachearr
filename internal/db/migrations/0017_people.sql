-- How many titles someone may request in a week: -1 for the usual number, 0 for any number.
ALTER TABLE users ADD COLUMN request_limit INTEGER NOT NULL DEFAULT -1;
ALTER TABLE users ADD COLUMN auto_approve INTEGER NOT NULL DEFAULT 0;
-- What they want by email. Empty until they choose.
ALTER TABLE users ADD COLUMN notices TEXT NOT NULL DEFAULT '';

CREATE TABLE requests (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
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
CREATE UNIQUE INDEX requests_open ON requests(user_id,kind,tmdb_id) WHERE status='pending';
CREATE INDEX requests_title ON requests(kind,tmdb_id);

-- What each notification service sends, and when.
CREATE TABLE channels (
  integration_id TEXT PRIMARY KEY REFERENCES integrations(id) ON DELETE CASCADE,
  options        TEXT NOT NULL DEFAULT '',
  sent_at        INTEGER NOT NULL DEFAULT 0,
  trouble        TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;

-- Messages waiting to be sent, to a service or to a person's own address.
CREATE TABLE notices (
  id             INTEGER PRIMARY KEY,
  integration_id TEXT NOT NULL REFERENCES integrations(id) ON DELETE CASCADE,
  user_id        TEXT REFERENCES users(id) ON DELETE CASCADE,
  kind           TEXT NOT NULL,
  title          TEXT NOT NULL,
  text           TEXT NOT NULL,
  link           TEXT NOT NULL,
  at             INTEGER NOT NULL,
  send_at        INTEGER NOT NULL,
  tries          INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX notices_due ON notices(send_at);

-- Only what happens from now on is sent.
INSERT INTO settings SELECT 'notify.cursor', CAST(COALESCE(MAX(id),0) AS TEXT) FROM events;
