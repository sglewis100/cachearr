-- What was added to each debrid service, to keep to the download limit set for it.
CREATE TABLE additions (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  service TEXT NOT NULL,                -- its type
  hash    TEXT NOT NULL,
  size    INTEGER NOT NULL,
  at      INTEGER NOT NULL
);
CREATE INDEX additions_at ON additions(service, at);
