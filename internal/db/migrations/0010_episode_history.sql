ALTER TABLE events ADD COLUMN part TEXT NOT NULL DEFAULT ''; -- the episodes it's about, as in ' 1x2 1x3 ', or ' 1x0 ' for a whole season
