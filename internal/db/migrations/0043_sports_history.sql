-- Everything a combat league ever had is read once, and again now and then, as gaps in old schedules get filled.
ALTER TABLE sport_leagues ADD COLUMN history_at INTEGER NOT NULL DEFAULT 0;
UPDATE sport_leagues SET read_at=0 WHERE sport='Combat'; -- soon after the update, not hours later
