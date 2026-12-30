-- Personal keys for other apps. Only a key's fingerprint is kept, so it can't be shown again.
CREATE TABLE api_keys (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name       TEXT NOT NULL,
  key_hash   TEXT NOT NULL UNIQUE,
  start      TEXT NOT NULL, -- its first characters, to tell keys apart
  can_write  INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  used_at    INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX api_keys_user ON api_keys(user_id, created_at);

-- A backup that seems to hold the same wrong thing as a file someone replaced, until they say what to do.
ALTER TABLE backups ADD COLUMN suspect INTEGER NOT NULL DEFAULT 0;

-- Skins people made, as JSON with a day and a night version.
CREATE TABLE skins (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  data       TEXT NOT NULL,
  made_by    TEXT REFERENCES users(id) ON DELETE SET NULL,
  shared     INTEGER NOT NULL DEFAULT 0, -- everyone can choose it
  updated_at INTEGER NOT NULL
) STRICT;
