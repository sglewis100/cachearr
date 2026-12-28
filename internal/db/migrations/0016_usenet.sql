-- Usenet releases Cachearr has looked at. The files themselves are kept in the nzb folder for a while.
CREATE TABLE nzbs (
  hash   TEXT PRIMARY KEY,              -- nzb: and a hash that's the same whichever indexer it came from
  keys   TEXT NOT NULL,                 -- everything TorBox may know it by
  remote TEXT NOT NULL DEFAULT '',      -- TorBox's own hash for it, once it's been added there
  at     INTEGER NOT NULL
) WITHOUT ROWID;

-- Which offers led to them, so an indexer isn't asked for the same file twice.
CREATE TABLE nzb_offers (
  source TEXT PRIMARY KEY,
  hash   TEXT NOT NULL,                 -- empty if the file was no good
  at     INTEGER NOT NULL
) WITHOUT ROWID;
CREATE INDEX nzb_offers_at ON nzb_offers(at);
