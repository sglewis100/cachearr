ALTER TABLE users ADD COLUMN totp_secret BLOB;                      -- encrypted; set means two-step sign-in is on
ALTER TABLE users ADD COLUMN totp_pending BLOB;                     -- encrypted; waiting for the first correct code
ALTER TABLE users ADD COLUMN totp_step INTEGER NOT NULL DEFAULT 0;  -- last code used, so none works twice
CREATE TABLE recovery_keys (
  user_id  TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  key_hash TEXT NOT NULL,
  used_at  INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id, key_hash)
);
