-- Releases that show which order they number a show's episodes in: they have a number and a title.
CREATE TABLE named_releases (
  show_id TEXT NOT NULL REFERENCES shows(id) ON DELETE CASCADE,
  title   TEXT NOT NULL,
  PRIMARY KEY (show_id, title)
) WITHOUT ROWID;
INSERT INTO named_releases(show_id,title) SELECT DISTINCT show_id,title FROM episode_results WHERE title LIKE '%s__e__%';
