-- What other sites think of a title, kept for a while so a page doesn't ask each time it's opened.
CREATE TABLE scores (
  imdb TEXT PRIMARY KEY,
  score REAL NOT NULL DEFAULT 0,
  votes INTEGER NOT NULL DEFAULT 0,
  critics INTEGER, -- NULL if there is none
  got_at INTEGER NOT NULL
) STRICT;
