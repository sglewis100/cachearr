-- Every file that came in, for the charts on Home. Unlike the copies, these stay when a title is
-- removed or a backup is swapped for a better one.
CREATE TABLE arrivals (
  id       INTEGER PRIMARY KEY,
  at       INTEGER NOT NULL,
  show     INTEGER NOT NULL,
  title_id TEXT NOT NULL,
  season   INTEGER NOT NULL,
  number   INTEGER NOT NULL,
  kind     TEXT NOT NULL,   -- 'first' file of a movie or an episode, 'again' for any after it, or 'backup'
  size     INTEGER NOT NULL -- what was downloaded: 0 when a backup took over, or for the second episode in a file
);
CREATE INDEX arrivals_at ON arrivals(at);
CREATE INDEX arrivals_title ON arrivals(title_id, season, number);
INSERT INTO arrivals(at,show,title_id,season,number,kind,size)
  SELECT linked_at,0,movie_id,0,0,CASE WHEN id=MIN(id) OVER (PARTITION BY movie_id) THEN 'first' ELSE 'again' END,size FROM copies;
INSERT INTO arrivals(at,show,title_id,season,number,kind,size)
  SELECT linked_at,1,show_id,season,number,CASE WHEN id=MIN(id) OVER (PARTITION BY show_id,season,number) THEN 'first' ELSE 'again' END,size FROM episode_copies;
