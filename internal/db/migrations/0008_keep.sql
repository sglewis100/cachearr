ALTER TABLE shows ADD COLUMN keep INTEGER NOT NULL DEFAULT 0;     -- how many of the latest episodes to keep, 0 for all
ALTER TABLE episodes ADD COLUMN aside INTEGER NOT NULL DEFAULT 0; -- 1 if older than those, so it isn't looked for
