-- Sports. Nothing here is used until someone turns sports on.

-- The leagues, teams and fighters someone follows. A row can also be one sport of the Olympics.
CREATE TABLE sport_leagues (
  id         TEXT PRIMARY KEY,           -- Sportarr's, or an Olympic sport such as "summer:Swimming"
  name       TEXT NOT NULL,
  sport      TEXT NOT NULL DEFAULT '',
  country    TEXT NOT NULL DEFAULT '',
  others     TEXT NOT NULL DEFAULT '[]', -- its other names
  logo       TEXT NOT NULL DEFAULT '',
  start      INTEGER NOT NULL,           -- the estimate its programs' scores begin with
  only_teams INTEGER NOT NULL DEFAULT 0, -- teams or fighters are followed, not the league
  every      INTEGER NOT NULL DEFAULT 0, -- regular games of all teams
  playoffs   INTEGER NOT NULL DEFAULT 1, -- playoffs of all teams
  who        TEXT NOT NULL DEFAULT 'all', -- for the Olympics: all, men or women
  mixed      INTEGER NOT NULL DEFAULT 1,
  medals     INTEGER NOT NULL DEFAULT 0, -- only medal rounds
  begin      TEXT NOT NULL,              -- events from this day on count
  profile    TEXT NOT NULL DEFAULT '',   -- '' is the usual one
  length     TEXT NOT NULL DEFAULT 'full', -- full, condensed or both
  highlights INTEGER NOT NULL DEFAULT 0,
  keep       INTEGER NOT NULL DEFAULT -1, -- days to keep an event: 0 is for good, -1 as in Settings
  lost       INTEGER NOT NULL DEFAULT -1, -- days in which a lost file is replaced, -1 as in Settings
  feed       TEXT NOT NULL DEFAULT 'home',
  read_at    INTEGER NOT NULL DEFAULT 0, -- the latest schedule
  full_at    INTEGER NOT NULL DEFAULT 0, -- and the latest whole one
  note       TEXT NOT NULL DEFAULT '',   -- why it couldn't be read
  created_at INTEGER NOT NULL
);

-- What a league's events are sorted into.
CREATE TABLE sport_programs (
  id        TEXT PRIMARY KEY,
  league_id TEXT NOT NULL REFERENCES sport_leagues(id) ON DELETE CASCADE,
  name      TEXT NOT NULL,
  heading   TEXT NOT NULL DEFAULT '',
  own       INTEGER NOT NULL DEFAULT 0,  -- a person made it
  rule      TEXT NOT NULL DEFAULT '',    -- the RegEx of one's own
  weekly    INTEGER NOT NULL DEFAULT 0,  -- a show, whose dates tell its events apart
  action    TEXT NOT NULL,               -- grab, teams, optional or skip
  chosen    INTEGER NOT NULL DEFAULT 0,  -- a person chose what to do
  always    INTEGER NOT NULL DEFAULT 0,  -- older events too, and never give up
  appears   TEXT NOT NULL,               -- movie or show, in media servers
  parts     TEXT NOT NULL DEFAULT '',    -- one or three, '' as in Settings
  start     INTEGER NOT NULL,
  score     INTEGER NOT NULL,
  UNIQUE(league_id, name)
);

CREATE TABLE sport_teams (
  league_id TEXT NOT NULL REFERENCES sport_leagues(id) ON DELETE CASCADE,
  id        TEXT NOT NULL,
  name      TEXT NOT NULL,
  kind      TEXT NOT NULL,               -- team or fighter
  PRIMARY KEY(league_id, id)
) WITHOUT ROWID;

CREATE TABLE sport_events (
  id          TEXT PRIMARY KEY,
  league_id   TEXT NOT NULL REFERENCES sport_leagues(id) ON DELETE CASCADE,
  program_id  TEXT NOT NULL DEFAULT '',
  name        TEXT NOT NULL,
  day         TEXT NOT NULL,
  starts      INTEGER NOT NULL DEFAULT 0, -- 0 if only the day is known
  ends        INTEGER NOT NULL,           -- when it should be over
  season      TEXT NOT NULL DEFAULT '',
  round       TEXT NOT NULL DEFAULT '',
  venue       TEXT NOT NULL DEFAULT '',
  home        TEXT NOT NULL DEFAULT '',
  away        TEXT NOT NULL DEFAULT '',
  result      TEXT NOT NULL DEFAULT '',   -- never shown before someone asks
  poster      TEXT NOT NULL DEFAULT '',
  thumb       TEXT NOT NULL DEFAULT '',
  fanart      TEXT NOT NULL DEFAULT '',
  off         INTEGER NOT NULL DEFAULT 0, -- postponed or cancelled
  gone        INTEGER NOT NULL DEFAULT 0, -- no longer in the schedule
  status      TEXT NOT NULL DEFAULT 'skipped', -- skipped, waiting, wanted, working, available or stopped
  by_hand     INTEGER NOT NULL DEFAULT 0, -- 1 if a person wants it whatever its program says, -1 if not
  always      INTEGER NOT NULL DEFAULT 0,
  profile     TEXT NOT NULL DEFAULT '',
  parts       TEXT NOT NULL DEFAULT '',
  note        TEXT NOT NULL DEFAULT '',
  had         INTEGER NOT NULL DEFAULT 0, -- it had a file once
  searched_at INTEGER NOT NULL DEFAULT 0, -- the latest search that got through
  next_at     INTEGER NOT NULL DEFAULT 0,
  misses      INTEGER NOT NULL DEFAULT 0,
  counted     INTEGER NOT NULL DEFAULT 0  -- 1 found in time, -1 not found, 2 it doesn't count
);
CREATE INDEX sport_events_league ON sport_events(league_id, day);
CREATE INDEX sport_events_due ON sport_events(status, next_at);
CREATE INDEX sport_events_day ON sport_events(day);

CREATE TABLE sport_files (
  event_id   TEXT NOT NULL REFERENCES sport_events(id) ON DELETE CASCADE,
  part       TEXT NOT NULL,              -- '' for an event without parts
  service_id TEXT NOT NULL,
  service    TEXT NOT NULL,
  hash       TEXT NOT NULL,
  title      TEXT NOT NULL,              -- the release
  target     TEXT NOT NULL,
  size       INTEGER NOT NULL,
  score      INTEGER NOT NULL,
  points     TEXT NOT NULL,
  manual     INTEGER NOT NULL DEFAULT 0,
  link       TEXT NOT NULL,
  shown      TEXT NOT NULL,              -- its title in media servers, or the show's
  year       INTEGER NOT NULL DEFAULT 0,
  season     INTEGER NOT NULL DEFAULT 0, -- for one that appears in a show
  number     INTEGER NOT NULL DEFAULT 0,
  linked_at  INTEGER NOT NULL,
  failed_at  INTEGER NOT NULL DEFAULT 0, -- when it first couldn't be read
  check_at   INTEGER NOT NULL,
  PRIMARY KEY(event_id, part)
) WITHOUT ROWID;
CREATE INDEX sport_files_shown ON sport_files(shown, season, number);

CREATE TABLE sport_results (
  event_id TEXT NOT NULL REFERENCES sport_events(id) ON DELETE CASCADE,
  place    INTEGER NOT NULL,
  part     TEXT NOT NULL,
  hash     TEXT NOT NULL,
  title    TEXT NOT NULL,
  indexer  TEXT NOT NULL,
  size     INTEGER NOT NULL,
  score    INTEGER NOT NULL,
  points   TEXT NOT NULL,
  service  TEXT NOT NULL,
  reason   TEXT NOT NULL,
  untried  TEXT NOT NULL,
  PRIMARY KEY(event_id, place)
) WITHOUT ROWID;

-- What moved each score.
CREATE TABLE sport_scores (
  id         INTEGER PRIMARY KEY,
  program_id TEXT NOT NULL REFERENCES sport_programs(id) ON DELETE CASCADE,
  event_id   TEXT NOT NULL,
  name       TEXT NOT NULL,
  day        TEXT NOT NULL,
  found      INTEGER NOT NULL,
  score      INTEGER NOT NULL,           -- after it
  at         INTEGER NOT NULL
);
CREATE INDEX sport_scores_program ON sport_scores(program_id, id);

-- Files that came in, for the charts on Home.
CREATE TABLE sport_arrivals (
  at       INTEGER NOT NULL,
  event_id TEXT NOT NULL,
  part     TEXT NOT NULL,
  size     INTEGER NOT NULL
);
CREATE INDEX sport_arrivals_at ON sport_arrivals(at);

-- Pictures that people added, for an event or a program.
CREATE TABLE sport_pictures (
  id   TEXT PRIMARY KEY,
  data BLOB NOT NULL
);

-- The names to choose from. Read once someone looks for a league.
CREATE TABLE sport_catalog (
  id     TEXT PRIMARY KEY,
  name   TEXT NOT NULL,
  sport  TEXT NOT NULL,
  logo   TEXT NOT NULL,
  others TEXT NOT NULL
);

ALTER TABLE viewings ADD COLUMN sport TEXT NOT NULL DEFAULT '';    -- what kind of sport, for an event
ALTER TABLE viewings ADD COLUMN event_id TEXT NOT NULL DEFAULT '';
