-- Quality profiles people have made, and their changes to the built-in ones.
CREATE TABLE profiles (
  id         TEXT PRIMARY KEY,
  data       TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
