-- Whose episode numbers a show follows: 'TheTVDB', or empty for TMDB. If it isn't the one the library is
-- set to, apart says why.
ALTER TABLE shows ADD COLUMN numbering TEXT NOT NULL DEFAULT '';
ALTER TABLE shows ADD COLUMN apart TEXT NOT NULL DEFAULT '';

-- Where TMDB has an episode of a show that doesn't follow it, as in '1.2', or empty if it isn't there.
ALTER TABLE episodes ADD COLUMN tmdb TEXT NOT NULL DEFAULT '';

-- What a person chose for episodes that the order a show was switched to has no exact place for, to be
-- given back if it's switched back.
CREATE TABLE numbering_left (
  show_id TEXT PRIMARY KEY REFERENCES shows(id) ON DELETE CASCADE,
  data    TEXT NOT NULL
) STRICT;

-- How far people were with the files of a show that was renumbered, until its media server has it back.
CREATE TABLE numbering_marks (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  batch      TEXT NOT NULL,
  show_id    TEXT NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
  service_id TEXT NOT NULL,
  data       TEXT NOT NULL,
  state      TEXT NOT NULL DEFAULT 'waiting', -- waiting, done or failed
  note       TEXT NOT NULL DEFAULT '',
  tries      INTEGER NOT NULL DEFAULT 0,
  at         INTEGER NOT NULL
) STRICT;

-- History still can't be changed, except for which episodes something was about when those are renumbered.
DROP TRIGGER events_no_update;
CREATE TRIGGER events_no_update BEFORE UPDATE OF id, at, actor, action, subject, detail, ref, actor_name, subject_name ON events BEGIN SELECT RAISE(ABORT, 'history cannot be changed'); END;

-- Without this, taking an episode out looks through the files of every show.
CREATE INDEX episode_copies_of ON episode_copies(show_id, season, number);

-- When a show is switched, its files stay with their episodes, though their names give the old numbers.
-- This is the order those names follow, so that nothing takes them for the wrong files. A minus before
-- it means the file was in doubt then already.
ALTER TABLE episode_copies ADD COLUMN named TEXT NOT NULL DEFAULT '';
ALTER TABLE backups        ADD COLUMN named TEXT NOT NULL DEFAULT '';
