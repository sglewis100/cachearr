ALTER TABLE users ADD COLUMN name  TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN email TEXT NOT NULL DEFAULT '';

-- Names as they were when an event was recorded, so the history stays true after changes.
ALTER TABLE events ADD COLUMN actor_name   TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN subject_name TEXT NOT NULL DEFAULT ''; -- when the subject is a user
