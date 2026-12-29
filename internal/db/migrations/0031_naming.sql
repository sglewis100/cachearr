-- People's own naming profiles. The built-in ones aren't kept here.
CREATE TABLE namings (
  id         TEXT PRIMARY KEY,
  kind       TEXT NOT NULL,   -- movies or shows
  data       TEXT NOT NULL,
  created_at INTEGER NOT NULL
);

-- Titles whose folder and files were renamed, or are about to be. One press of the button is one batch.
CREATE TABLE renames (
  id       INTEGER PRIMARY KEY AUTOINCREMENT,
  batch    TEXT NOT NULL,
  kind     TEXT NOT NULL,
  title_id TEXT NOT NULL,
  title    TEXT NOT NULL,
  state    TEXT NOT NULL,            -- waiting, done, failed or undone
  note     TEXT NOT NULL DEFAULT '', -- why it's waiting or failed
  wanted   TEXT NOT NULL DEFAULT '', -- the names to give, for undoing; otherwise the profile's
  before   TEXT NOT NULL DEFAULT '', -- the names it had
  files    INTEGER NOT NULL DEFAULT 0,
  at       INTEGER NOT NULL
);
CREATE INDEX renames_state ON renames(state);
CREATE INDEX renames_batch ON renames(batch);
