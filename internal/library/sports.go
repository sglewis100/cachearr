package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/remote"
	"cachearr/internal/sportarr"
	"cachearr/internal/sports"
)

const (
	SportTopic    = "sports"
	DefaultSports = "/library/sports"

	jobSportRead   = "sports.read"
	jobSportDue    = "sports.due"
	jobSportSearch = "sports.search"
	jobSportFiles  = "sports.files"
)

// SportSettings go for every league that has none of its own.
type SportSettings struct {
	Begin  string `json:"begin"`  // future or last30, for new leagues
	Lost   int    `json:"lost"`   // days in which a lost file is replaced
	Keep   int    `json:"keep"`   // days to keep an event, 0 for good
	Length string `json:"length"` // for new leagues
	Scores bool   `json:"scores"` // show results
	Parts  string `json:"parts"`  // one or three
}

func (s *Service) SportSettings(ctx context.Context) (SportSettings, error) {
	c := SportSettings{Begin: "future", Lost: 90, Length: "full", Parts: "three"}
	return c, s.saved(ctx, "sports", &c)
}

func (s *Service) SaveSportSettings(ctx context.Context, actor string, c SportSettings) (SportSettings, error) {
	bad := integrations.FieldErrors{}
	if c.Begin != "future" && c.Begin != "last30" {
		bad["begin"] = "Choose where new leagues start."
	}
	if c.Lost < 1 || c.Lost > 3650 {
		bad["lost"] = "Enter a number of days from 1 to 3,650."
	}
	if c.Keep < 0 || c.Keep > 3650 {
		bad["keep"] = "Enter a number of days up to 3,650, or 0 to keep everything."
	}
	if !lengths(c.Length) {
		bad["length"] = "Choose a length."
	}
	if c.Parts != "one" && c.Parts != "three" {
		bad["parts"] = "Choose how fight cards appear."
	}
	if len(bad) > 0 {
		return c, bad
	}
	old, err := s.SportSettings(ctx)
	if err != nil {
		return c, err
	}
	if err := save(ctx, s.db, "sports", c); err != nil {
		return c, err
	}
	if err := events.Add(ctx, s.db, actor, "settings.sports_changed", "", ""); err != nil {
		return c, err
	}
	s.hub.Publish(SportTopic)
	if old.Parts != c.Parts || old.Scores != c.Scores {
		return c, s.reshape(ctx, "")
	}
	return c, s.sortAll(ctx)
}

func lengths(s string) bool { return s == "full" || s == "condensed" || s == "both" }

// SportsOn reports whether someone turned sports on.
func (s *Service) SportsOn(ctx context.Context) bool {
	c, err := s.savedSettings(ctx)
	return err == nil && c.SportsOn
}

func (s *Service) handleSports(q *jobs.Queue) {
	when := func(do func(context.Context) error) jobs.Handler {
		return func(ctx context.Context, _ json.RawMessage) error {
			if !s.SportsOn(ctx) {
				jobs.Quiet(ctx)
				return nil
			}
			return do(ctx)
		}
	}
	q.Handle(jobSportRead, when(s.readSports))
	q.Handle(jobSportDue, when(s.sportsDue))
	q.Handle(jobSportFiles, when(s.checkSports))
	q.Handle(jobSportSearch, func(ctx context.Context, p json.RawMessage) error {
		var a sportRequest
		if err := json.Unmarshal(p, &a); err != nil {
			return err
		}
		if !s.SportsOn(ctx) {
			return nil
		}
		err := s.searchEvent(ctx, a)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	})
	q.Every(30*time.Minute, jobs.Job{Type: jobSportRead, Key: jobSportRead})
	q.Every(5*time.Minute, jobs.Job{Type: jobSportDue, Key: jobSportDue})
	q.Every(time.Hour, jobs.Job{Type: jobSportFiles, Key: jobSportFiles})
}

// Following is a league someone follows, or in which they follow a team or a fighter.
type Following struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Sport      string      `json:"sport"`
	Country    string      `json:"country"`
	Olympic    bool        `json:"olympic"`
	OnlyTeams  bool        `json:"onlyTeams"`
	Every      bool        `json:"every"`
	Playoffs   bool        `json:"playoffs"`
	Who        string      `json:"who"`
	Mixed      bool        `json:"mixed"`
	Medals     bool        `json:"medals"`
	Begin      string      `json:"begin"`
	Profile    string      `json:"profile"`
	Length     string      `json:"length"`
	Highlights bool        `json:"highlights"`
	Keep       int         `json:"keep"`
	Lost       int         `json:"lost"`
	Feed       string      `json:"feed"`
	ReadAt     int64       `json:"readAt"`
	Note       string      `json:"note"`
	Teams      []SportTeam `json:"teams"`
	Programs   []*Program  `json:"programs"`
	Ready      int         `json:"ready"`
	Looking    int         `json:"looking"`
	Next       *SportEvent `json:"next"`
	Low        int         `json:"low"` // the scores of what's on
	High       int         `json:"high"`

	others []string
	logo   string
	start  int
	fullAt int64

	historyAt int64
	created   int64
}

type SportTeam struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // team or fighter
}

type Program struct {
	ID      string `json:"id"`
	League  string `json:"league"`
	Name    string `json:"name"`
	Heading string `json:"heading"`
	Own     bool   `json:"own"`
	Rule    string `json:"rule"`
	Weekly  bool   `json:"weekly"`
	Action  string `json:"action"`
	Always  bool   `json:"always"`
	Appears string `json:"appears"`
	Parts   string `json:"parts"`
	Cards   bool   `json:"cards"` // its events have parts
	Score   int    `json:"score"`
	Ready   int    `json:"ready"`
	Events  int    `json:"events"`
	Example string `json:"example"`

	start  int
	chosen bool
	re     *ownRule
}

func (l *Following) rules() sports.League {
	name := l.Name
	if l.Olympic {
		name = "Olympics " + name
	}
	return sports.League{Name: name, Sport: l.Sport, Country: l.Country, Others: l.others}
}

func (l *Following) program(id string) *Program {
	if n := slices.IndexFunc(l.Programs, func(p *Program) bool { return p.ID == id }); n >= 0 {
		return l.Programs[n]
	}
	return nil
}

// leagues reads what's followed, with teams and programs but without counts.
func (s *Service) leagues(ctx context.Context, where string, args ...any) ([]*Following, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,sport,country,others,logo,start,only_teams,every,playoffs,who,mixed,medals,begin,profile,length,highlights,keep,lost,feed,read_at,full_at,history_at,note,created_at
		FROM sport_leagues `+where+` ORDER BY name COLLATE NOCASE`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, at := []*Following{}, map[string]*Following{}
	for rows.Next() {
		l := &Following{Teams: []SportTeam{}, Programs: []*Program{}}
		var others string
		if err := rows.Scan(&l.ID, &l.Name, &l.Sport, &l.Country, &others, &l.logo, &l.start, &l.OnlyTeams, &l.Every, &l.Playoffs, &l.Who, &l.Mixed, &l.Medals, &l.Begin, &l.Profile, &l.Length, &l.Highlights,
			&l.Keep, &l.Lost, &l.Feed, &l.ReadAt, &l.fullAt, &l.historyAt, &l.Note, &l.created); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(others), &l.others); err != nil {
			return nil, err
		}
		l.Olympic = strings.Contains(l.ID, ":")
		out, at[l.ID] = append(out, l), l
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	teams, err := s.db.QueryContext(ctx, "SELECT league_id,id,name,kind FROM sport_teams ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer teams.Close()
	for teams.Next() {
		var id string
		var t SportTeam
		if err := teams.Scan(&id, &t.ID, &t.Name, &t.Kind); err != nil {
			return nil, err
		}
		if l := at[id]; l != nil {
			l.Teams = append(l.Teams, t)
		}
	}
	if err := errors.Join(teams.Err(), teams.Close()); err != nil {
		return nil, err
	}
	ps, err := s.db.QueryContext(ctx, "SELECT id,league_id,name,heading,own,rule,weekly,action,chosen,always,appears,parts,start,score FROM sport_programs ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer ps.Close()
	for ps.Next() {
		p := &Program{}
		if err := ps.Scan(&p.ID, &p.League, &p.Name, &p.Heading, &p.Own, &p.Rule, &p.Weekly, &p.Action, &p.chosen, &p.Always, &p.Appears, &p.Parts, &p.start, &p.Score); err != nil {
			return nil, err
		}
		if p.Rule != "" {
			p.re, _ = compile(p.Rule)
		}
		if l := at[p.League]; l != nil {
			l.Programs = append(l.Programs, p)
		}
	}
	return out, ps.Err()
}

func (s *Service) league(ctx context.Context, id string) (*Following, error) {
	list, err := s.leagues(ctx, "WHERE id=?", id)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// span is the lowest and highest score of the programs that are on.
func (l *Following) span() {
	l.Low, l.High = l.start, l.start
	first := true
	for _, p := range l.Programs {
		if p.Action != sports.Grab && p.Action != sports.Teams {
			continue
		}
		if first {
			l.Low, l.High, first = p.Score, p.Score, false
		}
		l.Low, l.High = min(l.Low, p.Score), max(l.High, p.Score)
	}
}

// Followed lists everything that's followed, with what's ready and what comes next.
func (s *Service) Followed(ctx context.Context) ([]*Following, error) {
	list, err := s.leagues(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, l := range list {
		if err := s.countLeague(ctx, l); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (s *Service) countLeague(ctx context.Context, l *Following) error {
	l.span()
	rows, err := s.db.QueryContext(ctx, `SELECT program_id,COUNT(*),SUM(status='available'),SUM(status IN ('wanted','working')),
		COALESCE((SELECT name FROM sport_events x WHERE x.program_id=e.program_id AND x.league_id=e.league_id ORDER BY ABS(x.ends-?2) LIMIT 1),'') FROM sport_events e WHERE league_id=?1 AND gone=0 GROUP BY program_id`, l.ID, s.Now().Unix())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, example string
		var n, ready, looking int
		if err := rows.Scan(&id, &n, &ready, &looking, &example); err != nil {
			return err
		}
		l.Ready, l.Looking = l.Ready+ready, l.Looking+looking
		if p := l.program(id); p != nil {
			p.Events, p.Ready, p.Example = n, ready, example
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, p := range l.Programs { // only fight cards come in parts
		p.Cards = !l.Olympic && p.Example != "" && len(sports.Describe(sports.Event{Name: p.Example}, l.rules(), p.Weekly).Parts) > 1
	}
	next, err := s.sportEvents(ctx, "e.league_id=? AND e.status='waiting' AND e.ends>? ORDER BY e.ends LIMIT 1", l.ID, s.Now().Unix())
	if err == nil && len(next) > 0 {
		l.Next = next[0]
	}
	return err
}

func (s *Service) FollowedLeague(ctx context.Context, id string) (*Following, error) {
	l, err := s.league(ctx, id)
	if err != nil {
		return nil, err
	}
	return l, s.countLeague(ctx, l)
}

// Follow is what a person chose while following something.
type Follow struct {
	ID         string      `json:"id"` // of the league
	Teams      []SportTeam `json:"teams"`
	OnlyTeams  bool        `json:"onlyTeams"` // a team or a fighter, not the league
	Every      bool        `json:"every"`
	Playoffs   bool        `json:"playoffs"`
	Begin      string      `json:"begin"`
	Profile    string      `json:"profile"`
	Length     string      `json:"length"`
	Highlights bool        `json:"highlights"`
}

func (s *Service) FollowSport(ctx context.Context, actor string, f Follow) (*Following, error) {
	if !s.SportsOn(ctx) {
		return nil, &Stop{"Sports are turned off in Settings."}
	}
	bad := integrations.FieldErrors{}
	if f.Begin != "future" && f.Begin != "last30" {
		bad["begin"] = "Choose where to start."
	}
	if !lengths(f.Length) {
		bad["length"] = "Choose a length."
	}
	if f.Profile != "" {
		if _, ok, err := s.findProfile(ctx, f.Profile); err != nil {
			return nil, err
		} else if !ok {
			bad["profile"] = "Choose a quality."
		}
	}
	if f.OnlyTeams && len(f.Teams) == 0 {
		bad["teams"] = "Choose at least one."
	}
	if err := cleanTeams(f.Teams); err != nil {
		bad["teams"] = err.Error()
	}
	if len(bad) > 0 {
		return nil, bad
	}
	c, err := s.catalogEntry(ctx, f.ID)
	if err != nil {
		return nil, err
	}
	e, _ := sports.Known(f.ID)
	now := s.Now()
	begin := now.Format(day)
	if f.Begin == "last30" {
		begin = now.AddDate(0, 0, -30).Format(day)
	}
	others, _ := json.Marshal(c.others)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Following a league after one of its teams widens what's there, and the other way round adds a team.
	if _, err := tx.ExecContext(ctx, `INSERT INTO sport_leagues(id,name,sport,country,others,logo,start,only_teams,every,playoffs,begin,profile,length,highlights,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT DO UPDATE SET only_teams=MIN(only_teams,excluded.only_teams), full_at=0, read_at=0,
		every=CASE WHEN excluded.only_teams THEN every ELSE excluded.every END, playoffs=CASE WHEN excluded.only_teams THEN playoffs ELSE excluded.playoffs END,
		begin=MIN(begin,excluded.begin), profile=CASE WHEN excluded.only_teams THEN profile ELSE excluded.profile END,
		length=CASE WHEN excluded.only_teams THEN length ELSE excluded.length END, highlights=CASE WHEN excluded.only_teams THEN highlights ELSE excluded.highlights END`,
		f.ID, c.Name, c.Sport, e.Country, string(others), c.logo, e.Score, f.OnlyTeams, f.Every && !f.OnlyTeams, f.Playoffs && !f.OnlyTeams, begin, f.Profile, f.Length, f.Highlights, now.Unix()); err != nil {
		return nil, err
	}
	names := []string{}
	for _, t := range f.Teams {
		names = append(names, t.Name)
		if _, err := tx.ExecContext(ctx, "INSERT INTO sport_teams(league_id,id,name,kind) VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET name=excluded.name", f.ID, t.ID, t.Name, t.Kind); err != nil {
			return nil, err
		}
	}
	if err := events.Add(ctx, tx, actor, "sport.followed", c.Name, strings.Join(names, ", ")); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.hub.Publish(SportTopic)
	if err := s.queue.Add(ctx, jobs.Job{Type: jobSportRead, Key: jobSportRead + " now", Priority: 8}); err != nil {
		return nil, err
	}
	return s.FollowedLeague(ctx, f.ID)
}

func cleanTeams(list []SportTeam) error {
	for n := range list {
		t := &list[n]
		t.Name = strings.Join(strings.Fields(t.Name), " ")
		if t.Kind != "team" && t.Kind != "fighter" || t.Name == "" || len(t.Name) > 100 || len(t.ID) > 100 || t.Kind == "team" && t.ID == "" {
			return errors.New("Choose a team or a fighter.")
		}
		if t.Kind == "fighter" {
			t.ID = "fighter " + strings.ToLower(t.Name)
		}
	}
	return nil
}

// Unfollow stops following a league or one of its teams. With files, everything Cachearr linked for it goes too.
func (s *Service) Unfollow(ctx context.Context, actor, id, team string) error {
	l, err := s.league(ctx, id)
	if err != nil {
		return err
	}
	if team != "" {
		n := slices.IndexFunc(l.Teams, func(t SportTeam) bool { return t.ID == team })
		if n < 0 {
			return ErrNotFound
		}
		if !l.OnlyTeams || len(l.Teams) > 1 {
			if _, err := s.db.ExecContext(ctx, "DELETE FROM sport_teams WHERE league_id=? AND id=?", id, team); err != nil {
				return err
			}
			if err := events.Add(ctx, s.db, actor, "sport.unfollowed", l.Teams[n].Name, l.Name); err != nil {
				return err
			}
			return s.sortLeague(ctx, id)
		}
	}
	list, err := s.eventIDs(ctx, "SELECT DISTINCT event_id FROM sport_files f JOIN sport_events e ON e.id=f.event_id WHERE e.league_id=?", id)
	if err != nil {
		return err
	}
	for _, e := range list {
		if err := s.dropFiles(ctx, e, "", true); err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sport_leagues WHERE id=?", id); err != nil {
		return err
	}
	s.hub.Publish(SportTopic)
	return events.Add(ctx, s.db, actor, "sport.unfollowed", l.Name, "")
}

func (s *Service) eventIDs(ctx context.Context, q string, args ...any) (out []string, _ error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// LeagueOptions are what can be changed about a league that's followed.
type LeagueOptions struct {
	Profile    string `json:"profile"`
	Length     string `json:"length"`
	Highlights bool   `json:"highlights"`
	Keep       int    `json:"keep"`
	Lost       int    `json:"lost"`
	Feed       string `json:"feed"`
	Every      bool   `json:"every"`
	Playoffs   bool   `json:"playoffs"`
	Begin      string `json:"begin"` // future or last30, or "" to leave it
}

func (s *Service) SetLeague(ctx context.Context, actor, id string, o LeagueOptions) (*Following, error) {
	l, err := s.league(ctx, id)
	if err != nil {
		return nil, err
	}
	bad := integrations.FieldErrors{}
	if o.Profile != "" {
		if _, ok, err := s.findProfile(ctx, o.Profile); err != nil {
			return nil, err
		} else if !ok {
			bad["profile"] = "Choose a quality."
		}
	}
	if !lengths(o.Length) {
		bad["length"] = "Choose a length."
	}
	if o.Keep < -1 || o.Keep > 3650 {
		bad["keep"] = "Enter a number of days up to 3,650, or 0 to keep everything."
	}
	if o.Lost == 0 || o.Lost < -1 || o.Lost > 3650 {
		bad["lost"] = "Enter a number of days from 1 to 3,650."
	}
	if o.Feed != "home" && o.Feed != "away" {
		bad["feed"] = "Choose a broadcast."
	}
	begin := l.Begin
	switch o.Begin {
	case "":
	case "future":
		begin = s.Now().Format(day)
	case "last30":
		begin = s.Now().AddDate(0, 0, -30).Format(day)
	default:
		bad["begin"] = "Choose where to start."
	}
	if len(bad) > 0 {
		return nil, bad
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_leagues SET profile=?,length=?,highlights=?,keep=?,lost=?,feed=?,every=?,playoffs=?,begin=? WHERE id=?",
		o.Profile, o.Length, o.Highlights, o.Keep, o.Lost, o.Feed, o.Every, o.Playoffs, begin, id); err != nil {
		return nil, err
	}
	if err := events.Add(ctx, s.db, actor, "sport.changed", l.Name, ""); err != nil {
		return nil, err
	}
	if err := s.sortLeague(ctx, id); err != nil {
		return nil, err
	}
	return s.FollowedLeague(ctx, id)
}

// ProgramOptions change a program, or make one. Name and Rule only go for a person's own.
type ProgramOptions struct {
	Name    string `json:"name"`
	Rule    string `json:"rule"`
	Weekly  bool   `json:"weekly"`
	Action  string `json:"action"` // "" goes back to the usual
	Always  bool   `json:"always"`
	Appears string `json:"appears"`
	Parts   string `json:"parts"`
}

func (o *ProgramOptions) check(l *Following, own bool, id string) error {
	bad := integrations.FieldErrors{}
	if own {
		o.Name = strings.Join(strings.Fields(o.Name), " ")
		if o.Name == "" || len(o.Name) > 80 {
			bad["name"] = "Enter a name of up to 80 characters."
		} else if slices.ContainsFunc(l.Programs, func(p *Program) bool { return p.ID != id && strings.EqualFold(p.Name, o.Name) }) {
			bad["name"] = "This league already has a program with this name."
		}
		if _, err := compile(o.Rule); err != nil {
			bad["rule"] = err.Error()
		}
	}
	if !slices.Contains([]string{"", sports.Grab, sports.Teams, sports.Optional, sports.Skip}, o.Action) {
		bad["action"] = "Choose what to do."
	}
	if o.Appears != "movie" && o.Appears != "show" {
		bad["appears"] = "Choose how it appears."
	}
	if o.Parts != "" && o.Parts != "one" && o.Parts != "three" {
		bad["parts"] = "Choose how its parts appear."
	}
	if len(bad) > 0 {
		return bad
	}
	return nil
}

// compile checks a person's RegEx. Go's kind always takes time in proportion to the text, so none can hang.
// ownRule finds the events of a person's own program: those whose name fits, unless it has one of the words to
// leave out.
type ownRule struct {
	yes *regexp.Regexp
	no  []string
}

func (m *ownRule) MatchString(name string) bool {
	if !m.yes.MatchString(name) {
		return false
	}
	name = " " + strings.Join(strings.FieldsFunc(strings.ToLower(name), apart), " ") + " "
	return !slices.ContainsFunc(m.no, func(w string) bool { return strings.Contains(name, w) })
}

func apart(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// compile reads a rule: a RegEx, and on a second line the words to leave out, with commas between them.
func compile(rule string) (*ownRule, error) {
	rule, leave, _ := strings.Cut(rule, "\n")
	if strings.TrimSpace(rule) == "" || len(rule) > 300 || len(leave) > 300 {
		return nil, errors.New("Choose words, or enter a RegEx of up to 300 characters.")
	}
	re, err := regexp.Compile("(?i)" + rule)
	if err != nil {
		return nil, errors.New("This RegEx isn't complete, or uses something Cachearr doesn't support. Check its brackets.")
	}
	m := &ownRule{yes: re}
	for _, w := range strings.Split(strings.ToLower(leave), ",") {
		if w = strings.Join(strings.FieldsFunc(w, apart), " "); w != "" {
			m.no = append(m.no, " "+w+" ")
		}
	}
	return m, nil
}

func (s *Service) SetProgram(ctx context.Context, actor, id string, o ProgramOptions) error {
	var league string
	if err := s.db.QueryRowContext(ctx, "SELECT league_id FROM sport_programs WHERE id=?", id).Scan(&league); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	l, err := s.league(ctx, league)
	if err != nil {
		return err
	}
	p := l.program(id)
	if !p.Own {
		o.Name, o.Rule, o.Weekly = p.Name, "", p.Weekly
	}
	if err := o.check(l, p.Own, id); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_programs SET name=?,rule=?,weekly=?,action=CASE WHEN ?4='' THEN action ELSE ?4 END,chosen=?4<>'',always=?,appears=?,parts=? WHERE id=?",
		o.Name, o.Rule, o.Weekly, o.Action, o.Always, o.Appears, o.Parts, id); err != nil {
		return err
	}
	if err := events.Add(ctx, s.db, actor, "sport.changed", l.Name, o.Name); err != nil {
		return err
	}
	if err := s.sortLeague(ctx, league); err != nil {
		return err
	}
	if p.Appears != o.Appears || p.Parts != o.Parts {
		return s.reshape(ctx, id)
	}
	return nil
}

func (s *Service) AddProgram(ctx context.Context, actor, league string, o ProgramOptions) error {
	l, err := s.league(ctx, league)
	if err != nil {
		return err
	}
	if o.Action == "" {
		o.Action = sports.Grab
	}
	if err := o.check(l, true, ""); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO sport_programs(id,league_id,name,heading,own,rule,weekly,action,chosen,always,appears,parts,start,score) VALUES(?,?,?,'Your Own Programs',1,?,?,?,1,?,?,?,?,?)",
		rand.Text(), league, o.Name, o.Rule, o.Weekly, o.Action, o.Always, o.Appears, o.Parts, l.start, l.start); err != nil {
		return err
	}
	if err := events.Add(ctx, s.db, actor, "sport.changed", l.Name, o.Name); err != nil {
		return err
	}
	return s.sortLeague(ctx, league)
}

// DeleteProgram takes away one of a person's own. Its events go back to where they'd be without it.
func (s *Service) DeleteProgram(ctx context.Context, actor, id string) error {
	var league, name string
	err := s.db.QueryRowContext(ctx, "SELECT l.id,p.name FROM sport_programs p JOIN sport_leagues l ON l.id=p.league_id WHERE p.id=? AND p.own=1", id).Scan(&league, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sport_programs WHERE id=?", id); err != nil {
		return err
	}
	if err := events.Add(ctx, s.db, actor, "sport.program_deleted", name, ""); err != nil {
		return err
	}
	return s.sortLeague(ctx, league)
}

// Trial is one event's name, and whether a rule fits it.
type Trial struct {
	Name string `json:"name"`
	Fits bool   `json:"fits"`
}

// TryRule shows which of a league's events a rule fits, those closest to today first.
func (s *Service) TryRule(ctx context.Context, league, rule string) ([]Trial, int, error) {
	re := &ownRule{yes: regexp.MustCompile(`$^`)}
	if rule != "" {
		var err error
		if re, err = compile(rule); err != nil {
			return nil, 0, integrations.FieldErrors{"rule": err.Error()}
		}
	}
	names, err := s.eventIDs(ctx, "SELECT name FROM sport_events WHERE league_id=? AND gone=0 ORDER BY ABS(ends-?) LIMIT 2000", league, s.Now().Unix())
	if err != nil {
		return nil, 0, err
	}
	yes, no, n := []Trial{}, []Trial{}, 0
	for _, x := range names {
		if re.MatchString(x) {
			if n++; len(yes) < 60 {
				yes = append(yes, Trial{x, true})
			}
		} else if len(no) < 60 {
			no = append(no, Trial{x, false})
		}
	}
	return append(yes, no...), n, nil
}

// SetTeam follows one more team or fighter in a league.
func (s *Service) SetTeam(ctx context.Context, actor, league string, t SportTeam) error {
	l, err := s.league(ctx, league)
	if err != nil {
		return err
	}
	list := []SportTeam{t}
	if err := cleanTeams(list); err != nil {
		return integrations.FieldErrors{"team": err.Error()}
	}
	t = list[0]
	if _, err := s.db.ExecContext(ctx, "INSERT INTO sport_teams(league_id,id,name,kind) VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET name=excluded.name", league, t.ID, t.Name, t.Kind); err != nil {
		return err
	}
	if err := events.Add(ctx, s.db, actor, "sport.followed", t.Name, l.Name); err != nil {
		return err
	}
	if l.OnlyTeams { // its schedule isn't here yet
		if _, err := s.db.ExecContext(ctx, "UPDATE sport_leagues SET read_at=0,full_at=0 WHERE id=?", league); err != nil {
			return err
		}
		if err := s.queue.Add(ctx, jobs.Job{Type: jobSportRead, Key: jobSportRead + " now", Priority: 8}); err != nil {
			return err
		}
	}
	return s.sortLeague(ctx, league)
}

func (s *Service) RefreshLeague(ctx context.Context, id string) error {
	r, err := s.db.ExecContext(ctx, "UPDATE sport_leagues SET read_at=0,full_at=0 WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return s.queue.Add(ctx, jobs.Job{Type: jobSportRead, Key: jobSportRead + " now", Priority: 8})
}

type league struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Sport string `json:"sport"`

	logo   string
	others []string
}

// FoundSport is something that can be followed.
type FoundSport struct {
	Kind      string `json:"kind"` // league, team, fighter or olympics
	ID        string `json:"id"`
	Name      string `json:"name"`
	Sport     string `json:"sport"`
	Country   string `json:"country"`
	Score     int    `json:"score"` // the estimate, or -1 if there's none
	Following bool   `json:"following"`
}

const catalogDays = 7

func (s *Service) schedules() (*sportarr.Client, error) {
	if s.Sportarr == nil {
		return nil, &remote.Outage{Message: "Sports schedules can't be read."}
	}
	return s.Sportarr, nil
}

// catalog lists the leagues there are. Their names are read again after a week.
func (s *Service) catalog(ctx context.Context) ([]league, error) {
	var at int64
	if err := s.saved(ctx, "sports_catalog", &at); err != nil {
		return nil, err
	}
	s.catalogued.Lock()
	defer s.catalogued.Unlock()
	if s.Now().Unix()-at > catalogDays*24*3600 {
		c, err := s.schedules()
		if err != nil {
			return nil, err
		}
		list, err := c.Leagues(ctx)
		if err != nil && at == 0 {
			return nil, err
		}
		if err == nil && len(list) > 0 {
			tx, err := s.db.BeginTx(ctx, nil)
			if err != nil {
				return nil, err
			}
			defer tx.Rollback()
			if _, err := tx.ExecContext(ctx, "DELETE FROM sport_catalog"); err != nil {
				return nil, err
			}
			for _, l := range list {
				names := slices.DeleteFunc(slices.Clone(l.Others), func(n string) bool { return strings.HasPrefix(n, "UUID:") || strings.TrimSpace(n) == "" })
				others, _ := json.Marshal(append([]string{}, names...))
				if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO sport_catalog VALUES(?,?,?,?,?)", l.ID, l.Name, l.Sport, l.Logo, string(others)); err != nil {
					return nil, err
				}
			}
			if err := tx.Commit(); err != nil {
				return nil, err
			}
			if err := save(ctx, s.db, "sports_catalog", s.Now().Unix()); err != nil {
				return nil, err
			}
		}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,sport,logo,others FROM sport_catalog ORDER BY name COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []league
	for rows.Next() {
		var l league
		var others string
		if err := rows.Scan(&l.ID, &l.Name, &l.Sport, &l.logo, &others); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(others), &l.others); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Service) catalogEntry(ctx context.Context, id string) (*league, error) {
	list, err := s.catalog(ctx)
	if err != nil {
		return nil, err
	}
	n := slices.IndexFunc(list, func(l league) bool { return l.ID == id })
	if n < 0 {
		return nil, ErrNotFound
	}
	return &list[n], nil
}

// Leagues a fighter may be in, whatever their score.
var fightLeagues = []string{"lg-000080", "lg-000079", "lg-000195", "lg-000081", "lg-000091"}

// FindSports looks for leagues and teams. Leagues without events now are left out.
func (s *Service) FindSports(ctx context.Context, words string) ([]FoundSport, error) {
	words = strings.ToLower(strings.Join(strings.Fields(words), " "))
	if words == "" {
		return []FoundSport{}, nil
	}
	list, err := s.catalog(ctx)
	if err != nil {
		return nil, err
	}
	on := map[string]bool{}
	mine, err := s.leagues(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, l := range mine {
		on[l.ID] = !l.OnlyTeams
		for _, t := range l.Teams {
			on[t.ID] = true
		}
	}
	type ranked struct {
		FoundSport
		rank int
	}
	var out []ranked
	if len(words) > 2 && strings.Contains("olympics", words) || strings.HasPrefix(words, "olympic") {
		out = append(out, ranked{FoundSport{Kind: "olympics", ID: "olympics", Name: "Olympics", Sport: "Olympics", Country: "International", Score: -1}, 1})
	}
	for _, l := range list {
		e, ok := sports.Known(l.ID)
		if !ok || strings.HasPrefix(l.Name, "Olympics ") {
			continue
		}
		f := FoundSport{Kind: "league", ID: l.ID, Name: l.Name, Sport: l.Sport, Country: e.Country, Score: e.Score, Following: on[l.ID]}
		name := strings.ToLower(l.Name)
		switch {
		case name == words || slices.ContainsFunc(l.others, func(o string) bool { return strings.EqualFold(o, words) }):
			out = append(out, ranked{f, 0})
		case strings.HasPrefix(name, words):
			out = append(out, ranked{f, 2})
		case strings.Contains(name+" "+strings.ToLower(strings.Join(l.others, " ")+" "+l.Sport+" "+e.Country), words):
			out = append(out, ranked{f, 3})
		}
	}
	slices.SortStableFunc(out, func(a, b ranked) int { return cmp.Or(a.rank-b.rank, b.Score-a.Score) })
	found := []FoundSport{}
	for _, r := range out[:min(len(out), 60)] {
		found = append(found, r.FoundSport)
	}
	if len(words) >= 3 {
		c, err := s.schedules()
		if err != nil {
			return nil, err
		}
		teams, err := c.Search(ctx, words)
		if err != nil {
			if len(found) == 0 {
				return nil, explain(err)
			}
			return found, nil
		}
		for n, name := range sports.KnownTeams(words) { // the search answers with a few look-alikes, which may leave these out
			if n < 3 && !slices.ContainsFunc(teams, func(t sportarr.Found) bool { return t.Name == name }) {
				if more, err := c.Search(ctx, name); err == nil {
					teams = append(teams, more...)
				}
			}
		}
		var some []FoundSport
		seen, same := map[string]bool{}, false
		for _, t := range teams {
			if t.Kind == "team" && !seen[t.ID] && !strings.HasPrefix(t.Name, "_") && sports.Holds(t.Name, words) {
				seen[t.ID], same = true, same || strings.EqualFold(t.Name, words)
				some = append(some, FoundSport{Kind: "team", ID: t.ID, Name: t.Name, Sport: sports.TeamLeague(t.Name), Score: -1, Following: on[t.ID]})
			}
		}
		slices.SortStableFunc(some, func(a, b FoundSport) int { return cmp.Compare(b.Sport, a.Sport) }) // the well-known first
		found = append(found, some...)
		if !same && len(found) < 4 && strings.Contains(words, " ") { // schedules know no fighters
			found = append(found, FoundSport{Kind: "fighter", ID: "", Name: titled2(words), Sport: "Combat", Score: -1})
		}
	}
	return found, nil
}

func titled2(s string) string {
	words := strings.Fields(s)
	for n, w := range words {
		r := []rune(w)
		words[n] = strings.ToUpper(string(r[:1])) + string(r[1:])
	}
	return strings.Join(words, " ")
}

// SportChoices is what the window for following something offers.
type SportChoices struct {
	Teams   []SportTeam  `json:"teams"`   // of a league
	Leagues []FoundSport `json:"leagues"` // that a team or a fighter is in
	Begin   string       `json:"begin"`   // as new ones start
	Length  string       `json:"length"`
}

func (s *Service) SportChoices(ctx context.Context, kind, id string) (*SportChoices, error) {
	set, err := s.SportSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := &SportChoices{Teams: []SportTeam{}, Leagues: []FoundSport{}, Begin: set.Begin, Length: set.Length}
	c, err := s.schedules()
	if err != nil {
		return nil, err
	}
	list, err := s.catalog(ctx)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "league":
		n := slices.IndexFunc(list, func(l league) bool { return l.ID == id })
		if n < 0 {
			return nil, ErrNotFound
		}
		if list[n].Sport == "Combat" || list[n].Sport == "Motorsport" || list[n].Sport == "Golf" { // weight classes, cars and nobody
			return out, nil
		}
		teams, err := c.Teams(ctx, id)
		if err != nil {
			return nil, explain(err)
		}
		for _, t := range teams {
			if !strings.HasPrefix(t.Name, "_") {
				out.Teams = append(out.Teams, SportTeam{t.ID, t.Name, "team"})
			}
		}
		slices.SortFunc(out.Teams, func(a, b SportTeam) int { return strings.Compare(a.Name, b.Name) })
	case "team":
		some, err := c.TeamEvents(ctx, id)
		if err != nil {
			return nil, explain(err)
		}
		for _, l := range list {
			if slices.ContainsFunc(some, func(e struct {
				sportarr.Event
				League string `json:"leagueName"`
			}) bool {
				return e.League == l.Name
			}) {
				if e, ok := sports.Known(l.ID); ok {
					out.Leagues = append(out.Leagues, FoundSport{Kind: "league", ID: l.ID, Name: l.Name, Sport: l.Sport, Country: e.Country, Score: e.Score})
				}
			}
		}
	case "fighter":
		for _, l := range list {
			if e, ok := sports.Known(l.ID); ok && l.Sport == "Combat" && (e.Score >= 2 || slices.Contains(fightLeagues, l.ID)) {
				out.Leagues = append(out.Leagues, FoundSport{Kind: "league", ID: l.ID, Name: l.Name, Sport: l.Sport, Country: e.Country, Score: e.Score})
			}
		}
		slices.SortStableFunc(out.Leagues, func(a, b FoundSport) int { return b.Score - a.Score })
	default:
		return nil, ErrNotFound
	}
	return out, nil
}

// Subscription is one sport of the Olympics, and what a person wants of it.
type Subscription struct {
	sports.OlympicSport
	On     bool   `json:"on"`
	Who    string `json:"who"`
	With   bool   `json:"with"` // mixed events too
	Medals bool   `json:"medals"`
	Extra  bool   `json:"highlights"`
	Listed bool   `json:"listed"` // schedules have it
}

func (s *Service) Olympics(ctx context.Context) ([]Subscription, error) {
	mine, err := s.leagues(ctx, "WHERE id LIKE '%:%'")
	if err != nil {
		return nil, err
	}
	out := []Subscription{}
	for _, o := range sports.Olympics() {
		x := Subscription{OlympicSport: o, Who: "all", With: true, Listed: len(o.Leagues) > 0}
		for _, l := range mine {
			if l.ID == o.Key {
				x.On, x.Who, x.With, x.Medals, x.Extra = true, l.Who, l.Mixed, l.Medals, l.Highlights
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func (s *Service) Subscribe(ctx context.Context, actor string, x Subscription) error {
	if !s.SportsOn(ctx) {
		return &Stop{"Sports are turned off in Settings."}
	}
	n := slices.IndexFunc(sports.Olympics(), func(o sports.OlympicSport) bool { return o.Key == x.Key })
	if n < 0 {
		return ErrNotFound
	}
	o := sports.Olympics()[n]
	if !x.On {
		return s.Unfollow(ctx, actor, o.Key, "")
	}
	if len(o.Leagues) == 0 {
		return &Stop{o.Name + " isn't in the schedules yet, so Cachearr can't look for it."}
	}
	if x.Who != "all" && x.Who != "men" && x.Who != "women" {
		return integrations.FieldErrors{"who": "Choose men's, women's or both."}
	}
	now := s.Now()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO sport_leagues(id,name,sport,country,start,who,mixed,medals,highlights,begin,created_at) VALUES(?,?,'Olympics','',5,?,?,?,?,?,?)
		ON CONFLICT DO UPDATE SET who=excluded.who, mixed=excluded.mixed, medals=excluded.medals, highlights=excluded.highlights`, o.Key, o.Name, x.Who, x.With, x.Medals, x.Extra, now.Format(day), now.Unix()); err != nil {
		return err
	}
	if err := events.Add(ctx, s.db, actor, "sport.followed", "Olympics", o.Name); err != nil {
		return err
	}
	s.hub.Publish(SportTopic)
	return errors.Join(s.sortLeague(ctx, o.Key), s.queue.Add(ctx, jobs.Job{Type: jobSportRead, Key: jobSportRead + " now", Priority: 8}))
}

// Confidence explains a score.
type Confidence struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	League   string       `json:"league"`
	LeagueID string       `json:"leagueId"`
	Low      int          `json:"low"`
	High     int          `json:"high"`
	Start    int          `json:"start"`
	Off      bool         `json:"off"`
	Moves    []ScoreMove  `json:"moves"` // the latest, the oldest of them first
	Next     *SportEvent  `json:"next"`
	Programs []Confidence `json:"programs"`
}

type ScoreMove struct {
	Name  string `json:"name"`
	Day   string `json:"day"`
	Found bool   `json:"found"`
	Score int    `json:"score"`
}

func (s *Service) Confidence(ctx context.Context, id string) (*Confidence, error) {
	list, err := s.leagues(ctx, "WHERE id=?1 OR id=(SELECT league_id FROM sport_programs WHERE id=?1)", id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	l := list[0]
	one := func(p *Program) Confidence {
		return Confidence{ID: p.ID, Name: p.Name, League: l.Name, LeagueID: l.ID, Low: p.Score, High: p.Score, Start: p.start, Off: p.Action != sports.Grab && p.Action != sports.Teams, Moves: []ScoreMove{}, Programs: []Confidence{}}
	}
	if p := l.program(id); p != nil {
		c := one(p)
		rows, err := s.db.QueryContext(ctx, "SELECT name,day,found,score FROM sport_scores WHERE program_id=? ORDER BY id DESC LIMIT 6", id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var m ScoreMove
			if err := rows.Scan(&m.Name, &m.Day, &m.Found, &m.Score); err != nil {
				return nil, err
			}
			c.Moves = append(c.Moves, m)
		}
		slices.Reverse(c.Moves)
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
		next, err := s.sportEvents(ctx, "e.program_id=? AND e.status IN ('waiting','wanted','working') AND e.counted=0 AND e.ends>? ORDER BY e.ends LIMIT 1", id, s.Now().Add(-sports.Window).Unix())
		if err == nil && len(next) > 0 {
			c.Next = next[0]
		}
		return &c, err
	}
	l.span()
	c := &Confidence{ID: l.ID, Name: l.Name, LeagueID: l.ID, Low: l.Low, High: l.High, Start: l.start, Moves: []ScoreMove{}, Programs: []Confidence{}}
	for _, p := range l.Programs {
		c.Programs = append(c.Programs, one(p))
	}
	return c, nil
}
