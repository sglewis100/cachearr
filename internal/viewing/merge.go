package viewing

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"cachearr/internal/adapter"
)

const (
	hour      = int64(3600)
	apart     = 4 * hour       // finished on two servers within this is one viewing
	pause     = 90 * 24 * hour // how long someone can take a break and go on with the same viewing
	tooLittle = int64(60)      // seconds that don't count as watching
)

// merge turns what one server says about one person into viewings, together with what the others said.
type merge struct {
	ctx    context.Context
	tx     *sql.Tx
	link   link
	server string
	now    int64
	found  int              // new viewings
	events map[string]event // by what
	err    error
}

// event is the sports event that something was found to be.
type event struct{ id, sport string }

func (m *merge) do(q string, args ...any) {
	if m.err == nil {
		_, m.err = m.tx.ExecContext(m.ctx, q, args...)
	}
}

// ask reads one row and says whether there is one.
func (m *merge) ask(into []any, q string, args ...any) bool {
	if m.err != nil {
		return false
	}
	err := m.tx.QueryRowContext(m.ctx, q, args...).Scan(into...)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	m.err = err
	return err == nil
}

// step is something that happened, whichever way a server told it.
type step struct {
	what             adapter.Watched
	at               int64
	start, position  int64
	seconds          int64 // -1 if the server doesn't say
	finished, byHand bool
	device           string
}

func (m *merge) take(v *adapter.Viewings) {
	l := m.link
	first := l.next == ""
	news := map[string][]adapter.Play{} // plays that only say when
	finished := map[string]bool{}
	for _, p := range v.Plays {
		at := int64(0)
		if m.ask([]any{&at}, "SELECT at FROM viewer_plays WHERE user_id=? AND service_id=? AND account=? AND play=?", l.user, l.service, l.account, p.Key) && (!p.Open || p.At <= at) {
			continue
		}
		m.do("INSERT INTO viewer_plays VALUES(?,?,?,?,?) ON CONFLICT DO UPDATE SET at=excluded.at", l.user, l.service, l.account, p.Key, p.At)
		if p.Open {
			news[p.Item] = append(news[p.Item], p)
			continue
		}
		finished[p.Item] = finished[p.Item] || p.Finished
		m.add(step{what: p.What, at: p.At, start: p.Start, position: p.Position, seconds: p.Seconds, finished: p.Finished, device: p.Device})
	}
	marks := slices.Clone(v.Marks)
	slices.SortStableFunc(marks, func(a, b adapter.Mark) int { return cmp.Compare(a.At, b.At) })
	for _, k := range marks {
		var was bool
		var before int64
		m.ask([]any{&was, &before}, "SELECT watched,position FROM viewer_marks WHERE user_id=? AND service_id=? AND account=? AND item=?", l.user, l.service, l.account, k.Item)
		m.mark(k, was, before, news[k.Item], finished[k.Item], first, v.Since)
		m.do("INSERT INTO viewer_marks VALUES(?,?,?,?,?,?) ON CONFLICT DO UPDATE SET watched=excluded.watched,position=excluded.position", l.user, l.service, l.account, k.Item, k.Watched, k.Position)
	}
	if v.All {
		m.forget(v.Marks)
	}
}

// mark works out what happened to an item since it was last read, from what changed about it and from when
// it was played.
func (m *merge) mark(k adapter.Mark, was bool, before int64, plays []adapter.Play, done, first bool, since int64) {
	n := len(plays)
	end := step{what: k.What, position: k.What.Length, seconds: -1, finished: true}
	part := step{what: k.What, position: k.Position, seconds: -1}
	part.at = cmp.Or(k.At, m.now)
	if n > 0 {
		part.at = plays[n-1].At
	}
	moved := k.Position > 0 && (n > 0 || k.Position != before)
	switch {
	case k.Watched && !was && done: // the play itself was counted
	case k.Watched && !was && n > 0:
		p := plays[n-1]
		if k.Position > 0 && n > 1 { // finished, and then started again
			p = plays[n-2]
		} else {
			moved = false
		}
		end.at = p.At
		m.add(end)
	case k.Watched && !was:
		moved = moved && !first
		end.at, end.byHand = k.At, true
		if k.At > 0 && k.At < since {
			end.byHand = false // from before the server's log, so it's taken for watched
		} else if !first && k.At < m.link.synced {
			end.at = m.now // the date is that of an earlier play
		}
		m.add(end)
	case k.Watched && k.Position == 0 && n > 0:
		// Watched again to the end, or only looked into: the server forgets how far either way.
		long := int64(0)
		for _, p := range plays {
			if p.From > 0 {
				long += p.At - p.From
			}
		}
		if long >= max(tooLittle, k.What.Length/10) {
			end.at = plays[n-1].At
			m.add(end)
		}
	}
	if moved {
		m.add(part)
	}
}

// forget drops marks of items that are no longer watched, so they count again the next time.
func (m *merge) forget(marks []adapter.Mark) {
	if m.err != nil {
		return
	}
	on := map[string]bool{}
	for _, k := range marks {
		on[k.Item] = on[k.Item] || k.Watched
	}
	l := m.link
	rows, err := m.tx.QueryContext(m.ctx, "SELECT item FROM viewer_marks WHERE user_id=? AND service_id=? AND account=? AND watched=1", l.user, l.service, l.account)
	if err != nil {
		m.err = err
		return
	}
	var gone []string
	for rows.Next() {
		var item string
		if m.err = rows.Scan(&item); m.err != nil {
			break
		}
		if !on[item] {
			gone = append(gone, item)
		}
	}
	m.err = errors.Join(m.err, rows.Err(), rows.Close())
	for _, item := range gone {
		m.do("DELETE FROM viewer_marks WHERE user_id=? AND service_id=? AND account=? AND item=?", l.user, l.service, l.account, item)
	}
}

// known fills in what the library knows about a title, and names it the same way for every server.
func (m *merge) known(w *adapter.Watched) string {
	table := "movies"
	if w.Episode {
		table = "shows"
	}
	var tmdb, year, runtime int
	var title string
	into := []any{&tmdb, &title, &year, &runtime}
	q := "SELECT tmdb_id,title,year,COALESCE(json_extract(data,'$.runtime'),0) FROM " + table + " WHERE "
	ok := w.TMDB > 0 && m.ask(into, q+"tmdb_id=?", w.TMDB)
	if w.TMDB == 0 {
		ok = w.IMDB != "" && m.ask(into, q+"json_extract(data,'$.imdbId')=?", w.IMDB) ||
			w.Episode && w.TVDB > 0 && m.ask(into, q+"json_extract(data,'$.tvdbId')=?", w.TVDB) ||
			w.Year > 0 && m.ask(into, q+"title=? COLLATE NOCASE AND year=?", w.Title, w.Year)
	}
	if ok {
		w.TMDB, w.Title, w.Year = tmdb, title, year
		if w.Length == 0 && !w.Episode {
			w.Length = int64(runtime) * 60
		}
	}
	if !ok {
		if what := m.event(w); what != "" {
			return what
		}
	}
	what := fmt.Sprintf("%s %d", table, w.TMDB)
	if w.TMDB == 0 {
		what = fmt.Sprintf("%s %s %d", table, strings.ToLower(w.Title), w.Year)
	}
	if w.Episode {
		what += fmt.Sprintf(" %dx%d", w.Season, w.Number)
	}
	return what
}

// plain is a title as it's compared: servers that go by file names leave out some signs.
func plain(title string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// event finds the sports event something is, by its title in media servers. It's known for good once someone watched it.
func (m *merge) event(w *adapter.Watched) string {
	if m.err != nil {
		return ""
	}
	q, args := "season=0 AND ABS(year-?)<=1", []any{w.Year}
	if w.Episode {
		q, args = "season=? AND number=?", []any{w.Season, w.Number}
	} else if w.Year == 0 {
		q, args = "season=0", nil
	}
	rows, err := m.tx.QueryContext(m.ctx, "SELECT e.id,l.sport,f.shown,f.year,e.name FROM sport_files f JOIN sport_events e ON e.id=f.event_id JOIN sport_leagues l ON l.id=e.league_id WHERE f."+strings.Replace(q, "(year", "(f.year", 1)+
		" UNION ALL SELECT event_id,sport,title,year,episode FROM viewings WHERE kind='sport' AND "+q, append(slices.Clone(args), args...)...)
	if err != nil {
		m.err = err
		return ""
	}
	defer rows.Close()
	what := ""
	for rows.Next() {
		var x event
		var title, name string
		var year int
		if m.err = rows.Scan(&x.id, &x.sport, &title, &year, &name); m.err != nil {
			return ""
		}
		if what == "" && plain(title) == plain(w.Title) {
			what = "sport " + x.id + " " + plain(title)
			w.TMDB, w.Title, w.Year = 0, title, year
			if w.Episode {
				w.Name = name
			}
			if m.events == nil {
				m.events = map[string]event{}
			}
			m.events[what] = x
		}
	}
	m.err = rows.Err()
	return what
}

type row struct {
	id, service               string
	at, position, length      int64
	byHand, removed, finished bool
}

func (m *merge) row(where string, args ...any) *row {
	r := &row{}
	if m.ask([]any{&r.id, &r.service, &r.at, &r.position, &r.length, &r.byHand, &r.removed, &r.finished}, "SELECT id,service_id,at,position,length,by_hand,removed,finished FROM viewings WHERE user_id=? AND what=? AND "+where, args...) {
		return r
	}
	return nil
}

func (m *merge) time(id string, at, seconds int64) {
	if seconds > 0 && at > 0 {
		m.do("INSERT INTO viewing_time VALUES(?,?,?)", id, at, seconds)
	}
}

func (m *merge) add(s step) {
	w := &s.what
	if m.err != nil || w.Title == "" || w.Episode && w.Number == 0 {
		return
	}
	what, user := m.known(w), m.link.user
	if s.finished && s.byHand && m.row("finished=1 LIMIT 1", user, what) != nil {
		return // it already counts as watched
	}
	// The same title, finished on another server moments apart or on the same one within half its length.
	near := cmp.Or(w.Length/2, hour/2)
	same := m.row("finished=1 AND at>0 AND ABS(at-?)<CASE WHEN service_id=? THEN ? ELSE ? END ORDER BY ABS(at-?) LIMIT 1", user, what, s.at, m.link.service, near, apart, s.at)
	open := m.row("finished=0 AND at>? AND at<=? ORDER BY at DESC LIMIT 1", user, what, s.at-pause, s.at+hour)
	far := int64(0) // how much of it was already counted
	if open != nil {
		far = open.position
	}
	if s.finished {
		if same != nil {
			if same.byHand && !s.byHand {
				m.do("UPDATE viewings SET by_hand=0,at=?,service_id=?,server=?,device=?,measured=? WHERE id=?", s.at, m.link.service, m.server, s.device, s.seconds >= 0, same.id)
				m.time(same.id, s.at, s.count(same.position))
			} else if s.seconds > 0 && same.service == m.link.service {
				m.time(same.id, s.at, s.seconds)
			}
			return
		}
		if open != nil && !open.removed {
			m.do("UPDATE viewings SET finished=1,by_hand=?,at=?,length=MAX(length,?),service_id=?,server=?,device=?,measured=? WHERE id=?", s.byHand, s.at, w.Length, m.link.service, m.server, s.device, s.seconds >= 0, open.id)
			if !s.byHand {
				m.time(open.id, s.at, s.count(far))
				m.do("UPDATE viewings SET position=length WHERE id=?", open.id)
			}
			m.found++
			return
		}
		id := m.insert(what, s)
		if !s.byHand {
			m.time(id, s.at, s.count(far))
			m.do("UPDATE viewings SET position=length WHERE id=?", id)
		}
		return
	}
	if max(s.seconds, s.position-s.start) < tooLittle {
		return
	}
	if same != nil && s.position > w.Length/2 { // the credits of what's finished already
		if s.seconds > 0 && same.service == m.link.service {
			m.time(same.id, s.at, s.seconds)
		}
		return
	}
	if open == nil {
		if m.row("finished=1 AND at>? AND at<? LIMIT 1", user, what, s.at, s.at+pause) != nil && s.seconds < 0 {
			return // it was finished somewhere else since
		}
		id := m.insert(what, s)
		m.time(id, s.at, s.count(s.start))
		return
	}
	if !open.removed {
		m.time(open.id, s.at, s.count(far))
	}
	m.do("UPDATE viewings SET position=MAX(position,?),at=MAX(at,?),length=MAX(length,?),service_id=?,server=?,device=?,measured=? WHERE id=?", s.position, s.at, w.Length, m.link.service, m.server, s.device, s.seconds >= 0, open.id)
}

// count is how much viewing time a step adds, if this much was already counted.
func (s *step) count(far int64) int64 {
	if s.seconds >= 0 {
		return s.seconds
	}
	if s.finished {
		return max(0, s.what.Length-far)
	}
	return max(0, s.position-far)
}

func (m *merge) insert(what string, s step) string {
	id, w, kind := rand.Text(), s.what, "movie"
	if w.Episode {
		kind = "episode"
	}
	x, ok := m.events[what]
	if ok {
		kind = "sport"
	}
	m.do(`INSERT INTO viewings(id,user_id,what,kind,tmdb_id,title,year,season,number,episode,length,service_id,server,device,at,position,finished,by_hand,measured,sport,event_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, m.link.user, what, kind, w.TMDB, w.Title, w.Year, w.Season, w.Number, w.Name, w.Length, m.link.service, m.server, s.device, s.at, s.position, s.finished, s.byHand, s.seconds >= 0, x.sport, x.id)
	m.found++
	return id
}
