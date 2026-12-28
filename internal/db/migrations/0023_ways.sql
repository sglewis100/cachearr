-- How a person gets their own notifications besides email. A row of type email only says whether
-- it's on and how the last message went, as the address is kept with the person.
CREATE TABLE ways (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  type    TEXT NOT NULL,
  secrets BLOB,                        -- every value, encrypted
  enabled INTEGER NOT NULL DEFAULT 1,
  trouble TEXT NOT NULL DEFAULT '',
  sent_at INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, type)
) WITHOUT ROWID;

-- Messages to a person may now go by something other than a connected service.
CREATE TABLE notices_new (
  id             INTEGER PRIMARY KEY,
  integration_id TEXT REFERENCES integrations(id) ON DELETE CASCADE, -- empty for a person's own service
  user_id        TEXT REFERENCES users(id) ON DELETE CASCADE,
  way            TEXT NOT NULL DEFAULT '', -- for a person: email, or the type of their own service
  kind           TEXT NOT NULL,
  title          TEXT NOT NULL,
  text           TEXT NOT NULL,
  link           TEXT NOT NULL,
  at             INTEGER NOT NULL,
  send_at        INTEGER NOT NULL,
  tries          INTEGER NOT NULL DEFAULT 0
);
INSERT INTO notices_new(id,integration_id,user_id,way,kind,title,text,link,at,send_at,tries)
  SELECT id,integration_id,user_id,CASE WHEN user_id IS NULL THEN '' ELSE 'email' END,kind,title,text,link,at,send_at,tries FROM notices;
DROP TABLE notices;
ALTER TABLE notices_new RENAME TO notices;
CREATE INDEX notices_due ON notices(send_at);
