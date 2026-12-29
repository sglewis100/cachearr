-- How many files were short of backups at the end of each day, for the charts on Home. The rows with
-- missing=0 are the complete ones, and show that the day was counted at all.
CREATE TABLE gaps (
  day     TEXT NOT NULL,
  show    INTEGER NOT NULL,
  missing INTEGER NOT NULL, -- backups each of these files still needed
  files   INTEGER NOT NULL,
  PRIMARY KEY (day, show, missing)
) WITHOUT ROWID;
