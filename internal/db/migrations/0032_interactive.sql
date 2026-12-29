-- When a result was found, so later rounds of a search can add to the list.
ALTER TABLE episode_results ADD COLUMN at INTEGER NOT NULL DEFAULT 0;

-- Files are matched by their titles now, so releases whose files didn't match get another chance.
DELETE FROM avoid WHERE strikes=0 AND until<>0 AND reason LIKE 'Its files don''t match%';
DELETE FROM same_tried;

-- What a person said about the files of a release. Season and number are 0 for a movie.
CREATE TABLE matched (
  title_id TEXT NOT NULL,
  release  TEXT NOT NULL,
  file     TEXT NOT NULL,
  size     INTEGER NOT NULL,
  season   INTEGER NOT NULL,
  number   INTEGER NOT NULL,
  PRIMARY KEY (title_id, release, season, number)
) WITHOUT ROWID;
CREATE TRIGGER matched_movie AFTER DELETE ON movies BEGIN DELETE FROM matched WHERE title_id=OLD.id; END;
CREATE TRIGGER matched_show AFTER DELETE ON shows BEGIN DELETE FROM matched WHERE title_id=OLD.id; END;
