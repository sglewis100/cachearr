-- An episode can be in several files (pt1, pt2 and so on). Parts lists all of them as JSON, the first
-- one too, and is empty for one file. Target is then the first, and size what they are together.
-- Sure is 1 if the whole release showed which file is which, though its numbers alone wouldn't, and 2 if
-- a person said so. Seconds is how long it runs, or 0 if nobody has looked. Doubt says why someone should
-- check whether it's the right episode.
ALTER TABLE episode_copies ADD COLUMN parts   TEXT    NOT NULL DEFAULT '';
ALTER TABLE episode_copies ADD COLUMN sure    INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episode_copies ADD COLUMN seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episode_copies ADD COLUMN doubt   TEXT    NOT NULL DEFAULT '';
ALTER TABLE backups ADD COLUMN parts TEXT    NOT NULL DEFAULT '';
ALTER TABLE backups ADD COLUMN sure  INTEGER NOT NULL DEFAULT 0;

-- A movie can be in the library without Cachearr looking for it.
ALTER TABLE movies ADD COLUMN wanted INTEGER NOT NULL DEFAULT 1;

-- Several files of a release can now be one episode, in this order.
DROP TRIGGER matched_movie;
DROP TRIGGER matched_show;
ALTER TABLE matched RENAME TO matched_old;
CREATE TABLE matched (
  title_id TEXT NOT NULL,
  release  TEXT NOT NULL,
  file     TEXT NOT NULL,
  size     INTEGER NOT NULL,
  season   INTEGER NOT NULL,
  number   INTEGER NOT NULL,
  part     INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY (title_id, release, season, number, part)
) WITHOUT ROWID;
INSERT INTO matched(title_id,release,file,size,season,number) SELECT title_id,release,file,size,season,number FROM matched_old;
DROP TABLE matched_old;
CREATE TRIGGER matched_movie AFTER DELETE ON movies BEGIN DELETE FROM matched WHERE title_id=OLD.id; END;
CREATE TRIGGER matched_show AFTER DELETE ON shows BEGIN DELETE FROM matched WHERE title_id=OLD.id; END;
