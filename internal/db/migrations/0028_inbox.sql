-- What someone chose to see on their Notifications page, as JSON. Empty follows the default.
ALTER TABLE users ADD COLUMN inbox TEXT NOT NULL DEFAULT '';
