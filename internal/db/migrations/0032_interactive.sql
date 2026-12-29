-- When a result was found, so later rounds of a search can add to the list.
ALTER TABLE episode_results ADD COLUMN at INTEGER NOT NULL DEFAULT 0;

-- Files are matched by their titles now, so releases whose files didn't match get another chance.
DELETE FROM avoid WHERE strikes=0 AND until<>0 AND reason LIKE 'Its files don''t match%';
DELETE FROM same_tried;
