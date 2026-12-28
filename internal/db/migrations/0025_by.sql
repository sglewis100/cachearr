-- Who's behind each piece of news, such as "Added by Sam".
ALTER TABLE news ADD COLUMN by TEXT NOT NULL DEFAULT '';
ALTER TABLE notices ADD COLUMN by TEXT NOT NULL DEFAULT '';
