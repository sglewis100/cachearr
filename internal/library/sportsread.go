package library

import (
	"cachearr/internal/jobs"
	"cachearr/internal/remote"
	"cachearr/internal/sportarr"
	"cachearr/internal/sports"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	shortRead = 6 * time.Hour
	fullRead  = 7 * 24 * time.Hour
	pastRead  = 90 * 24 * time.Hour
)

// readSports brings the schedules of what's followed up to date: the days around today a few times a day, and all
// of it once a week. What combat sports had before that is read once, and again every few months.
func (s *Service) readSports(ctx context.Context) error {
	c, err := s.schedules()
	if err != nil {
		return err
	}
	s.reading.Lock()
	defer s.reading.Unlock()
	list, err := s.leagues(ctx, "WHERE read_at<=?", s.Now().Add(-shortRead).Unix())
	if err != nil {
		return err
	}
	if len(list) == 0 {
		jobs.Quiet(ctx)
		return nil
	}
	read, bad := 0, ""
	for _, l := range list {
		err := s.readLeague(ctx, c, l)
		var out *remote.Outage
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.Is(err, ErrNotFound): // no longer followed
			continue
		case errors.As(err, &out):
			bad = out.Message
		case err != nil:
			return err
		default:
			read++
			continue
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE sport_leagues SET note=?,read_at=? WHERE id=?", bad, s.Now().Add(time.Hour-shortRead).Unix(), l.ID); err != nil {
			return err
		}
		s.hub.Publish(SportTopic)
	}
	if bad != "" {
		jobs.Trouble(ctx, bad, "")
	} else {
		jobs.Say(ctx, plural(read, "schedule")+" read")
	}
	return s.queue.Add(ctx, jobs.Job{Type: jobSportDue, Key: jobSportDue + " now"})
}

func (s *Service) readLeague(ctx context.Context, c *sportarr.Client, l *Following) error {
	now := s.Now().UTC()
	full := l.fullAt < now.Add(-fullRead).Unix()
	at := func(days int) string { return now.AddDate(0, 0, days).Format(day) }
	var got []sportarr.Event
	upTo, whole := "", true // the schedule is known in full from today up to this day, or for good
	add := func(league, team, from, to string, back bool, most int) error {
		some, all, err := c.Events(ctx, league, team, from, to, back, most)
		got = append(got, some...)
		whole = whole && (all || back)
		return err
	}
	games := !slices.Contains([]string{"Combat", "Motorsport", "Golf"}, l.Sport) // years of those take few requests, and tell which are shows
	var err error
	switch {
	case l.Olympic:
		if !full && !s.gamesOn(now) {
			_, err := s.db.ExecContext(ctx, "UPDATE sport_leagues SET read_at=?,note='' WHERE id=?", now.Unix(), l.ID)
			return err
		}
		for _, o := range sports.Olympics() {
			if o.Key == l.ID {
				for _, id := range o.Leagues {
					err = errors.Join(err, add(id, "", max(l.Begin, at(-30)), "", false, 20))
				}
			}
		}
	case l.OnlyTeams && slices.ContainsFunc(l.Teams, func(t SportTeam) bool { return t.Kind == "team" }):
		for _, t := range l.Teams {
			if t.Kind == "team" {
				if full {
					err = errors.Join(err, add(l.ID, t.ID, "", at(-1), true, 3))
				}
				err = errors.Join(err, add(l.ID, t.ID, at(-4), "", false, 5))
			}
		}
	case full:
		past, most := at(-365), 40
		if !games {
			past, most = longAgo(now), 15
		}
		err = errors.Join(add(l.ID, "", past, at(-1), true, most), add(l.ID, "", at(-1), "", false, 40))
	default:
		upTo = at(14)
		err = add(l.ID, "", at(-4), upTo, false, 10)
	}
	if err != nil {
		return err
	}
	if err := s.keepEvents(ctx, l, got, at(1), upTo, whole); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_leagues SET read_at=?,full_at=CASE WHEN ? THEN ?1 ELSE full_at END,note='' WHERE id=?", now.Unix(), full, l.ID); err != nil {
		return err
	}
	if err := s.sortLeague(ctx, l.ID); err != nil || !l.collected() || l.historyAt > now.Add(-pastRead).Unix() {
		return err
	}
	return s.readHistory(ctx, c, l)
}

// readHistory reads what a league had before the part of its schedule that's read every week.
func (s *Service) readHistory(ctx context.Context, c *sportarr.Client, l *Following) error {
	until := longAgo(s.Now().UTC())
	var first sql.NullString // later than that where a busy league's recent years didn't fit in one reading
	if err := s.db.QueryRowContext(ctx, "SELECT MIN(day) FROM sport_events WHERE league_id=? AND gone=0 AND day>=?", l.ID, until).Scan(&first); err != nil {
		return err
	}
	got, _, err := c.Events(ctx, l.ID, "", "", max(until, first.String), false, 200)
	if err != nil {
		return err
	}
	if err := s.keepEvents(ctx, l, got, "", "", false); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_leagues SET history_at=? WHERE id=?", s.Now().Unix(), l.ID); err != nil {
		return err
	}
	return s.sortLeague(ctx, l.ID)
}

// gamesOn reports whether Olympic Games are on, or almost.
func (s *Service) gamesOn(now time.Time) bool {
	today, soon := now.Format(day), now.AddDate(0, 0, 30).Format(day)
	for _, g := range sports.OlympicGames {
		if soon >= g[2] && today <= g[3] {
			return true
		}
	}
	return false
}

func (s *Service) keepEvents(ctx context.Context, l *Following, got []sportarr.Event, from, upTo string, whole bool) error {
	raw := map[string]*sportarr.Event{}
	var list []sports.Event
	for n := range got {
		e := &got[n]
		name := strings.Join(strings.Fields(e.Name), " ")
		if e.ID == "" || name == "" || raw[e.ID] != nil {
			continue
		}
		starts := e.Starts()
		d := e.Day
		if len(d) > 10 {
			d = d[:10]
		}
		if _, err := time.Parse(day, d); err != nil {
			if starts.IsZero() {
				continue
			}
			d = starts.Format(day)
		}
		if l.Olympic { // these leagues hold qualifiers from the years before as well
			g, ok := sports.OlympicGames[d[:4]]
			if !ok || !strings.HasPrefix(l.ID, g[1]+":") || d < g[2] || d > g[3] {
				continue
			}
		}
		x := sports.Event{ID: e.ID, Name: name, Season: e.Season, Round: e.Round, Day: d, Home: strings.TrimSpace(e.Home), Away: strings.TrimSpace(e.Away)}
		if !starts.IsZero() {
			x.Starts = starts.Unix()
		}
		raw[e.ID] = e
		list = append(list, x)
	}
	first := map[string]*sportarr.Event{}
	nights := sports.Nights(list, l.rules())
	for n, e := range nights { // a night has the pictures of its first entry
		if first[e.ID] = raw[e.ID]; first[e.ID] == nil {
			for _, o := range list {
				if o.Season == e.Season && o.Round == e.Round && (e.Round != "" || o.Day == e.Day) {
					first[e.ID] = raw[o.ID]
					break
				}
			}
		}
		if first[e.ID] == nil {
			nights[n].ID = ""
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var there bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sport_leagues WHERE id=?)", l.ID).Scan(&there); err != nil {
		return err
	} else if !there {
		return ErrNotFound
	}
	seen := map[string]bool{}
	for _, e := range nights {
		if e.ID == "" {
			continue
		}
		seen[e.ID] = true
		r := first[e.ID]
		result := ""
		if r.HomeGot != "" && r.AwayGot != "" {
			result = fmt.Sprintf("%s %s, %s %s", e.Home, r.HomeGot, e.Away, r.AwayGot)
		}
		ends := sports.Ends(&e, l.Sport)
		if l.Name == "UFC" && e.Starts > 0 {
			ends = time.Unix(e.Starts, 0).Add(time.Duration(sports.Length(l.Sport, e.Name, sports.Full)) * time.Minute)
		}
		counted := 0
		if ends.Unix() < l.created { // only what comes after counts
			counted = 2
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sport_events(id,league_id,name,day,starts,ends,season,round,venue,home,away,result,poster,thumb,fanart,off,counted) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT DO UPDATE SET name=excluded.name,day=excluded.day,starts=excluded.starts,ends=excluded.ends,season=excluded.season,round=excluded.round,venue=excluded.venue,home=excluded.home,away=excluded.away,
			result=excluded.result,poster=excluded.poster,thumb=excluded.thumb,fanart=excluded.fanart,off=excluded.off,gone=0 WHERE league_id=excluded.league_id`,
			e.ID, l.ID, e.Name, e.Day, e.Starts, ends.Unix(), e.Season, e.Round, r.Venue, e.Home, e.Away, result, r.Poster, r.Thumb, r.Fanart, r.Off(), counted); err != nil {
			return err
		}
	}
	if whole && len(seen) > 0 { // what's no longer listed was moved or called off
		rows, err := tx.QueryContext(ctx, "SELECT id FROM sport_events WHERE league_id=? AND gone=0 AND day>=? AND (?3='' OR day<=?3) AND NOT EXISTS (SELECT 1 FROM sport_files f WHERE f.event_id=sport_events.id)", l.ID, from, upTo)
		if err != nil {
			return err
		}
		defer rows.Close()
		var gone []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			if !seen[id] {
				gone = append(gone, id)
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, id := range gone {
			if _, err := tx.ExecContext(ctx, "UPDATE sport_events SET gone=1,status='skipped' WHERE id=?", id); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// sportRow is an event as its league is sorted.
type sportRow struct {
	sports.Event
	program, status, note    string
	ends, next               int64
	off, always, had, linked bool
	byHand, counted          int
}

func (s *Service) sortAll(ctx context.Context) error {
	list, err := s.leagues(ctx, "")
	for _, l := range list {
		err = errors.Join(err, s.sortLeague(ctx, l.ID))
	}
	return err
}

var bigEvents = regexp.MustCompile(` big events$`)

// sortLeague puts every event of a league in its program, and decides which of them are wanted.
func (s *Service) sortLeague(ctx context.Context, id string) error {
	s.sorting.Lock()
	defer s.sorting.Unlock()
	l, err := s.league(ctx, id)
	if err != nil {
		return err
	}
	set, err := s.SportSettings(ctx)
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,season,round,day,starts,home,away,program_id,status,note,ends,next_at,off,always,had,by_hand,counted,EXISTS(SELECT 1 FROM sport_files f WHERE f.event_id=sport_events.id)
		FROM sport_events WHERE league_id=? AND gone=0 ORDER BY day DESC,starts DESC,id`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	var list []*sportRow
	var plain []sports.Event
	pairs, old := 0, longAgo(s.Now().UTC())
	for rows.Next() {
		e := &sportRow{}
		if err := rows.Scan(&e.ID, &e.Name, &e.Season, &e.Round, &e.Day, &e.Starts, &e.Home, &e.Away, &e.program, &e.status, &e.note, &e.ends, &e.next, &e.off, &e.always, &e.had, &e.byHand, &e.counted, &e.linked); err != nil {
			return err
		}
		if e.Home != "" && e.Away != "" {
			pairs++
		}
		list, plain = append(list, e), append(plain, e.Event)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	rule := l.rules()
	var names []string
	medals := map[string]bool{}
	if l.Olympic {
		for _, e := range plain {
			names = append(names, titled2(sports.OlympicWho(e.Name, l.Name))+map[bool]string{true: " events", false: "'s events"}[sports.OlympicWho(e.Name, l.Name) == "mixed"])
		}
		byYear := map[string][]sports.Event{}
		for _, e := range slices.Backward(plain) {
			byYear[e.Day[:4]] = append(byYear[e.Day[:4]], e)
		}
		for _, some := range byYear {
			for id := range sports.Medals(some, l.Name) {
				medals[id] = true
			}
		}
	} else {
		names = l.sorted(list, plain, rule, old)
	}
	own := slices.DeleteFunc(slices.Clone(l.Programs), func(p *Program) bool { return !p.Own || p.re == nil })
	for n, e := range plain { // a person's own come first, and the longer name among them
		best := ""
		for _, p := range own {
			if p.re.MatchString(e.Name) && len(p.Name) > len(best) {
				best = p.Name
			}
		}
		if best != "" {
			names[n] = best
		}
	}
	groups := map[string][]sports.Event{}
	var order []string
	for n, name := range names {
		if groups[name] == nil {
			order = append(order, name)
		}
		groups[name] = append(groups[name], plain[n])
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := map[string]*Program{}
	for _, p := range l.Programs {
		at[p.Name] = p
	}
	teams := pairs*2 > len(list)
	for _, name := range order {
		p, some := at[name], groups[name]
		if p != nil && p.Own {
			continue
		}
		usual := l.usual(name, rule, teams)
		if p == nil {
			show := sports.Shows(some, l.Sport)
			p = &Program{ID: rand.Text(), League: id, Name: name, Action: usual, Weekly: l.Sport == "Combat" && show, Appears: map[bool]string{true: "show", false: "movie"}[show], Score: l.start}
			p.Heading = sports.Group(name, rule, p.Weekly)
			if l.Name == "WWE" { // sorted by hand, also where only a few are listed
				p.Weekly = p.Heading == "Shows"
				p.Appears = map[bool]string{true: "show", false: "movie"}[p.Weekly && name != "Saturday Night's Main Event"]
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO sport_programs(id,league_id,name,heading,weekly,action,appears,start,score) VALUES(?,?,?,?,?,?,?,?,?)", p.ID, id, name, p.Heading, p.Weekly, usual, p.Appears, l.start, l.start); err != nil {
				return err
			}
			at[name] = p
		} else if !p.chosen && p.Action != usual {
			p.Action = usual
			if _, err := tx.ExecContext(ctx, "UPDATE sport_programs SET action=? WHERE id=?", usual, p.ID); err != nil {
				return err
			}
		}
	}
	for _, p := range l.Programs { // ones without events, that nobody touched
		if groups[p.Name] == nil && !p.Own && !p.chosen && !p.Always && len(list) > 0 {
			if _, err := tx.ExecContext(ctx, "DELETE FROM sport_programs WHERE id=? AND NOT EXISTS (SELECT 1 FROM sport_scores WHERE program_id=?1)", p.ID); err != nil {
				return err
			}
		}
	}
	now := s.Now()
	lost := l.Lost
	if lost < 0 {
		lost = set.Lost
	}
	since := now.AddDate(0, 0, -lost).Format(day)
	for n, e := range list {
		p := at[names[n]]
		status, note, next, counted := e.status, e.note, e.next, e.counted
		wanted := e.byHand > 0 || e.byHand == 0 && l.wants(p, &e.Event) && (!l.Medals || medals[e.ID])
		always := p.Always || e.always
		over := e.ends <= now.Unix()
		switch {
		case e.linked:
			if status != "working" {
				status = "available"
			}
		case e.off && e.byHand <= 0:
			status, note, next = "skipped", "Postponed or cancelled.", 0
		case !wanted || over && !always && !e.had && e.byHand == 0 && e.Day < l.Begin, over && status == "skipped" && !e.always && !e.had && e.byHand == 0 && e.Day < old:
			if status = "skipped"; e.byHand == 0 {
				note = ""
			}
			next = 0
		case !over:
			status, note, next = "waiting", "", e.ends
		case !always && e.byHand != asked && e.Day < since:
			if status != "stopped" {
				note = fmt.Sprintf("No longer looking: %s have passed.", plural(lost, "day"))
			}
			status, next = "stopped", 0
		case status != "wanted" && status != "working":
			status, note, next = "wanted", "", now.Unix()
		}
		if e.status == "skipped" && over && counted == 0 && status != "skipped" { // it was over before anyone wanted it
			counted = 2
		}
		if e.status == status && e.note == note && e.next == next && e.counted == counted && e.program == p.ID {
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE sport_events SET program_id=?,status=?,note=?,next_at=?,counted=? WHERE id=?", p.ID, status, note, next, counted, e.ID); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(SportTopic)
	return nil
}

// sorted finds each event's program. Old ones never change what recent ones are sorted into: they go into the
// same programs where they fit, and keep the one they have, as their files are filed under it.
func (l *Following) sorted(list []*sportRow, plain []sports.Event, rule sports.League, old string) []string {
	if sports.ByHand(rule) || !l.collected() {
		return sports.Programs(plain, rule)
	}
	n := slices.IndexFunc(plain, func(e sports.Event) bool { return e.Day < old }) // the latest come first
	if n < 1 {
		return sports.Programs(plain, rule)
	}
	names := sports.Programs(plain[:n], rule)
	there := map[string]bool{}
	for _, x := range names {
		there[x] = true
	}
	had := map[string]string{}
	for _, p := range l.Programs {
		if !p.Own {
			had[p.ID] = p.Name
		}
	}
	for x, name := range sports.Programs(plain, rule)[n:] {
		if keep := had[list[n+x].program]; keep != "" {
			name = keep
		} else if !there[name] {
			name = sports.Loose(plain[n+x])
		}
		names = append(names, name)
	}
	return names
}

// usual is what happens with a program as long as nobody chose, going by how the league is followed.
func (l *Following) usual(name string, rule sports.League, teams bool) string {
	if l.Olympic {
		switch {
		case strings.HasPrefix(name, "Mixed"):
			return map[bool]string{true: sports.Grab, false: sports.Optional}[l.Mixed]
		case l.Who == "men" && strings.HasPrefix(name, "Women"), l.Who == "women" && strings.HasPrefix(name, "Men"):
			return sports.Optional
		}
		return sports.Grab
	}
	a := sports.Default(name, rule, teams)
	if l.OnlyTeams {
		if a == sports.Grab || name == sports.Matchups { // a fighter's own fights are the point of following one
			return sports.Teams
		}
		return a
	}
	if a == sports.Teams && l.Every {
		return sports.Grab
	}
	if a == sports.Grab && !l.Playoffs && teams && (name == sports.Playoffs || name == sports.Finals) {
		return sports.Teams
	}
	return a
}

func (l *Following) wants(p *Program, e *sports.Event) bool {
	switch p.Action {
	case sports.Grab:
		return true
	case sports.Teams:
		return l.ours(e) != ""
	}
	return false
}

// ours is the followed team or fighter that an event is about, the home team first.
func (l *Following) ours(e *sports.Event) string {
	for _, side := range []string{e.Home, e.Away} {
		for _, t := range l.Teams {
			if t.Kind == "team" && side == t.Name {
				return t.Name
			}
		}
	}
	for _, t := range l.Teams {
		if t.Kind == "fighter" && sports.Names(e.Name, t.Name) || t.Kind == "team" && e.Home == "" && sports.Names(e.Name, t.Name) {
			return t.Name
		}
	}
	return ""
}

// settleScores counts what wasn't found within three days. Days on which nothing could be searched don't count.
func (s *Service) settleScores(ctx context.Context) error {
	now := s.Now().Unix()
	window := int64(sports.Window / time.Second)
	rows, err := s.db.QueryContext(ctx, `SELECT e.id,e.searched_at>=e.ends+?1-86400 AND p.action IN ('grab','teams') FROM sport_events e JOIN sport_programs p ON p.id=e.program_id
		WHERE e.counted=0 AND e.gone=0 AND e.status IN ('wanted','stopped','available') AND e.ends+?1<?2 ORDER BY e.ends`, window, now)
	if err != nil {
		return err
	}
	defer rows.Close()
	type due struct {
		id     string
		missed bool
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.missed); err != nil {
			return err
		}
		list = append(list, d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, d := range list {
		if err := s.score(ctx, s.db, d.id, false, d.missed); err != nil {
			return err
		}
	}
	return nil
}

// score moves a program's score once for an event.
func (s *Service) score(ctx context.Context, x execer, event string, found, counts bool) error {
	state := map[bool]int{true: 1, false: -1}[found]
	if !counts {
		state = 2
	}
	r, err := x.ExecContext(ctx, "UPDATE sport_events SET counted=? WHERE id=? AND counted=0", state, event)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 || !counts {
		return nil
	}
	var program, name, on string
	var score int
	err = x.QueryRowContext(ctx, "SELECT p.id,p.score,e.name,e.day FROM sport_events e JOIN sport_programs p ON p.id=e.program_id WHERE e.id=?", event).Scan(&program, &score, &name, &on)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	score = sports.Move(score, found)
	if _, err := x.ExecContext(ctx, "UPDATE sport_programs SET score=? WHERE id=?", score, program); err != nil {
		return err
	}
	_, err = x.ExecContext(ctx, "INSERT INTO sport_scores(program_id,event_id,name,day,found,score,at) VALUES(?,?,?,?,?,?,?)", program, event, name, on, found, score, s.Now().Unix())
	return err
}
