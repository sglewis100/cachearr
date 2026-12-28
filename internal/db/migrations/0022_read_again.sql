-- Files were only ever read in the same three places, which a mount may serve from its own cache.
-- Those passes prove little, so every linked file is read once more.
UPDATE copies SET looked_at=0, check_at=0 WHERE current=1 AND health='';
UPDATE episode_copies SET looked_at=0, check_at=0 WHERE current=1 AND health='';
