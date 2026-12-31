package library

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

// Upgrades replace a file that works with a clearly better one that's cached. They stop once a file
// is good enough for its profile, never touch one a person chose, and never swap one that's playing.
const (
	jobUpgrades  = "library.upgrades"
	upgradesTurn = 2 // titles or seasons looked at in one go
	upgradeOnes  = 4 // episodes looked for one by one in a turn
)

// errPlaying is a pointer on purpose, so errors.Is finds it.
var errPlaying = &Stop{"It's being played right now, so nothing changed. Try again later."}

type watching struct {
	at   time.Time
	list []adapter.Playing
	on   []OnServer
	err  error
}

// still is a playback's position, and when it was first seen there.
type still struct {
	at    int64
	since time.Time
}

// stuck is how long something that isn't paused may stay at the same position before it no longer
// counts as playing. Players report where they are every few seconds.
const stuck = 10 * time.Minute

// dropStuck drops what stopped without the media server hearing of it, such as when a browser closed.
func (s *Service) dropStuck(on []OnServer) {
	now, seen := s.Now(), map[string]still{}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range on {
		if on[i].Trouble != "" { // its sessions are the same once it answers again
			for k, v := range s.stills {
				if strings.HasPrefix(k, on[i].id+"/") {
					seen[k] = v
				}
			}
		}
		on[i].list = slices.DeleteFunc(on[i].list, func(p adapter.Playing) bool {
			if p.Session == "" || p.Paused {
				return false
			}
			k := fmt.Sprintf("%s/%s/%s/%d/%d/%d", on[i].id, p.Session, p.Title, p.TMDB, p.Season, p.Number)
			x, ok := s.stills[k]
			if !ok || x.at != p.Position {
				x = still{p.Position, now}
			}
			seen[k] = x
			return now.Sub(x.since) >= stuck
		})
	}
	s.stills = seen
}

// OnServer is what one media server says is being played.
type OnServer struct {
	Server  string  `json:"server"`
	Trouble string  `json:"trouble,omitempty"` // why it couldn't tell
	Items   []Shown `json:"items"`
	id      string
	list    []adapter.Playing
}

// Shown is something being played. Movie or Show is its ID if it's in the library.
type Shown struct {
	Title   string `json:"title"`
	Episode bool   `json:"episode"`
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	Movie   string `json:"movie,omitempty"`
	Show    string `json:"show,omitempty"`
}

// IsPlaying reports whether something was refused because the file is being played.
func IsPlaying(err error) bool { return errors.Is(err, errPlaying) }

// NowPlaying lists what's being played on every media server, matched to the library the same way
// as when a file is about to be replaced.
func (s *Service) NowPlaying(ctx context.Context) ([]OnServer, error) {
	if _, err := s.nowPlaying(ctx); ctx.Err() != nil {
		return nil, err
	}
	s.mu.Lock()
	on := slices.Clone(s.watch.on)
	s.mu.Unlock()
	movies, err := s.list(ctx, "")
	if err != nil {
		return nil, err
	}
	shows := map[string]string{}
	rows, err := s.db.QueryContext(ctx, "SELECT id,title FROM shows")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, err
		}
		shows[bare(title)] = id
	}
	for i := range on {
		on[i].Items = []Shown{}
		for _, p := range on[i].list {
			x := Shown{Title: p.Title, Episode: p.Episode, Season: p.Season, Number: p.Number}
			if p.Episode {
				x.Show = shows[bare(p.Title)]
			} else if p.Title != "" || p.TMDB > 0 {
				if n := slices.IndexFunc(movies, func(m *Movie) bool { return moviePlaying([]adapter.Playing{p}, m) }); n >= 0 {
					x.Movie, x.Title = movies[n].ID, movies[n].Info.Title
				}
			}
			on[i].Items = append(on[i].Items, x)
		}
	}
	return on, rows.Err()
}

func upgradeJob(priority int) jobs.Job {
	return jobs.Job{Type: jobUpgrades, Key: jobUpgrades, Priority: priority}
}

// nowPlaying asks the media servers what's being played. It fails if none can tell.
func (s *Service) nowPlaying(ctx context.Context) ([]adapter.Playing, error) {
	s.mu.Lock()
	w := s.watch
	s.mu.Unlock()
	if !w.at.IsZero() && time.Since(w.at) < s.Fresh {
		return w.list, w.err
	}
	servers, err := s.conn.Ready(ctx, adapter.MediaServer)
	if err != nil {
		return nil, err
	}
	w = watching{at: time.Now(), err: &remote.Outage{Message: "Upgrades need a media server that can tell what's being played. Connect one under Services."}}
	var wg sync.WaitGroup
	for _, r := range servers {
		if _, ok := r.Service.(adapter.Watcher); ok {
			w.on = append(w.on, OnServer{Server: r.Name, id: r.ID})
			w.err = nil
		}
	}
	n := 0
	for _, r := range servers {
		if x, ok := r.Service.(adapter.Watcher); ok {
			o := &w.on[n]
			n++
			wg.Go(func() {
				list, err := x.Playing(ctx)
				if err != nil {
					o.Trouble = "Can't tell what's being played on " + r.Name + ". " + err.Error()
				}
				o.list = list
			})
		}
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.dropStuck(w.on)
	for _, o := range w.on {
		w.list = append(w.list, o.list...)
		if o.Trouble != "" && w.err == nil { // one that can't be asked may be playing anything
			w.err = &remote.Outage{Message: o.Trouble}
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	s.mu.Lock()
	s.watch = w
	s.mu.Unlock()
	return w.list, w.err
}

func bare(title string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, title)
}

func moviePlaying(list []adapter.Playing, m *Movie) bool {
	return slices.ContainsFunc(list, func(p adapter.Playing) bool {
		switch {
		case p.Episode:
			return false
		case p.TMDB > 0 && m.Info.TMDB > 0:
			return p.TMDB == m.Info.TMDB
		}
		return p.Title == "" || bare(p.Title) == bare(m.Info.Title) || bare(p.Title) == bare(m.Info.Original)
	})
}

// episodePlaying goes by the numbers alone. Servers can name a show differently, and waiting for
// another show's episode with the same numbers does no harm.
func episodePlaying(list []adapter.Playing, ref release.Ref) bool {
	return slices.ContainsFunc(list, func(p adapter.Playing) bool {
		return p.Episode && p.Season == ref.Season && p.Number == ref.Number
	})
}

// holdMovie reports whether a working file has to stay for now because it's playing. An automatic
// upgrade also waits if nobody can tell.
func (s *Service) holdMovie(ctx context.Context, m *Movie, q request) bool {
	list, err := s.nowPlaying(ctx)
	return moviePlaying(list, m) || err != nil && q.Upgrade
}

func (h *hunt) hold(ctx context.Context, e *Episode) bool {
	list, err := h.nowPlaying(ctx)
	if err != nil && h.q.Upgrade {
		return true
	}
	return h.season.playing(list, e)
}

func (x *Season) playing(list []adapter.Playing, e *Episode) bool {
	return slices.ContainsFunc(x.Episodes, func(o *Episode) bool { // a file can hold several
		return (o == e || o.link == e.link) && episodePlaying(list, o.ref())
	})
}

// short reports whether a file is worth improving, and still can be.
func short(c *Copy, p release.Profile, first int) bool {
	return c != nil && c.Health == "" && !c.Manual && improvable(c.Score, p, first)
}

// improvable also takes the points a new release gets for being cached on its first service.
func improvable(score int, p release.Profile, first int) bool {
	return score < p.Target && score+betterBy <= p.Best()+first
}

// better is one movie or season with files worth improving.
type better struct {
	show     bool
	spare    bool // its backups, not the linked files
	id, name string
	season   int
	next     int64
	misses   int
	won      bool // something better was linked
	files    int
	old      bool // past the cut-off, so it stays as it is
}

func (b *better) label() string {
	name := b.name
	if b.show {
		name = fmt.Sprintf("%s, season %d", b.name, b.season)
	}
	if b.spare {
		return "the backups of " + name
	}
	return name
}

func (s *Service) improvables(ctx context.Context) ([]*better, error) {
	all, err := profiles(ctx, s.db)
	if err != nil {
		return nil, err
	}
	byID := map[string]release.Profile{}
	for _, p := range all {
		byID[p.ID] = p
	}
	set, err := s.healthSettings(ctx)
	if err != nil {
		return nil, err
	}
	const came = "max(m.created_at,COALESCE(unixepoch(COALESCE(NULLIF(m.data->>'$.digital',''),NULLIF(m.data->>'$.physical',''),NULLIF(m.data->>'$.cinema',''))),0))"
	rows, err := s.db.QueryContext(ctx, `SELECT x.*,COALESCE(u.next_at,x.since+86400),COALESCE(u.misses,0) FROM (
		SELECT 0 AS show,0 AS spare,m.id AS id,m.title AS name,m.profile AS profile,0 AS season,c.score AS score,c.linked_at AS since,`+came+` AS came
			FROM movies m JOIN copies c ON c.movie_id=m.id AND c.current=1 WHERE m.link<>'' AND c.health='' AND c.manual=0
		UNION ALL SELECT 1,0,h.id,h.title,h.profile,e.season,c.score,c.linked_at,max(h.created_at,e.air_at) FROM episodes e JOIN shows h ON h.id=e.show_id
			JOIN episode_copies c ON c.show_id=e.show_id AND c.season=e.season AND c.number=e.number AND c.current=1 WHERE e.link<>'' AND e.aside=0 AND c.health='' AND c.manual=0
		UNION ALL SELECT 0,1,m.id,m.title,m.profile,0,b.score,b.ok_at,`+came+` FROM movies m JOIN backups b ON b.title_id=m.id WHERE m.link<>'' AND b.health='' AND ?1<>'none'
		UNION ALL SELECT 1,1,h.id,h.title,h.profile,e.season,b.score,b.ok_at,max(h.created_at,e.air_at) FROM episodes e JOIN shows h ON h.id=e.show_id
			JOIN backups b ON b.title_id=e.show_id AND b.season=e.season AND b.number=e.number WHERE e.link<>'' AND e.aside=0 AND b.health='' AND ?1<>'none') x
		LEFT JOIN upgrade_searches u ON u.title_id=x.id AND u.season=x.season AND u.spare=x.spare ORDER BY x.spare,x.id,x.season,x.came DESC`, set.Backups)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*better
	for rows.Next() {
		b := &better{files: 1}
		var profile string
		var score int
		var linked, came int64
		if err := rows.Scan(&b.show, &b.spare, &b.id, &b.name, &profile, &b.season, &score, &linked, &came, &b.next, &b.misses); err != nil {
			return nil, err
		}
		p, ok := byID[profile]
		if !ok {
			p = all[0]
		}
		if !improvable(score, p, s.gain(1)) {
			continue
		}
		b.old = set.UpgradeDays > 0 && came < s.Now().AddDate(0, 0, -set.UpgradeDays).Unix()
		if n := len(out); n > 0 && out[n-1].id == b.id && out[n-1].season == b.season && out[n-1].spare == b.spare {
			out[n-1].files++
			out[n-1].next = min(out[n-1].next, b.next)
		} else {
			out = append(out, b)
		}
	}
	slices.SortStableFunc(out, func(a, b *better) int { return int(a.next - b.next) })
	return out, rows.Err()
}

// upgradable leaves out what's past the cut-off. A season counts as recent if any of its episodes is.
func upgradable(list []*better) []*better {
	return slices.DeleteFunc(list, func(b *better) bool { return b.old })
}

func (s *Service) laterUpgrade(ctx context.Context, x *better, wait time.Duration, misses int) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO upgrade_searches VALUES(?,?,?,?,?) ON CONFLICT DO UPDATE SET next_at=excluded.next_at, misses=excluded.misses", x.id, x.season, x.spare, s.Now().Add(wait).Unix(), misses)
	return err
}

// upgradeRound looks for something better for the titles that have waited longest.
func (s *Service) upgradeRound(ctx context.Context) error {
	if !s.improving.TryLock() {
		jobs.Quiet(ctx)
		return nil
	}
	defer s.improving.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 7*time.Minute)
	defer cancel()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM upgrade_searches WHERE title_id NOT IN (SELECT id FROM movies UNION SELECT id FROM shows); DELETE FROM wrong_releases WHERE title_id NOT IN (SELECT id FROM movies UNION SELECT id FROM shows)"); err != nil {
		return err
	}
	set, err := s.healthSettings(ctx)
	if err != nil || set.Upgrades != "on" {
		jobs.Say(ctx, "Turned off")
		return err
	}
	var b brake
	if err := s.saved(ctx, "brake", &b); err != nil || b.On {
		jobs.Say(ctx, whilePaused)
		return err
	}
	list, err := s.improvables(ctx)
	list = upgradable(list)
	if err != nil || len(list) == 0 || list[0].next > s.Now().Unix() {
		jobs.Say(ctx, nothingDue)
		return err
	}
	if _, err := s.nowPlaying(ctx); err != nil { // the page says so. Nobody plays backups, so those go on
		list = slices.DeleteFunc(list, func(x *better) bool { return !x.spare })
	}
	defer s.hub.Publish(HealthTopic)
	defer s.improve("")
	turns, won := 0, 0
	for _, x := range list {
		if turns == upgradesTurn || x.next > s.Now().Unix() || ctx.Err() != nil {
			break
		}
		s.mu.Lock()
		busy := s.busy[x.id] != nil
		s.mu.Unlock()
		if busy {
			continue
		}
		turns++
		s.improve(x.label())
		s.hub.Publish(HealthTopic)
		if err := s.upgrade(ctx, x); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if x.won {
			won++
		}
	}
	switch {
	case turns == 0:
		jobs.Say(ctx, nothingDue)
	case won == 0:
		jobs.Say(ctx, plural(turns, "title")+" searched, nothing better")
	default:
		jobs.Say(ctx, plural(turns, "title")+" searched, something better for "+strconv.Itoa(won))
	}
	return nil
}

func (s *Service) improve(name string) {
	s.mu.Lock()
	s.bettering = name
	s.mu.Unlock()
}

func (s *Service) upgrade(ctx context.Context, x *better) error {
	before, err := s.upgraded(ctx, x)
	if err != nil {
		return err
	}
	inner, done, err := s.claimLow(ctx, x.id)
	if err != nil {
		return err
	}
	if x.spare {
		err = s.upgradeSpares(inner, x)
	} else if x.show {
		var show *Show
		if show, err = s.show(inner, x.id); err == nil {
			_, _, err = s.searchSeason(inner, showRequest{ID: x.id, Season: x.season, Upgrade: true, Turn: x.misses}, show)
		}
	} else {
		err = s.upgradeMovie(inner, x.id)
	}
	interrupted := inner.Err() != nil
	done()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var stop *Stop
	var out *remote.Outage
	switch {
	case errors.Is(err, ErrNotFound):
		return err
	case interrupted, errors.As(err, &stop), errors.As(err, &out): // playing, or trouble that isn't about these files
		return s.laterUpgrade(ctx, x, time.Hour, x.misses)
	case err != nil:
		s.log.Error("looking for upgrades failed", "title", x.name, "error", err)
		return s.laterUpgrade(ctx, x, 6*time.Hour, x.misses)
	}
	after, err := s.upgraded(ctx, x)
	if err != nil {
		return err
	}
	if after > before {
		x.won = true
		return s.laterUpgrade(ctx, x, 24*time.Hour, 0)
	}
	// Soon after a release something better often follows. Later on that gets rare.
	days := []int{1, 2, 4, 7, 14, 30, 60, 90}
	wait := min(days[min(x.misses, len(days)-1)], s.Timing.Number(timing.Upgrade))
	return s.laterUpgrade(ctx, x, time.Duration(wait)*24*time.Hour, x.misses+1)
}

// upgraded counts how often a title was upgraded so far.
func (s *Service) upgraded(ctx context.Context, x *better) (n int, err error) {
	actions := "'movie.upgraded','show.upgraded'"
	if x.spare {
		actions = "'movie.backup_upgraded','show.backup_upgraded'"
	}
	err = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE ref=? AND action IN ("+actions+")", x.id).Scan(&n)
	return n, err
}

// upgradeSpares looks for better backups on the services that have a poor one. The old backup stays until
// the new one was read.
func (s *Service) upgradeSpares(ctx context.Context, x *better) error {
	set, err := s.healthSettings(ctx)
	if err != nil {
		return err
	}
	t, err := s.toolsFor(ctx, func(context.Context) (string, error) { return "", nil })
	if err != nil {
		return err
	}
	services, err := s.places(ctx, t)
	if err != nil {
		return err
	}
	units, err := s.units(ctx)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(units, func(u *unit) bool { return u.id == x.id && u.season == x.season })
	if n < 0 {
		return nil
	}
	u := units[n]
	u.misses = x.misses
	p, err := s.profileOf(ctx, x)
	if err != nil {
		return err
	}
	list, err := s.backups(ctx, "b.title_id=? AND b.season=? AND b.health=''", x.id, x.season)
	if err != nil {
		return err
	}
	for _, o := range u.slots {
		o.poor = map[string]int{}
		for _, b := range list {
			if b.ref == o.ref && improvable(b.Score, p, s.gain(1)) {
				o.poor[b.serviceID] = b.Score
			}
		}
	}
	if err := s.prepare(ctx, t, u, services, set.Backups); err != nil {
		return err
	}
	var trouble error
	var mu sync.Mutex
	err = s.perMount(ctx, t, u, services, set.Backups, func(u *unit, d integrations.Ready) error {
		if len(u.lacking(d.ID, set.Backups)) == 0 {
			return nil
		}
		_, err := s.fillOn(ctx, t, u, d, set.Backups)
		var out *remote.Outage
		if errors.As(err, &out) { // the other services may still do
			mu.Lock()
			trouble = err
			mu.Unlock()
			return nil
		}
		return err
	})
	return cmp.Or(err, trouble)
}

func (s *Service) profileOf(ctx context.Context, x *better) (release.Profile, error) {
	var id string
	if x.show {
		show, err := s.show(ctx, x.id)
		if err != nil {
			return release.Profile{}, err
		}
		id = show.Profile
	} else {
		m, err := s.get(ctx, x.id)
		if err != nil {
			return release.Profile{}, err
		}
		id = m.Profile
	}
	p, _, err := s.findProfile(ctx, id)
	return p, err
}

func (s *Service) upgradeMovie(ctx context.Context, id string) error {
	m, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	p, _, err := s.findProfile(ctx, m.Profile)
	if err != nil {
		return err
	}
	c, err := s.current(ctx, id)
	if err != nil || !short(c, p, s.gain(1)) || m.Status != "available" {
		return err
	}
	q := request{ID: id, Upgrade: true}
	if s.holdMovie(ctx, m, q) {
		return errPlaying
	}
	note := m.Note
	err = s.run(ctx, m, q)
	if now, _ := s.current(context.WithoutCancel(ctx), id); now != nil && now.Hash == c.Hash { // the page says what it said before
		err = errors.Join(err, s.settle(ctx, m, note, 0, false))
	}
	return err
}

// LookForUpgrades starts looking for something better for everything, a few titles at a time.
func (s *Service) LookForUpgrades(ctx context.Context) error {
	list, err := s.improvables(ctx)
	if err != nil {
		return err
	}
	list = upgradable(list)
	s.mu.Lock()
	s.watch = watching{}
	s.mu.Unlock()
	if _, err := s.nowPlaying(ctx); err != nil && !slices.ContainsFunc(list, func(x *better) bool { return x.spare }) {
		return &Stop{err.Error()}
	}
	now := s.Now().Unix()
	for _, x := range list {
		if x.next <= now { // it keeps its place in line
			continue
		}
		if err := s.laterUpgrade(ctx, x, 0, x.misses); err != nil {
			return err
		}
	}
	return s.queue.Add(ctx, upgradeJob(10))
}

// Upgrades says how much of the library could be better.
type Upgrades struct {
	Files   int    `json:"files"`   // below their profile's target
	Spares  int    `json:"spares"`  // backups below it
	Waiting int    `json:"waiting"` // searches that are made for them, one per movie or season, and one for its backups
	Due     int    `json:"due"`     // those whose turn has come
	Done    int    `json:"done"`    // upgrades in the last 30 days
	Now     string `json:"now"`
	Next    int64  `json:"next"`
	Trouble string `json:"trouble"`
}

func (s *Service) upgradeState(ctx context.Context, on bool) (*Upgrades, error) {
	list, err := s.improvables(ctx)
	if err != nil {
		return nil, err
	}
	u := &Upgrades{}
	for _, x := range list {
		if x.spare {
			u.Spares += x.files
		} else {
			u.Files += x.files
		}
	}
	list = upgradable(list)
	u.Waiting = len(list)
	for _, x := range list {
		if x.next <= s.Now().Unix() {
			u.Due++
		}
	}
	if len(list) > 0 {
		u.Next = list[0].next
	}
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE action IN ('movie.upgraded','show.upgraded','movie.backup_upgraded','show.backup_upgraded') AND at>=?", s.Now().AddDate(0, 0, -30).Unix()).Scan(&u.Done); err != nil {
		return nil, err
	}
	s.mu.Lock()
	u.Now = s.bettering
	s.mu.Unlock()
	if on && len(list) > 0 {
		if _, err := s.nowPlaying(ctx); err != nil && ctx.Err() == nil {
			u.Trouble = err.Error()
		}
	}
	return u, nil
}

// wrongs lists the releases a person reported as wrong, by movie or episode.
func (s *Service) wrongs(ctx context.Context, id string) (map[release.Ref]map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT season,number,hash FROM wrong_releases WHERE title_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[release.Ref]map[string]bool{}
	for rows.Next() {
		var r release.Ref
		var hash string
		if err := rows.Scan(&r.Season, &r.Number, &hash); err != nil {
			return nil, err
		}
		if out[r] == nil {
			out[r] = map[string]bool{}
		}
		out[r][hash] = true
	}
	return out, rows.Err()
}

const reported = "A person reported this release as wrong."

// without takes the movie or episodes off a release that it was reported as wrong for.
func (c *candidate) without(wrongs map[release.Ref]map[string]bool) {
	if len(c.refs) == 0 || len(wrongs) == 0 {
		return
	}
	c.refs = slices.DeleteFunc(c.refs, func(r release.Ref) bool { return wrongs[r][c.r.Hash] })
	if len(c.refs) == 0 && c.v.Rejected == "" {
		c.v.Rejected = reported
	}
}

// denounce keeps a release away from a movie or its episodes for good.
func denounce(ctx context.Context, db execer, f *linked, actor string, now time.Time) error {
	refs := f.refs
	if !f.show {
		refs = []release.Ref{{}}
	}
	for _, r := range refs {
		if _, err := db.ExecContext(ctx, "INSERT INTO wrong_releases VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", f.id, r.Season, r.Number, f.hash, f.title, actor, now.Unix()); err != nil {
			return err
		}
	}
	return nil
}

// pardon lets a release be used again, for one movie or episode or, without an id, for all.
func pardon(ctx context.Context, db execer, hash, id string, refs ...release.Ref) error {
	for _, r := range refs {
		if _, err := db.ExecContext(ctx, "DELETE FROM wrong_releases WHERE hash=? AND title_id=? AND season=? AND number=?", hash, id, r.Season, r.Number); err != nil {
			return err
		}
	}
	return nil
}

// allowWrong takes back every report about a release.
func (s *Service) allowWrong(ctx context.Context, actor, hash string) (bool, error) {
	var title string
	if err := s.db.QueryRowContext(ctx, "SELECT title FROM wrong_releases WHERE hash=? LIMIT 1", hash).Scan(&title); err != nil {
		return false, nil
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM wrong_releases WHERE hash=?", hash)
	return true, errors.Join(err, events.Add(ctx, s.db, actor, "release.allowed", title, ""))
}
