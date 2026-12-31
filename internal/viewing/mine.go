package viewing

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/auth"
	"cachearr/internal/integrations"
)

func number(s string) (at [2]int, ok bool) {
	a, b, ok := strings.Cut(s, ".")
	if !ok {
		return at, false
	}
	x, err1 := strconv.Atoi(a)
	y, err2 := strconv.Atoi(b)
	return [2]int{x, y}, err1 == nil && err2 == nil && y > 0
}

// Place is one media server, as someone's Tracking page shows it.
type Place struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Accounts []string `json:"accounts"` // theirs
	Limited  bool     `json:"limited"`  // it only tells what they finished
	SyncedAt int64    `json:"syncedAt"`
	Trouble  string   `json:"trouble"`
}

type Options struct {
	On    bool `json:"on"`
	Marks bool `json:"marks"` // on posters and episodes
}

// Mine is everything on someone's Tracking page.
type Mine struct {
	Options
	Servers  []Place    `json:"servers"`
	Trackers []*Tracker `json:"trackers"`
	Offers   []Offer    `json:"offers"`
}

func (s *Service) options(ctx context.Context, user string) (o Options, _ error) {
	return o, s.db.QueryRowContext(ctx, "SELECT tracking,watched_marks FROM users WHERE id=?", user).Scan(&o.On, &o.Marks)
}

func (s *Service) Mine(ctx context.Context, u *auth.User) (*Mine, error) {
	o, err := s.options(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	m := &Mine{Options: o, Servers: []Place{}}
	servers, err := s.servers(ctx)
	if err != nil {
		return nil, err
	}
	for _, x := range servers {
		m.Servers = append(m.Servers, Place{ID: x.ID, Name: x.Name, Type: x.Type, Accounts: []string{}})
	}
	rows, err := s.db.QueryContext(ctx, "SELECT service_id,account,name,detail,synced_at,trouble FROM viewers WHERE user_id=? ORDER BY rowid", u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, account, name, detail, trouble string
		var at int64
		if err := rows.Scan(&id, &account, &name, &detail, &at, &trouble); err != nil {
			return nil, err
		}
		for i := range m.Servers {
			p := &m.Servers[i]
			if p.ID != id {
				continue
			}
			if detail != "" && p.Type == "silo" {
				name = detail + ", " + name + " profile"
			}
			p.Accounts, p.SyncedAt, p.Trouble = append(p.Accounts, name), max(p.SyncedAt, at), cmp.Or(p.Trouble, trouble)
			p.Limited = p.Limited || p.Type == "plex" && account != "1"
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if m.Trackers, err = s.connected(ctx, u.ID); err != nil {
		return nil, err
	}
	for _, t := range m.Trackers {
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(s.state='waiting'),0),COALESCE(SUM(s.state='unknown'),0) FROM tracker_sends s JOIN viewings v ON v.id=s.viewing_id WHERE s.user_id=? AND s.type=? AND v.removed=0`, u.ID, t.Type).Scan(&t.Waiting, &t.Unknown); err != nil {
			return nil, err
		}
		if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(v.at>0),0),COALESCE(SUM(v.at=0),0) "+older+" AND v.at<?3", u.ID, t.Type, t.Since).Scan(&t.Older, &t.Undated); err != nil {
			return nil, err
		}
		if t.Waiting > 0 && !t.broken {
			if t.NextAt, err = s.next(ctx, t); err != nil {
				return nil, err
			}
			t.Resting = t.tries == 0 && t.next > s.Now().Unix()
		}
	}
	m.Offers, err = s.offers(ctx, u)
	return m, err
}

func (s *Service) SaveOptions(ctx context.Context, u *auth.User, o Options) error {
	was, err := s.options(ctx, u.ID)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE users SET tracking=?,watched_marks=? WHERE id=?", o.On, o.Marks, u.ID); err != nil {
		return err
	}
	s.hub.Publish(Topic)
	if o.On && !was.On {
		return s.soon(ctx)
	}
	return nil
}

// Forget removes someone's whole history. Their trackers keep what they got.
func (s *Service) Forget(ctx context.Context, u *auth.User) error {
	o, err := s.options(ctx, u.ID)
	if err != nil {
		return err
	}
	if o.On {
		return &Failure{"Turn the history off first. Otherwise Cachearr would read it from the media servers again."}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{"DELETE FROM viewings WHERE user_id=?", "DELETE FROM viewer_plays WHERE user_id=?", "DELETE FROM viewer_marks WHERE user_id=?", "UPDATE viewers SET next='',synced_at=0,full_at=0 WHERE user_id=?"} {
		if _, err := tx.ExecContext(ctx, q, u.ID); err != nil {
			return err
		}
	}
	s.hub.Publish(Topic)
	return tx.Commit()
}

// Entry is one time someone watched something.
type Entry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // movie, episode or sport
	Sport    string `json:"sport"`
	Title    string `json:"title"`
	Year     int    `json:"year"`
	Season   int    `json:"season"`
	Number   int    `json:"number"`
	Episode  string `json:"episode"`
	Server   string `json:"server"`
	Device   string `json:"device"`
	At       int64  `json:"at"`
	Finished bool   `json:"finished"`
	ByHand   bool   `json:"byHand"`
	Measured bool   `json:"measured"` // seconds were really watched, not worked out
	Seconds  int64  `json:"seconds"`
	Length   int64  `json:"length"`
	Position int64  `json:"position"`
	Again    bool   `json:"again"`   // they had finished it before
	Library  string `json:"library"` // where Cachearr has it, as in "movies/ID" or "sports/ID"
	Sends    []Sent `json:"sends"`
}

// Sent is what became of an entry at one tracker.
type Sent struct {
	Name    string `json:"name"`
	State   string `json:"state"` // waiting, sent or unknown
	At      int64  `json:"at"`
	Text    string `json:"text"`
	Trouble string `json:"trouble,omitempty"`
}

type Before struct {
	At     int64  `json:"at"`
	Server string `json:"server"`
	ByHand bool   `json:"byHand"`
}

// Filter chooses entries. From and To are times, and To isn't included.
type Filter struct {
	Words, Kind, Show, Server, Sport string
	From, To                         int64
	Skip                             int
}

// History is part of what someone watched, the newest first.
type History struct {
	On       bool     `json:"on"`
	Items    []*Entry `json:"items"`
	More     bool     `json:"more"`
	Movies   int      `json:"movies"`   // finished
	Episodes int      `json:"episodes"` // finished
	Events   int      `json:"events"`   // of sports, finished
	Seconds  int64    `json:"seconds"`
	Shows    []string `json:"shows"`   // to choose from
	Servers  []string `json:"servers"` // to choose from
	Sports   []string `json:"sports"`  // to choose from
}

const page = 100

func (f Filter) where(user string) (string, []any) {
	q, args := "v.user_id=? AND v.removed=0", []any{user}
	and := func(s string, a ...any) { q += " AND " + s; args = append(args, a...) }
	for _, w := range strings.Fields(f.Words) {
		and(`(v.title LIKE ? ESCAPE '\' OR v.episode LIKE ? ESCAPE '\')`, like(w), like(w))
	}
	if f.Kind != "" {
		and("v.kind=?", f.Kind)
	}
	if f.Show != "" {
		and("v.kind='episode' AND v.title=?", f.Show)
	}
	if f.Sport != "" {
		and("v.kind='sport' AND v.sport=?", f.Sport)
	}
	if f.Server != "" {
		and("v.server=?", f.Server)
	}
	if f.From > 0 || f.To > 0 {
		to := f.To
		if to == 0 {
			to = 1 << 60
		}
		and("(v.at>=? AND v.at<? OR EXISTS (SELECT 1 FROM viewing_time t WHERE t.viewing_id=v.id AND t.at>=? AND t.at<?))", f.From, to, f.From, to)
	}
	return q, args
}

func like(w string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(w) + "%"
}

func (s *Service) names(ctx context.Context, user, q string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var x string
		if err := rows.Scan(&x); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (s *Service) entries(ctx context.Context, where string, args ...any) ([]*Entry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT v.id,v.kind,v.sport,v.title,v.year,v.season,v.number,v.episode,v.server,v.device,v.at,v.finished,v.by_hand,v.measured,v.length,v.position,
		(SELECT COALESCE(SUM(seconds),0) FROM viewing_time t WHERE t.viewing_id=v.id),
		v.finished=1 AND EXISTS (SELECT 1 FROM viewings b WHERE b.user_id=v.user_id AND b.what=v.what AND b.finished=1 AND b.removed=0 AND b.at<v.at),
		COALESCE(CASE v.kind WHEN 'movie' THEN (SELECT 'movies/'||id FROM movies WHERE tmdb_id=v.tmdb_id AND v.tmdb_id>0) WHEN 'sport' THEN (SELECT 'sports/'||id FROM sport_events WHERE id=v.event_id) ELSE (SELECT 'shows/'||id FROM shows WHERE tmdb_id=v.tmdb_id AND v.tmdb_id>0) END,'')
		FROM viewings v WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Entry{}
	for rows.Next() {
		e := &Entry{Sends: []Sent{}}
		if err := rows.Scan(&e.ID, &e.Kind, &e.Sport, &e.Title, &e.Year, &e.Season, &e.Number, &e.Episode, &e.Server, &e.Device, &e.At, &e.Finished, &e.ByHand, &e.Measured, &e.Length, &e.Position, &e.Seconds, &e.Again, &e.Library); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) sends(ctx context.Context, user string, list []*Entry) error {
	all, err := s.connected(ctx, user)
	if err != nil || len(all) == 0 {
		return err
	}
	at, marks, args := map[string]*Entry{}, []string{}, []any{user}
	for _, e := range list {
		at[e.ID], marks, args = e, append(marks, "?"), append(args, e.ID)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT viewing_id,type,state,at,text FROM tracker_sends WHERE user_id=? AND viewing_id IN ("+strings.Join(marks, ",")+") ORDER BY type", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, typ string
		var x Sent
		if err := rows.Scan(&id, &typ, &x.State, &x.At, &x.Text); err != nil {
			return err
		}
		for _, t := range all {
			if t.Type == typ {
				x.Name = t.Name
				if x.State == "waiting" {
					x.Trouble = t.Trouble
				}
				at[id].Sends = append(at[id].Sends, x)
			}
		}
	}
	return rows.Err()
}

func (s *Service) History(ctx context.Context, u *auth.User, f Filter) (*History, error) {
	o, err := s.options(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	h := &History{On: o.On}
	where, args := f.where(u.ID)
	if h.Items, err = s.entries(ctx, where+" ORDER BY v.at DESC,v.title,v.season DESC,v.number DESC LIMIT ? OFFSET ?", append(args, page+1, f.Skip)...); err != nil {
		return nil, err
	}
	if h.More = len(h.Items) > page; h.More {
		h.Items = h.Items[:page]
	}
	if err := s.sends(ctx, u.ID, h.Items); err != nil {
		return nil, err
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(v.kind='movie' AND v.finished),0),COALESCE(SUM(v.kind='episode' AND v.finished),0),COALESCE(SUM(v.kind='sport' AND v.finished),0) FROM viewings v WHERE "+where, args...).Scan(&h.Movies, &h.Episodes, &h.Events); err != nil {
		return nil, err
	}
	span, more := "", []any{}
	if f.From > 0 {
		span, more = span+" AND x.at>=?", append(more, f.From)
	}
	if f.To > 0 {
		span, more = span+" AND x.at<?", append(more, f.To)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(x.seconds),0) FROM viewing_time x JOIN viewings v ON v.id=x.viewing_id WHERE "+where+span, append(args, more...)...).Scan(&h.Seconds); err != nil {
		return nil, err
	}
	if h.Shows, err = s.names(ctx, u.ID, "SELECT DISTINCT title FROM viewings WHERE user_id=? AND removed=0 AND kind='episode' ORDER BY title COLLATE NOCASE"); err != nil {
		return nil, err
	}
	if h.Sports, err = s.names(ctx, u.ID, "SELECT DISTINCT sport FROM viewings WHERE user_id=? AND removed=0 AND kind='sport' AND sport<>'' ORDER BY sport"); err != nil {
		return nil, err
	}
	h.Servers, err = s.names(ctx, u.ID, "SELECT DISTINCT server FROM viewings WHERE user_id=? AND removed=0 ORDER BY server COLLATE NOCASE")
	return h, err
}

// Remove takes an entry out of someone's history. It isn't read again, and trackers keep it.
func (s *Service) Remove(ctx context.Context, u *auth.User, id string) error {
	r, err := s.db.ExecContext(ctx, "UPDATE viewings SET removed=1 WHERE id=? AND user_id=?", id, u.ID)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, integrations.ErrNotFound)
	}
	s.hub.Publish(Topic)
	return nil
}

// Before lists when someone finished the same thing earlier.
func (s *Service) Before(ctx context.Context, u *auth.User, id string) ([]Before, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT b.at,b.server,b.by_hand FROM viewings v JOIN viewings b ON b.user_id=v.user_id AND b.what=v.what AND b.finished=1 AND b.removed=0 AND b.at<v.at WHERE v.id=? AND v.user_id=? ORDER BY b.at DESC LIMIT 5", id, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Before{}
	for rows.Next() {
		var b Before
		if err := rows.Scan(&b.At, &b.Server, &b.ByHand); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// Bar is one day, week or month.
type Bar struct {
	From        string `json:"from"` // its first day
	To          string `json:"to"`   // its last day
	MovieTime   int64  `json:"movieTime"`
	EpisodeTime int64  `json:"episodeTime"`
	Movies      int    `json:"movies"`
	Episodes    int    `json:"episodes"`
	SportTime   int64  `json:"sportTime"`
	Sports      int    `json:"sports"`
}

type Count struct {
	Name string `json:"name"`
	N    int    `json:"count"`
}

// Chart is what Home shows about someone's viewing.
type Chart struct {
	On      bool     `json:"on"`
	Linked  bool     `json:"linked"` // an admin linked an account to them
	Span    string   `json:"span"`
	Bars    []Bar    `json:"bars"`
	Shows   []Count  `json:"shows"`
	Servers []Count  `json:"servers"`
	Places  []string `json:"places"` // the servers linked to them
}

func bars(span string, now time.Time) (out []Bar, edges []time.Time) {
	y, m, d := now.Date()
	at := func(m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, now.Location()) }
	switch span {
	case "weeks":
		for i := 4; i >= 0; i-- {
			edges = append(edges, at(m, d+1-7*i))
		}
	case "months":
		for i := 11; i >= -1; i-- {
			edges = append(edges, at(m-time.Month(i), 1))
		}
	default:
		for i := 6; i >= -1; i-- {
			edges = append(edges, at(m, d-i))
		}
	}
	for i := range len(edges) - 1 {
		out = append(out, Bar{From: edges[i].Format(time.DateOnly), To: edges[i+1].AddDate(0, 0, -1).Format(time.DateOnly)})
	}
	return out, edges
}

func (s *Service) Chart(ctx context.Context, u *auth.User, span string) (*Chart, error) {
	o, err := s.options(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if span != "weeks" && span != "months" {
		span = "days"
	}
	c := &Chart{On: o.On, Span: span, Shows: []Count{}, Servers: []Count{}}
	if c.Places, err = s.names(ctx, u.ID, "SELECT DISTINCT i.name FROM viewers v JOIN integrations i ON i.id=v.service_id WHERE v.user_id=? ORDER BY i.name"); err != nil {
		return nil, err
	}
	c.Linked = len(c.Places) > 0
	var edges []time.Time
	c.Bars, edges = bars(span, s.Now().Local())
	first, last := edges[0].Unix(), edges[len(edges)-1].Unix()
	into := func(at int64) *Bar {
		for i := range c.Bars {
			if at < edges[i+1].Unix() {
				return &c.Bars[i]
			}
		}
		return &c.Bars[len(c.Bars)-1]
	}
	read := func(q string, each func(kind string, at, n int64)) error {
		rows, err := s.db.QueryContext(ctx, q, u.ID, first, last)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var kind string
			var at, n int64
			if err := rows.Scan(&kind, &at, &n); err != nil {
				return err
			}
			each(kind, at, n)
		}
		return rows.Err()
	}
	err = errors.Join(read("SELECT v.kind,t.at,t.seconds FROM viewing_time t JOIN viewings v ON v.id=t.viewing_id WHERE v.user_id=? AND v.removed=0 AND t.at>=? AND t.at<?", func(kind string, at, n int64) {
		switch b := into(at); kind {
		case "movie":
			b.MovieTime += n
		case "sport":
			b.SportTime += n
		default:
			b.EpisodeTime += n
		}
	}), read("SELECT kind,at,1 FROM viewings WHERE user_id=? AND removed=0 AND finished=1 AND at>=? AND at<?", func(kind string, at, n int64) {
		switch b := into(at); kind {
		case "movie":
			b.Movies++
		case "sport":
			b.Sports++
		default:
			b.Episodes++
		}
	}))
	if err != nil {
		return nil, err
	}
	count := func(q string) (out []Count, _ error) {
		out = []Count{}
		rows, err := s.db.QueryContext(ctx, q, u.ID, first, last)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var x Count
			if err := rows.Scan(&x.Name, &x.N); err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		return out, rows.Err()
	}
	const some = " FROM viewings WHERE user_id=? AND removed=0 AND finished=1 AND at>=? AND at<?"
	if c.Shows, err = count("SELECT title,COUNT(*)" + some + " AND kind='episode' GROUP BY title ORDER BY 2 DESC,1 LIMIT 5"); err != nil {
		return nil, err
	}
	c.Servers, err = count("SELECT server,COUNT(*)" + some + " GROUP BY server ORDER BY 2 DESC,1")
	return c, err
}

// Seen lists what someone finished of what's in the library, for the marks on posters and episodes.
type Seen struct {
	Movies   []string            `json:"movies"`
	Shows    []string            `json:"shows"`    // with every episode in the library seen, apart from specials
	Episodes map[string][]string `json:"episodes"` // by show, as "1x2"
	Events   []string            `json:"events"`   // of sports
}

func (s *Service) Seen(ctx context.Context, u *auth.User) (*Seen, error) {
	out := &Seen{Movies: []string{}, Shows: []string{}, Episodes: map[string][]string{}, Events: []string{}}
	o, err := s.options(ctx, u.ID)
	if err != nil || !o.On || !o.Marks {
		return out, err
	}
	if out.Movies, err = s.names(ctx, u.ID, "SELECT DISTINCT m.id FROM viewings v JOIN movies m ON m.tmdb_id=v.tmdb_id WHERE v.user_id=? AND v.kind='movie' AND v.finished=1 AND v.removed=0"); err != nil {
		return nil, err
	}
	if out.Events, err = s.names(ctx, u.ID, "SELECT DISTINCT event_id FROM viewings WHERE user_id=? AND kind='sport' AND finished=1 AND removed=0"); err != nil {
		return nil, err
	}
	if out.Shows, err = s.names(ctx, u.ID, `WITH seen AS (SELECT DISTINCT tmdb_id,season,number FROM viewings WHERE user_id=? AND kind='episode' AND finished=1 AND removed=0 AND tmdb_id>0)
		SELECT h.id FROM shows h JOIN episodes e ON e.show_id=h.id AND e.season>0 AND e.link<>'' LEFT JOIN seen v ON v.tmdb_id=h.tmdb_id AND v.season=e.season AND v.number=e.number
		WHERE h.tmdb_id IN (SELECT tmdb_id FROM seen) GROUP BY h.id HAVING COUNT(*)=COUNT(v.tmdb_id)`); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT h.id,v.season,v.number FROM viewings v JOIN shows h ON h.tmdb_id=v.tmdb_id WHERE v.user_id=? AND v.kind='episode' AND v.finished=1 AND v.removed=0", u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var season, n int
		if err := rows.Scan(&id, &season, &n); err != nil {
			return nil, err
		}
		out.Episodes[id] = append(out.Episodes[id], fmt.Sprintf("%dx%d", season, n))
	}
	return out, rows.Err()
}
