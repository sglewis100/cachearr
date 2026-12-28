-- Releases that were already tried as a backup of themselves on another service, where a different one is the backup.
CREATE TABLE same_tried (
  service_id TEXT NOT NULL,
  hash       TEXT NOT NULL,
  at         INTEGER NOT NULL,
  PRIMARY KEY (service_id, hash)
) WITHOUT ROWID;
