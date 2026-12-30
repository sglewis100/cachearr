-- What people watched on the media servers, for those who want Cachearr to keep it.
ALTER TABLE users ADD COLUMN tracking INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN watched_marks INTEGER NOT NULL DEFAULT 1;

-- Whose account on a media server is whose. An admin says so.
CREATE TABLE viewers (
  service_id TEXT NOT NULL REFERENCES integrations(id) ON DELETE CASCADE,
  account    TEXT NOT NULL,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  detail     TEXT NOT NULL DEFAULT '',
  next       TEXT NOT NULL DEFAULT '',   -- where the last read ended, empty before the first
  synced_at  INTEGER NOT NULL DEFAULT 0,
  full_at    INTEGER NOT NULL DEFAULT 0, -- when everything was last compared
  trouble    TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(service_id, account)
);
CREATE INDEX viewers_user ON viewers(user_id);

-- One row for each time someone watched something, whether or not they finished it.
CREATE TABLE viewings (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  what       TEXT NOT NULL,              -- the title, the same on every server
  kind       TEXT NOT NULL,              -- movie or episode
  tmdb_id    INTEGER NOT NULL DEFAULT 0, -- the movie's or the show's
  title      TEXT NOT NULL,
  year       INTEGER NOT NULL DEFAULT 0,
  season     INTEGER NOT NULL DEFAULT 0,
  number     INTEGER NOT NULL DEFAULT 0,
  episode    TEXT NOT NULL DEFAULT '',
  length     INTEGER NOT NULL DEFAULT 0, -- seconds
  service_id TEXT NOT NULL DEFAULT '',
  server     TEXT NOT NULL,
  device     TEXT NOT NULL DEFAULT '',
  at         INTEGER NOT NULL,           -- when it ended, 0 if nobody knows
  position   INTEGER NOT NULL DEFAULT 0, -- how far in
  finished   INTEGER NOT NULL DEFAULT 0,
  by_hand    INTEGER NOT NULL DEFAULT 0,
  measured   INTEGER NOT NULL DEFAULT 0, -- the server says how long was really watched
  removed    INTEGER NOT NULL DEFAULT 0  -- kept, so it doesn't come back
);
CREATE INDEX viewings_what ON viewings(user_id, what, at);
CREATE INDEX viewings_at ON viewings(user_id, at);

-- How long was watched, at the time it became known.
CREATE TABLE viewing_time (
  viewing_id TEXT NOT NULL REFERENCES viewings(id) ON DELETE CASCADE,
  at         INTEGER NOT NULL,
  seconds    INTEGER NOT NULL
);
CREATE INDEX viewing_time_viewing ON viewing_time(viewing_id);

-- What the servers already told, so nothing counts twice.
CREATE TABLE viewer_plays (
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  service_id TEXT NOT NULL REFERENCES integrations(id) ON DELETE CASCADE,
  account    TEXT NOT NULL,
  play       TEXT NOT NULL,
  at         INTEGER NOT NULL,
  PRIMARY KEY(user_id, service_id, account, play)
) WITHOUT ROWID;
CREATE TABLE viewer_marks (
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  service_id TEXT NOT NULL REFERENCES integrations(id) ON DELETE CASCADE,
  account    TEXT NOT NULL,
  item       TEXT NOT NULL,
  watched    INTEGER NOT NULL,
  position   INTEGER NOT NULL,
  PRIMARY KEY(user_id, service_id, account, item)
) WITHOUT ROWID;

-- The trackers people connected, and what became of each viewing there.
CREATE TABLE trackers (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  type    TEXT NOT NULL,
  account TEXT NOT NULL DEFAULT '',
  secrets BLOB NOT NULL,                 -- encrypted
  since   INTEGER NOT NULL,              -- only what's watched from then on goes there by itself
  trouble TEXT NOT NULL DEFAULT '',
  sent_at INTEGER NOT NULL DEFAULT 0,
  tries   INTEGER NOT NULL DEFAULT 0,
  next_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(user_id, type)
);
CREATE TABLE tracker_sends (
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  type       TEXT NOT NULL,
  viewing_id TEXT NOT NULL REFERENCES viewings(id) ON DELETE CASCADE,
  state      TEXT NOT NULL,              -- waiting, sent or unknown
  tried      INTEGER NOT NULL DEFAULT 0,
  at         INTEGER NOT NULL,
  text       TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(viewing_id, type)
);
CREATE INDEX tracker_sends_user ON tracker_sends(user_id, type, state);
