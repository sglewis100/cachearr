-- Older versions didn't say which service refused a release.
UPDATE avoid SET reason=replace(reason,'The debrid service doesn''t allow',CASE service WHEN 'torbox' THEN 'TorBox' WHEN 'realdebrid' THEN 'Real-Debrid' WHEN 'alldebrid' THEN 'AllDebrid' ELSE 'The debrid service' END||' doesn''t allow')
  WHERE reason LIKE 'The debrid service doesn''t allow%';

-- How each task that runs by itself went the last time.
CREATE TABLE tasks (
  type  TEXT PRIMARY KEY,
  at    INTEGER NOT NULL,
  state TEXT NOT NULL,
  text  TEXT NOT NULL,
  page  TEXT NOT NULL
) STRICT;

-- Each of a person's own services now has a name, and its own choice of news.
CREATE TABLE ways_new (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  id      TEXT NOT NULL,            -- email for the person's own address
  type    TEXT NOT NULL,
  name    TEXT NOT NULL DEFAULT '', -- empty for the usual one
  secrets BLOB,                     -- every value, encrypted
  enabled INTEGER NOT NULL DEFAULT 1,
  options TEXT NOT NULL DEFAULT '', -- empty until they choose
  trouble TEXT NOT NULL DEFAULT '',
  sent_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, id)
);
INSERT INTO ways_new(user_id,id,type,secrets,enabled,options,trouble,sent_at)
  SELECT w.user_id,CASE w.type WHEN 'email' THEN 'email' ELSE lower(hex(randomblob(16))) END,w.type,w.secrets,w.enabled,u.notices,w.trouble,w.sent_at FROM ways w JOIN users u ON u.id=w.user_id;
INSERT INTO ways_new(user_id,id,type,options) SELECT id,'email','email',notices FROM users WHERE notices<>'' AND id NOT IN (SELECT user_id FROM ways WHERE type='email');
UPDATE notices SET way=COALESCE((SELECT id FROM ways_new w WHERE w.user_id=notices.user_id AND w.type=notices.way),way) WHERE way<>'';
DROP TABLE ways;
ALTER TABLE ways_new RENAME TO ways;
ALTER TABLE users DROP COLUMN notices;

-- What a person's own Home shows, and in which order. Empty for the default.
ALTER TABLE users ADD COLUMN home TEXT NOT NULL DEFAULT '';
