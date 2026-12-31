package library

import (
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/release"
	"cachearr/internal/sports"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
)

func addEvent(ctx context.Context, x execer, id, actor, action, name string) error {
	return events.AddFor(ctx, x, id, actor, action, name, "")
}

// SportEvent is one event as the pages show it.
type SportEvent struct {
	ID        string       `json:"id"`
	LeagueID  string       `json:"leagueId"`
	League    string       `json:"league"`
	Sport     string       `json:"sport"`
	ProgramID string       `json:"programId"`
	Program   string       `json:"program"`
	Name      string       `json:"name"`
	Day       string       `json:"day"`
	Starts    int64        `json:"starts"`
	Ends      int64        `json:"ends"`
	Venue     string       `json:"venue"`
	Home      string       `json:"home"`
	Away      string       `json:"away"`
	Status    string       `json:"status"`
	Note      string       `json:"note"`
	ByHand    int          `json:"byHand"`
	Always    bool         `json:"always"`        // this event
	AllAlways bool         `json:"alwaysProgram"` // all of its program
	Profile   string       `json:"profile"`
	Parts     string       `json:"parts"` // one or three, as chosen for it
	Expects   []string     `json:"expects"`
	Files     []*SportFile `json:"files"`
	Score     int          `json:"score"` // the program's
	Counted   int          `json:"counted"`
	Appears   string       `json:"appears"`
	HasResult bool         `json:"hasResult"`
	Searched  int64        `json:"searchedAt"`
	NextAt    int64        `json:"nextAt"`
	Misses    int          `json:"misses"`
	Pictures  bool         `json:"pictures"` // there may be one
	Added     int64        `json:"added"`    // when its latest file came
	Archived  bool         `json:"archived"`

	season, result, poster, thumb, fanart, logo string
	event                                       sports.Event
	spec                                        *sports.Spec
}

func (s *Service) sportEvents(ctx context.Context, where string, args ...any) ([]*SportEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.id,e.league_id,l.name,l.sport,l.country,l.others,l.logo,e.program_id,COALESCE(p.name,''),COALESCE(p.weekly,0),COALESCE(p.always,0),COALESCE(p.score,l.start),COALESCE(p.appears,'movie'),
		e.name,e.day,e.starts,e.ends,e.season,e.round,e.venue,e.home,e.away,e.result,e.poster,e.thumb,e.fanart,e.status,e.note,e.by_hand,e.always,e.profile,e.parts,e.counted,e.searched_at,e.next_at,e.misses,
		COALESCE((SELECT MAX(linked_at) FROM sport_files f WHERE f.event_id=e.id),0)
		FROM sport_events e JOIN sport_leagues l ON l.id=e.league_id LEFT JOIN sport_programs p ON p.id=e.program_id WHERE e.gone=0 AND `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, at, old := []*SportEvent{}, map[string]*SportEvent{}, longAgo(s.Now().UTC())
	for rows.Next() {
		e := &SportEvent{Files: []*SportFile{}}
		var country, others, round string
		var weekly bool
		if err := rows.Scan(&e.ID, &e.LeagueID, &e.League, &e.Sport, &country, &others, &e.logo, &e.ProgramID, &e.Program, &weekly, &e.AllAlways, &e.Score, &e.Appears, &e.Name, &e.Day, &e.Starts, &e.Ends, &e.season, &round, &e.Venue, &e.Home, &e.Away,
			&e.result, &e.poster, &e.thumb, &e.fanart, &e.Status, &e.Note, &e.ByHand, &e.Always, &e.Profile, &e.Parts, &e.Counted, &e.Searched, &e.NextAt, &e.Misses, &e.Added); err != nil {
			return nil, err
		}
		e.HasResult = e.result != ""
		e.Pictures = e.poster+e.thumb+e.fanart+e.logo != ""
		e.Archived = e.Sport == "Combat" && e.Day < old
		e.event = sports.Event{ID: e.ID, Name: e.Name, Season: e.season, Round: round, Day: e.Day, Starts: e.Starts, Home: e.Home, Away: e.Away}
		rule := sports.League{Name: e.League, Sport: e.Sport, Country: country}
		json.Unmarshal([]byte(others), &rule.Others)
		if strings.Contains(e.LeagueID, ":") {
			for _, o := range sports.Olympics() {
				if o.Key == e.LeagueID && len(o.Leagues) > 0 {
					e.spec = sports.DescribeOlympic(e.event, o.Leagues[0], o.Name)
				}
			}
		}
		if e.spec == nil {
			e.spec = sports.Describe(e.event, rule, weekly)
		}
		e.Expects = e.spec.Parts
		out, at[e.ID] = append(out, e), e
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(out) == 0 {
		return out, err
	}
	some := out
	for len(some) > 0 { // in parts, as a question can only have so many answers
		n := min(len(some), 500)
		marks, args := strings.TrimSuffix(strings.Repeat("?,", n), ","), []any{}
		for _, e := range some[:n] {
			args = append(args, e.ID)
		}
		list, err := s.sportFiles(ctx, "WHERE event_id IN ("+marks+")", args...)
		if err != nil {
			return nil, err
		}
		for _, f := range list {
			at[f.event].Files = append(at[f.event].Files, f)
		}
		some = some[n:]
	}
	return out, nil
}

func (s *Service) sportEvent(ctx context.Context, id string) (*SportEvent, error) {
	list, err := s.sportEvents(ctx, "e.id=?", id)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// EventDetails is one event's page.
type EventDetails struct {
	*SportEvent
	Three  bool   `json:"three"`  // how its parts appear now
	Lost   int    `json:"lost"`   // days in which a lost file is replaced
	Until  int64  `json:"until"`  // when a cached file would be too late to count
	Result string `json:"result"` // only once scores are shown
	Own    bool   `json:"ownPicture"`

	History []events.Event `json:"history"`
}

func (s *Service) SportEvent(ctx context.Context, id string, result bool) (*EventDetails, error) {
	e, err := s.sportEvent(ctx, id)
	if err != nil {
		return nil, err
	}
	l, err := s.league(ctx, e.LeagueID)
	if err != nil {
		return nil, err
	}
	set, err := s.SportSettings(ctx)
	if err != nil {
		return nil, err
	}
	d := &EventDetails{SportEvent: e, Lost: l.Lost, Until: e.Ends + int64(sports.Window/time.Second), Own: s.ownPicture(ctx, id) != nil}
	if d.Lost < 0 {
		d.Lost = set.Lost
	}
	d.Three = cmp.Or(e.Parts, programParts(l.program(e.ProgramID)), set.Parts) == "three"
	if result || set.Scores {
		d.Result = e.result
	}
	d.History, err = events.For(ctx, s.db, id, 50)
	return d, err
}

// EventOptions are what can be chosen for one event.
type EventOptions struct {
	Always  bool   `json:"always"`
	Profile string `json:"profile"`
	Parts   string `json:"parts"`
}

func (s *Service) SetEvent(ctx context.Context, actor, id string, o EventOptions) error {
	e, err := s.sportEvent(ctx, id)
	if err != nil {
		return err
	}
	bad := integrations.FieldErrors{}
	if o.Profile != "" {
		if _, ok, err := s.findProfile(ctx, o.Profile); err != nil {
			return err
		} else if !ok {
			bad["profile"] = "Choose a quality."
		}
	}
	if o.Parts != "" && o.Parts != "one" && o.Parts != "three" {
		bad["parts"] = "Choose how its parts appear."
	}
	if len(bad) > 0 {
		return bad
	}
	// Always looking for an event is also a way to want one that's off.
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET always=?1,profile=?2,parts=?3,by_hand=CASE WHEN ?1 AND status='skipped' THEN 1 ELSE by_hand END WHERE id=?4", o.Always, o.Profile, o.Parts, id); err != nil {
		return err
	}
	if err := addEvent(ctx, s.db, id, actor, "sport.changed", e.Name); err != nil {
		return err
	}
	if err := s.sortLeague(ctx, e.LeagueID); err != nil {
		return err
	}
	if e.Parts != o.Parts {
		if err := s.reshape(ctx, id); err != nil {
			return err
		}
	}
	return s.queue.Add(ctx, jobs.Job{Type: jobSportDue, Key: jobSportDue + " now"})
}

type SportResult struct {
	Part    string          `json:"part"`
	Hash    string          `json:"hash"`
	Title   string          `json:"title"`
	Indexer string          `json:"indexer"`
	Size    int64           `json:"size"`
	Score   int             `json:"score"`
	Points  []release.Point `json:"points"`
	Service string          `json:"service"`
	Reason  string          `json:"reason"`
	Untried string          `json:"untried"`
}

func (s *Service) SportResults(ctx context.Context, id string) ([]SportResult, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT part,hash,title,indexer,size,score,points,service,reason,untried FROM sport_results WHERE event_id=? ORDER BY place", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SportResult{}
	for rows.Next() {
		var r SportResult
		var points string
		if err := rows.Scan(&r.Part, &r.Hash, &r.Title, &r.Indexer, &r.Size, &r.Score, &points, &r.Service, &r.Reason, &r.Untried); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(points), &r.Points); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SportList is a page of events.
type SportList struct {
	Events  []*SportEvent `json:"events"`
	Leagues []SportChoice `json:"leagues"` // to choose from
	Years   []string      `json:"years"`
	More    bool          `json:"more"`
	Total   int           `json:"total"`
	Reading []string      `json:"reading"` // leagues whose older events are still on their way

	Programs []*ArchiveProgram `json:"programs"` // of the chosen league, in the archives
}

type SportChoice struct {
	LeagueID string `json:"leagueId"`
	League   string `json:"league"`
	Sport    string `json:"sport"`
}

// SportFilter narrows a list of events. What's empty doesn't count.
type SportFilter struct {
	Sport, League, Program, Words, Year string
	Oldest                              bool // first
}

// SportEvents lists the first pages of what's coming up, over, being looked for, ready, or no longer looked for.
// What's over in a combat sport goes from past to archives after some years. A league followed for its teams only has
// theirs in both.
func (s *Service) SportEvents(ctx context.Context, view string, f SportFilter, pages int) (*SportList, error) {
	status, ok := map[string]string{"past": "e.off=0 AND e.ends<=?1", "archives": "e.off=0 AND e.ends<=?1", "coming": "e.status='waiting'", "looking": "e.status IN ('wanted','working')", "ready": "e.status='available'", "stopped": "e.status='stopped'"}[view]
	if !ok {
		return nil, integrations.FieldErrors{"view": "Choose coming, past, archives, looking, ready or stopped."}
	}
	all, err := s.leagues(ctx, "")
	if err != nil {
		return nil, err
	}
	out, at := &SportList{Events: []*SportEvent{}, Leagues: []SportChoice{}, Years: []string{}, Reading: []string{}, Programs: []*ArchiveProgram{}}, map[string]*Following{}
	for _, l := range all {
		out.Leagues, at[l.ID] = append(out.Leagues, SportChoice{l.ID, l.Name, l.Sport}), l
		if view == "archives" && l.collected() && l.historyAt == 0 && l.Note == "" && (f.League == "" || f.League == l.ID) {
			out.Reading = append(out.Reading, l.Name)
		}
	}
	order := " ORDER BY e.day DESC,e.ends DESC,e.name,e.id"
	if view == "coming" || f.Oldest {
		order = " ORDER BY e.day,e.ends,e.name,e.id"
	}
	rows, err := s.db.QueryContext(ctx, "SELECT e.id,e.league_id,e.name,e.home,e.away,e.day,e.program_id FROM sport_events e WHERE e.gone=0 AND ?1>0 AND "+status+order, s.Now().Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []any
	years, words, old := map[string]bool{}, strings.Fields(f.Words), longAgo(s.Now().UTC())
	for rows.Next() {
		var e sports.Event
		var league, program string
		if err := rows.Scan(&e.ID, &league, &e.Name, &e.Home, &e.Away, &e.Day, &program); err != nil {
			return nil, err
		}
		l := at[league]
		if l == nil || f.Sport != "" && l.Sport != f.Sport || f.League != "" && l.ID != f.League || f.Program != "" && program != f.Program || (view == "past" || view == "archives") && (l.OnlyTeams && l.ours(&e) == "" || (l.collected() && e.Day < old) != (view == "archives")) {
			continue
		}
		year := e.Day[:min(4, len(e.Day))]
		years[year] = true
		if (f.Year == "" || f.Year == year) && (view == "archives" && sports.Finds(e.Name+" "+l.Name+" "+year, words) || view != "archives" && holds(e.Name+" "+l.Name, words)) {
			ids = append(ids, e.ID)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	out.Years = slices.AppendSeq(out.Years, maps.Keys(years))
	slices.Sort(out.Years)
	slices.Reverse(out.Years)
	out.Total = len(ids)
	if l := at[f.League]; view == "archives" && l != nil && l.collected() {
		if out.Programs, err = s.archivePrograms(ctx, l, f.Year); err != nil {
			return nil, err
		}
	}
	most := 50 * min(max(pages, 1), 200)
	out.More = len(ids) > most
	if ids = ids[:min(most, len(ids))]; len(ids) > 0 {
		out.Events, err = s.sportEvents(ctx, "e.id IN ("+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+")"+order, ids...)
	}
	return out, err
}

func holds(name string, words []string) bool {
	name = strings.ToLower(name)
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, strings.ToLower(w)) })
}

// ShelfItem is a poster in the library: a show of sports, or one event.
type ShelfItem struct {
	Kind     string `json:"kind"` // show or event
	ID       string `json:"id"`   // of the event, or of the latest one in a show
	Title    string `json:"title"`
	League   string `json:"league"`
	LeagueID string `json:"leagueId"`
	Sport    string `json:"sport"`
	Day      string `json:"day"`
	Ready    int    `json:"ready"`
	Looking  int    `json:"looking"`
	Coming   int    `json:"coming"`
	Added    int64  `json:"added"`
}

// SportShelf lists what's there or being looked for. Events still to come only show with what they belong to.
func (s *Service) SportShelf(ctx context.Context) ([]*ShelfItem, error) {
	list, err := s.sportEvents(ctx, "e.status IN ('available','wanted','working','waiting','stopped') ORDER BY e.ends DESC")
	if err != nil {
		return nil, err
	}
	all, err := s.leagues(ctx, "")
	if err != nil {
		return nil, err
	}
	at := map[string]*Following{}
	for _, l := range all {
		at[l.ID] = l
	}
	out, shows := []*ShelfItem{}, map[string]*ShelfItem{}
	for _, e := range list {
		l := at[e.LeagueID]
		x := &ShelfItem{Kind: "event", ID: e.ID, Title: e.Name, League: e.League, LeagueID: e.LeagueID, Day: e.Day, Added: e.Added}
		if l != nil {
			x.Sport = l.Sport
		}
		if e.Appears == "show" {
			show, _, _ := e.inShow(l, l.program(e.ProgramID))
			if shows[show] == nil {
				x.Kind, x.Title, shows[show] = "show", show, x
				out = append(out, x)
			}
			x = shows[show]
			x.Added = max(x.Added, e.Added)
			if e.Day > x.Day || x.Coming == 0 && e.Status != "waiting" && x.Ready+x.Looking == 0 {
				x.ID = e.ID
			}
		} else if e.Status == "waiting" || e.Status == "stopped" {
			continue
		} else {
			out = append(out, x)
		}
		switch e.Status {
		case "available":
			x.Ready++
		case "wanted", "working":
			x.Looking++
		case "waiting":
			x.Coming++
		}
	}
	return out, nil
}

// SportShow is the page of one that appears as a TV show.
type SportShow struct {
	Title    string        `json:"title"`
	League   string        `json:"league"`
	LeagueID string        `json:"leagueId"`
	Program  string        `json:"program"` // whose score to show
	Low      int           `json:"low"`
	High     int           `json:"high"`
	Seasons  []SportSeason `json:"seasons"`
}

type SportSeason struct {
	Number int           `json:"number"`
	Events []*SportEvent `json:"events"`
}

func (s *Service) SportShow(ctx context.Context, title string) (*SportShow, error) {
	all, err := s.leagues(ctx, "")
	if err != nil {
		return nil, err
	}
	at := map[string]*Following{}
	for _, l := range all {
		l.span()
		at[l.ID] = l
	}
	list, err := s.sportEvents(ctx, "p.appears='show' AND e.status<>'skipped' ORDER BY e.ends DESC")
	if err != nil {
		return nil, err
	}
	var out *SportShow
	programs := map[string]bool{}
	for _, e := range list {
		l := at[e.LeagueID]
		show, season, _ := e.inShow(l, l.program(e.ProgramID))
		if show != title {
			continue
		}
		if out == nil {
			out = &SportShow{Title: show, League: l.Name, LeagueID: l.ID, Program: l.ID, Low: l.Low, High: l.High}
		}
		programs[e.ProgramID] = true
		if len(programs) == 1 {
			out.Program, out.Low, out.High = e.ProgramID, e.Score, e.Score
		} else {
			out.Program, out.Low, out.High = l.ID, l.Low, l.High
		}
		n := slices.IndexFunc(out.Seasons, func(x SportSeason) bool { return x.Number == season })
		if n < 0 {
			n, out.Seasons = len(out.Seasons), append(out.Seasons, SportSeason{Number: season})
		}
		out.Seasons[n].Events = append(out.Seasons[n].Events, e)
	}
	if out == nil {
		return nil, ErrNotFound
	}
	slices.SortFunc(out.Seasons, func(a, b SportSeason) int { return b.Number - a.Number })
	return out, nil
}

// SportNumbers are what Home shows about sports.
type SportNumbers struct {
	Ready     int          `json:"ready"`
	Looking   int          `json:"looking"`
	Coming    int          `json:"coming"`
	Stopped   int          `json:"stopped"`
	Qualities []NamedCount `json:"qualities"`
	Scores    []NamedCount `json:"scores"`
	Services  []NamedCount `json:"services"`
	Sports    []NamedCount `json:"sports"`
	Days      []SportDay   `json:"days"`
}

type NamedCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type SportDay struct {
	Date  string `json:"date"`
	Added int    `json:"added"`
	Bytes int64  `json:"bytes"`
}

func (s *Service) SportNumbers(ctx context.Context) (*SportNumbers, error) {
	out := &SportNumbers{Qualities: []NamedCount{{"4K", 0}, {"1080p", 0}, {"Below 1080p", 0}}, Scores: []NamedCount{{"80 or more", 0}, {"60 to 79", 0}, {"Below 60", 0}}, Services: []NamedCount{}, Sports: []NamedCount{}, Days: []SportDay{}}
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(status='available'),0),COALESCE(SUM(status IN ('wanted','working')),0),COALESCE(SUM(status='waiting'),0),COALESCE(SUM(status='stopped'),0) FROM sport_events WHERE gone=0").Scan(&out.Ready, &out.Looking, &out.Coming, &out.Stopped); err != nil {
		return nil, err
	}
	list, err := s.sportFiles(ctx, "")
	if err != nil {
		return nil, err
	}
	at := map[string]int{}
	for _, f := range list {
		q := 2
		if r := release.Parse(f.Release).Resolution; r >= 2160 {
			q = 0
		} else if r == 1080 {
			q = 1
		}
		out.Qualities[q].Count++
		q = 2
		if f.Score >= 80 {
			q = 0
		} else if f.Score >= 60 {
			q = 1
		}
		out.Scores[q].Count++
		at[f.Service]++
	}
	for name, n := range at {
		out.Services = append(out.Services, NamedCount{name, n})
	}
	slices.SortFunc(out.Services, func(a, b NamedCount) int { return cmp.Or(b.Count-a.Count, strings.Compare(a.Name, b.Name)) })
	rows, err := s.db.QueryContext(ctx, "SELECT l.sport,COUNT(*) FROM sport_events e JOIN sport_leagues l ON l.id=e.league_id WHERE e.status='available' GROUP BY l.sport ORDER BY 2 DESC,1")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c NamedCount
		if err := rows.Scan(&c.Name, &c.Count); err != nil {
			return nil, err
		}
		if len(out.Sports) < 5 {
			out.Sports = append(out.Sports, c)
		} else {
			out.Sports[4].Name, out.Sports[4].Count = "Other", out.Sports[4].Count+c.Count
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	now := s.Now()
	first := time.Date(now.Year(), now.Month(), now.Day()-6, 0, 0, 0, 0, now.Location())
	for n := range 7 {
		from, to := first.AddDate(0, 0, n), first.AddDate(0, 0, n+1)
		d := SportDay{Date: from.Format(day)}
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(DISTINCT event_id),COALESCE(SUM(size),0) FROM sport_arrivals WHERE at>=? AND at<?", from.Unix(), to.Unix()).Scan(&d.Added, &d.Bytes); err != nil {
			return nil, err
		}
		out.Days = append(out.Days, d)
	}
	return out, nil
}
