-- Whether each linked file can still be read. health is '' (fine), 'suspect' (failed once), 'broken', or 'wrong' (a person said so).
ALTER TABLE copies ADD COLUMN health    TEXT NOT NULL DEFAULT '';
ALTER TABLE copies ADD COLUMN trouble   TEXT NOT NULL DEFAULT '';    -- what's wrong, in plain words
ALTER TABLE copies ADD COLUMN since     INTEGER NOT NULL DEFAULT 0;  -- when that was first seen
ALTER TABLE copies ADD COLUMN ok_at     INTEGER NOT NULL DEFAULT 0;  -- when it was last read successfully
ALTER TABLE copies ADD COLUMN looked_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE copies ADD COLUMN check_at  INTEGER NOT NULL DEFAULT 0;  -- when it's due next
ALTER TABLE copies ADD COLUMN passes    INTEGER NOT NULL DEFAULT 0;  -- good checks in a row
ALTER TABLE copies ADD COLUMN repairs   INTEGER NOT NULL DEFAULT 0;  -- attempts to replace it
UPDATE copies SET ok_at=linked_at;

ALTER TABLE episode_copies ADD COLUMN health    TEXT NOT NULL DEFAULT '';
ALTER TABLE episode_copies ADD COLUMN trouble   TEXT NOT NULL DEFAULT '';
ALTER TABLE episode_copies ADD COLUMN since     INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episode_copies ADD COLUMN ok_at     INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episode_copies ADD COLUMN looked_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episode_copies ADD COLUMN check_at  INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episode_copies ADD COLUMN passes    INTEGER NOT NULL DEFAULT 0;
ALTER TABLE episode_copies ADD COLUMN repairs   INTEGER NOT NULL DEFAULT 0;
UPDATE episode_copies SET ok_at=linked_at;

-- Confirmed failures of a release. The service '*' stands for all of them, when the content itself is bad.
ALTER TABLE avoid ADD COLUMN title     TEXT NOT NULL DEFAULT '';
ALTER TABLE avoid ADD COLUMN strikes   INTEGER NOT NULL DEFAULT 0;
ALTER TABLE avoid ADD COLUMN struck_at INTEGER NOT NULL DEFAULT 0;
