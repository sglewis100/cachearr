-- Everything people could be told about, for the Notifications page, whatever they chose to be sent.
CREATE TABLE news (
  id       INTEGER PRIMARY KEY,
  event_id INTEGER NOT NULL,
  user_id  TEXT REFERENCES users(id) ON DELETE CASCADE, -- the one person it's for, or empty
  kind     TEXT NOT NULL,
  title    TEXT NOT NULL,
  text     TEXT NOT NULL,
  link     TEXT NOT NULL,
  at       INTEGER NOT NULL
);
CREATE INDEX news_event ON news(event_id);
CREATE INDEX news_at ON news(at);

CREATE TABLE news_read (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  news_id INTEGER NOT NULL REFERENCES news(id) ON DELETE CASCADE,
  PRIMARY KEY (user_id, news_id)
) WITHOUT ROWID;
CREATE INDEX news_read_news ON news_read(news_id);
