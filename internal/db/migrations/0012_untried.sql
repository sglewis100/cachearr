-- The services a release hasn't been tried on, for those that can't say beforehand what they have.
ALTER TABLE results ADD COLUMN untried TEXT NOT NULL DEFAULT '';
ALTER TABLE episode_results ADD COLUMN untried TEXT NOT NULL DEFAULT '';
