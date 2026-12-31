package library

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

// Backups are copies on other debrid services. The media server never sees them. When the linked file
// breaks, one of them takes its place without a search.
const (
	jobBackups = "library.backups"
	perTurn    = 10 // titles or seasons searched for in one go, to go easy on the indexers
	perTitle   = 40 // releases that may turn out not to be there, for one title in one go
	atOnce     = 4  // episodes looked for one by one in a turn

	noBackups  = "none"
	oneBackup  = "one"
	allBackups = "all" // one on every other service
)

type Backup struct {
	Service string `json:"service"`
	Title   string `json:"title"`
	Size    int64  `json:"size"`
	Score   int    `json:"score"`
	Same    bool   `json:"same"` // the same release as the linked file
	ReadAt  int64  `json:"readAt"`

	row                int64
	ref                release.Ref
	serviceID          string
	hash, target       string
	points             string
	added              bool
	health             string
	since, looked, due int64
	trouble            string
	passes             int
	parts              []piece
	sure               bool
	named              string
}

func (s *Service) backups(ctx context.Context, where string, args ...any) ([]*Backup, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.id,b.season,b.number,b.service_id,b.service,b.hash,b.title,b.target,b.size,b.score,b.points,b.added,b.health,b.trouble,b.since,b.ok_at,b.looked_at,b.check_at,b.passes,b.parts,b.sure,b.named
		FROM backups b WHERE `+where+` ORDER BY b.season,b.number,b.score DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Backup
	for rows.Next() {
		b, parts := &Backup{}, ""
		if err := rows.Scan(&b.row, &b.ref.Season, &b.ref.Number, &b.serviceID, &b.Service, &b.hash, &b.Title, &b.target, &b.Size, &b.Score, &b.points, &b.added,
			&b.health, &b.trouble, &b.since, &b.ReadAt, &b.looked, &b.due, &b.passes, &parts, &b.sure, &b.named); err != nil {
			return nil, err
		}
		b.parts = unpacked(parts)
		out = append(out, b)
	}
	return out, rows.Err()
}

// slot is one linked movie or episode.
type slot struct {
	ref                    release.Ref
	serviceID, hash, title string
	size                   int64
	points                 string
	have                   map[string]bool // by service, where it has a backup
	same                   map[string]bool // by service, where that backup is this same release
	score                  map[string]int  // by service, the points of its backup
	poor                   map[string]int  // by service, the points of a backup to improve; nil unless that's what is being done
}

// unit is what one search for backups covers: a movie, or a season of a show.
type unit struct {
	show     bool
	id, name string
	language string // the original one
	season   int
	slots    []*slot
	next     int64
	misses   int
	note     string

	wrongs map[release.Ref]map[string]bool // releases a person reported
	judge  func(adapter.Release) *candidate
	match  func([]adapter.File, string) *release.Sorted
	ask    func(ctx context.Context) ([]*candidate, error)
	found  []*candidate // what the indexers have, asked once
	asked  bool
	alone  bool // a person asked for just one episode, so this says nothing about the season
	keen   bool // a person is waiting, so more is tried in one go
	more   bool // some episodes are still to be looked for one by one
}

// units lists everything linked, those that have waited longest first.
func (s *Service) units(ctx context.Context) ([]*unit, error) {
	const c = "c.service_id,c.hash,c.title,c.size,c.points"
	rows, err := s.db.QueryContext(ctx, `SELECT x.*,COALESCE(b.next_at,0),COALESCE(b.misses,0),COALESCE(b.note,'') FROM (
		SELECT 0 AS show,m.id AS id,m.title AS name,0 AS season,0 AS number,`+c+` FROM movies m JOIN copies c ON c.movie_id=m.id AND c.current=1 WHERE m.link<>'' AND c.service_id<>'' AND c.health IN ('','suspect')
		UNION ALL SELECT 1,h.id,h.title,e.season,e.number,`+c+` FROM episodes e JOIN shows h ON h.id=e.show_id
		JOIN episode_copies c ON c.show_id=e.show_id AND c.season=e.season AND c.number=e.number AND c.current=1 WHERE e.link<>'' AND c.service_id<>'' AND c.health IN ('','suspect')) x
		LEFT JOIN backup_searches b ON b.title_id=x.id AND b.season=x.season ORDER BY COALESCE(b.next_at,0),x.id,x.season,x.number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*unit
	all := map[string]*slot{}
	key := func(id string, r release.Ref) string { return fmt.Sprint(id, " ", r.Season, " ", r.Number) }
	for rows.Next() {
		u, x := &unit{}, &slot{have: map[string]bool{}, same: map[string]bool{}, score: map[string]int{}}
		if err := rows.Scan(&u.show, &u.id, &u.name, &u.season, &x.ref.Number, &x.serviceID, &x.hash, &x.title, &x.size, &x.points, &u.next, &u.misses, &u.note); err != nil {
			return nil, err
		}
		x.ref.Season = u.season
		if n := len(out); n > 0 && out[n-1].id == u.id && out[n-1].season == u.season {
			u = out[n-1]
		} else {
			out = append(out, u)
		}
		u.slots = append(u.slots, x)
		all[key(u.id, x.ref)] = x
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.QueryContext(ctx, "SELECT title_id,season,number,service_id,hash,score FROM backups")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, service, hash string
		var r release.Ref
		var score int
		if err := rows.Scan(&id, &r.Season, &r.Number, &service, &hash, &score); err != nil {
			return nil, err
		}
		if x := all[key(id, r)]; x != nil {
			x.have[service], x.same[service], x.score[service] = true, hash == x.hash, score
		}
	}
	return out, rows.Err()
}

// lacks reports whether a linked file should get a backup on a service.
func (x *slot) lacks(service, mode string) bool {
	if x.poor != nil {
		_, ok := x.poor[service]
		return ok
	}
	return x.serviceID != service && !x.have[service] && (mode == allBackups || mode == oneBackup && len(x.have) == 0)
}

// suits reports whether a release would do as a backup there. One that replaces another has to be clearly
// better, or the same release as the linked file, so quality and subtitles carry over.
func (x *slot) suits(service string, c *candidate) bool {
	if x.poor != nil && c.r.Hash != "" && c.r.Hash == x.hash {
		return !x.same[service] && c.hope() >= x.poor[service]
	}
	return x.poor == nil || c.hope() >= x.poor[service]+betterBy
}

func (u *unit) lacking(service, mode string) (out []*slot) {
	for _, x := range u.slots {
		if x.lacks(service, mode) {
			out = append(out, x)
		}
	}
	return
}

// missing lists a show's episodes among some files.
func (u *unit) missing(list []*slot) string {
	if !u.show {
		return ""
	}
	var refs []release.Ref
	for _, x := range list {
		refs = append(refs, x.ref)
	}
	return part(refs...)
}

func (u *unit) incomplete(services []integrations.Ready, mode string) bool {
	return slices.ContainsFunc(services, func(d integrations.Ready) bool { return len(u.lacking(d.ID, mode)) > 0 })
}

// claimIdle takes a title for work that can wait. Anything else that wants the title interrupts it.
func (s *Service) claimIdle(ctx context.Context, id string) (context.Context, func(), bool) {
	s.mu.Lock()
	busy := s.busy[id] != nil
	s.mu.Unlock()
	if busy {
		return nil, nil, false
	}
	inner, done, err := s.claimLow(ctx, id)
	return inner, done, err == nil
}

// claimLow waits for a title, and then gives it up to anything else that wants it.
func (s *Service) claimLow(ctx context.Context, id string) (context.Context, func(), error) {
	inner, done, err := s.claim(ctx, id, false)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	s.busy[id].idle = true
	s.mu.Unlock()
	return inner, done, nil
}

// places lists the debrid services that can hold copies, in the order the user put them.
func (s *Service) places(ctx context.Context, t *tools) ([]integrations.Ready, error) {
	all, err := s.conn.Ready(ctx, adapter.Debrid)
	return slices.DeleteFunc(all, func(d integrations.Ready) bool { return t.mountFor(d.Type) == nil && t.usenetFor(&d) == nil }), err
}

// fillBackups looks for the next few missing backups.
func (s *Service) fillBackups(ctx context.Context) error {
	if !s.filling.TryLock() {
		jobs.Quiet(ctx)
		return nil
	}
	defer s.filling.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 7*time.Minute)
	defer cancel()
	// Those of titles that were removed, or that have no file any more.
	for _, q := range []string{"backups", "backup_searches"} {
		episode := ""
		if q == "backups" {
			episode = " AND e.number=x.number"
		}
		if _, err := s.db.ExecContext(ctx, `DELETE FROM `+q+` AS x WHERE NOT EXISTS(SELECT 1 FROM movies m WHERE m.id=x.title_id AND m.link<>'')
			AND NOT EXISTS(SELECT 1 FROM episodes e WHERE e.show_id=x.title_id AND e.season=x.season`+episode+` AND e.link<>'')`); err != nil {
			return err
		}
	}
	set, err := s.healthSettings(ctx)
	if err != nil || set.Backups == noBackups {
		jobs.Say(ctx, "Turned off")
		return err
	}
	var b brake
	if err := s.saved(ctx, "brake", &b); err != nil || b.On {
		jobs.Say(ctx, whilePaused)
		return err
	}
	t, err := s.toolsFor(ctx, func(context.Context) (string, error) { return "", nil })
	var stop *Stop
	if errors.As(err, &stop) {
		return nil
	} else if err != nil {
		return err
	}
	services, err := s.places(ctx, t)
	if err != nil || len(services) < 2 {
		jobs.Say(ctx, "Needs two debrid services")
		return err
	}
	units, err := s.units(ctx)
	if err != nil {
		return err
	}
	defer s.hub.Publish(HealthTopic)
	defer s.seeking("")
	have := func() (n int, err error) {
		err = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM backups").Scan(&n)
		return
	}
	before, err := have()
	if err != nil {
		return err
	}
	turns := 0
	for _, u := range units {
		if turns == perTurn || ctx.Err() != nil {
			break
		}
		if u.next > s.Now().Unix() || !u.incomplete(services, set.Backups) {
			continue
		}
		inner, done, ok := s.claimIdle(ctx, u.id)
		if !ok {
			continue
		}
		turns++
		name := u.name
		if u.show {
			name = fmt.Sprintf("%s, season %d", u.name, u.season)
		}
		s.seeking(name)
		s.hub.Publish(HealthTopic)
		err := s.fillUnit(inner, t, u, services, set.Backups)
		done()
		if err != nil {
			return err
		}
	}
	for _, u := range units {
		if ctx.Err() != nil {
			break
		}
		if err := s.fillSame(ctx, t, u, services); err != nil {
			return err
		}
	}
	after, err := have()
	switch {
	case ctx.Err() != nil: // out of time, which is usual when there's much to do
		jobs.Say(ctx, plural(turns, "title")+" searched")
		return nil
	case err != nil:
		return err
	case turns == 0 && after <= before:
		jobs.Say(ctx, nothingDue)
	case after <= before:
		jobs.Say(ctx, plural(turns, "title")+" searched, no copy found")
	default:
		jobs.Say(ctx, plural(turns, "title")+" searched, "+plural(after-before, "backup file")+" added")
	}
	return nil
}

// fillSame tries, once, to get the linked release itself where the backup is a different one. That happens
// when services shared a mount before.
func (s *Service) fillSame(ctx context.Context, t *tools, u *unit, services []integrations.Ready) error {
	todo := map[string][]string{}
	for _, d := range services {
		taken, err := s.taken(ctx, t, d.Type)
		if err != nil {
			return err
		}
		for _, x := range u.slots {
			if x.serviceID == d.ID || !x.have[d.ID] || x.same[d.ID] || taken[x.hash] || slices.Contains(todo[d.ID], x.hash) || release.IsNZB(x.hash) || t.reach(d.Type, x.hash) == nil {
				continue
			}
			var n int
			if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM same_tried WHERE service_id=? AND hash=?", d.ID, x.hash).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				todo[d.ID] = append(todo[d.ID], x.hash)
			}
		}
	}
	if len(todo) == 0 {
		return nil
	}
	inner, done, ok := s.claimIdle(ctx, u.id)
	if !ok {
		return nil
	}
	defer done()
	s.seeking(u.name)
	s.hub.Publish(HealthTopic)
	if err := s.prepare(inner, t, u, services, allBackups); errors.Is(err, ErrNotFound) || inner.Err() != nil {
		return nil
	} else if err != nil {
		return err
	}
	u.found, u.asked = nil, true // no search: only the release itself
	return s.perMount(inner, t, u, services, allBackups, func(u *unit, d integrations.Ready) error {
		if len(todo[d.ID]) == 0 {
			return nil
		}
		for _, x := range u.slots {
			x.poor = map[string]int{}
			if x.have[d.ID] && slices.Contains(todo[d.ID], x.hash) {
				x.poor[d.ID] = x.score[d.ID]
			}
		}
		_, err := s.fillOn(inner, t, u, d, allBackups)
		var out *remote.Outage
		if inner.Err() != nil || errors.As(err, &out) { // next time
			return nil
		} else if err != nil {
			return err
		}
		for _, h := range todo[d.ID] {
			if _, err := s.db.ExecContext(ctx, "INSERT OR REPLACE INTO same_tried VALUES(?,?,?)", d.ID, h, s.Now().Unix()); err != nil {
				return err
			}
		}
		return nil
	})
}

// perMount does something for each service: one after the other where they share a mount, because a release
// has only one path there, and otherwise all at the same time. Each gets its own copy of the unit.
func (s *Service) perMount(ctx context.Context, t *tools, u *unit, services []integrations.Ready, mode string, do func(*unit, integrations.Ready) error) error {
	groups := map[adapter.Mounter][]integrations.Ready{}
	for _, d := range services {
		var m adapter.Mounter
		if mode == allBackups { // with just one backup, the first service to have one settles it
			m = t.mountFor(d.Type)
		}
		groups[m] = append(groups[m], d)
	}
	ask := sync.OnceValues(func() ([]*candidate, error) { return u.ask(ctx) })
	parts := map[adapter.Mounter]*unit{}
	for m := range groups {
		p := *u
		p.ask = func(context.Context) ([]*candidate, error) { return ask() }
		p.slots = nil
		for _, x := range u.slots {
			c := *x
			c.have, c.same, c.score, c.poor = maps.Clone(x.have), maps.Clone(x.same), maps.Clone(x.score), maps.Clone(x.poor)
			p.slots = append(p.slots, &c)
		}
		parts[m] = &p
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var fail error
	for m, list := range groups {
		wg.Go(func() {
			for _, d := range list {
				if err := do(parts[m], d); err != nil {
					mu.Lock()
					fail = errors.Join(fail, err)
					mu.Unlock()
					return
				}
			}
		})
	}
	wg.Wait()
	for m, list := range groups {
		for n, x := range parts[m].slots {
			for _, d := range list {
				if x.have[d.ID] {
					u.slots[n].have[d.ID], u.slots[n].same[d.ID], u.slots[n].score[d.ID] = true, x.same[d.ID], x.score[d.ID]
				}
				if _, poor := x.poor[d.ID]; !poor {
					delete(u.slots[n].poor, d.ID)
				}
			}
		}
	}
	return fail
}

func (s *Service) seeking(name string) {
	s.mu.Lock()
	s.seek = name
	s.mu.Unlock()
}

// fillUnit looks for all the backups one title lacks, and decides when to look again.
func (s *Service) fillUnit(ctx context.Context, t *tools, u *unit, services []integrations.Ready, mode string) error {
	ctx, bad := collecting(ctx)
	defer func() { bad.write(ctx, s, u.id, u.name) }()
	err := s.prepare(ctx, t, u, services, mode)
	var trouble *remote.Outage
	left := false
	if err == nil {
		var mu sync.Mutex
		err = s.perMount(ctx, t, u, services, mode, func(u *unit, d integrations.Ready) error {
			if len(u.lacking(d.ID, mode)) == 0 {
				return nil
			}
			some, err := s.fillOn(ctx, t, u, d, mode)
			mu.Lock()
			defer mu.Unlock()
			left = left || some
			var out *remote.Outage
			if errors.As(err, &out) { // the other services may still do
				trouble, err = out, nil
			}
			return err
		})
	}
	interrupted := ctx.Err() != nil
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	note, misses, wait := "", u.misses, time.Duration(0)
	switch {
	case interrupted:
		note, wait, err = "Interrupted by something more important.", round, nil
	case errors.Is(err, ErrNotFound): // removed in the meantime
		return nil
	case err != nil:
		s.log.Error("looking for backups failed", "title", u.name, "error", err)
		note, wait, err = "Something went wrong.", 6*time.Hour, nil
	case u.alone && !u.incomplete(services, mode):
		return nil
	case !u.incomplete(services, mode):
		_, err := s.db.ExecContext(ctx, "DELETE FROM backup_searches WHERE title_id=? AND season=?", u.id, u.season)
		return err
	case trouble != nil:
		note, wait = trouble.Message, time.Hour
	case left && misses < 8 || u.more:
		note, misses, wait = "Not everything has been tried yet.", misses+1, round
	default:
		misses++
		note, wait = "Nothing suitable is cached there yet.", time.Duration(min(misses, s.Timing.Number(timing.Longest)))*24*time.Hour
	}
	u.note = note
	if u.alone {
		return err
	}
	return errors.Join(err, s.later(ctx, s.db, u.id, u.season, s.Now().Add(wait).Unix(), misses, note))
}

func (s *Service) later(ctx context.Context, db execer, id string, season int, next int64, misses int, note string) error {
	_, err := db.ExecContext(ctx, "INSERT INTO backup_searches VALUES(?,?,?,?,?) ON CONFLICT DO UPDATE SET next_at=excluded.next_at, misses=excluded.misses, note=excluded.note", id, season, next, misses, note)
	return err
}

// prepare works out how to search for a unit and how to recognize its files.
func (s *Service) prepare(ctx context.Context, t *tools, u *unit, services []integrations.Ready, mode string) error {
	var err error
	if u.wrongs, err = s.wrongs(ctx, u.id); err != nil {
		return err
	}
	if !u.show {
		m, err := s.get(ctx, u.id)
		if err != nil {
			return err
		}
		u.language = m.Info.Language
		p, _, err := s.findProfile(ctx, m.Profile)
		if err != nil {
			return err
		}
		u.judge = func(r adapter.Release) *candidate {
			return &candidate{r: r, v: release.Judge(r, &m.Info, p, []string{"en"}), refs: []release.Ref{{}}}
		}
		u.match = func(list []adapter.File, title string) *release.Sorted {
			out := &release.Sorted{}
			if f, why := s.movieFile(ctx, m, list, title); why == "" {
				out.Files = map[release.Ref]adapter.File{{}: f}
			}
			return out
		}
		u.ask = func(ctx context.Context) ([]*candidate, error) {
			return s.gather(ctx, t, func(x adapter.IndexerService) ([]adapter.Release, error) {
				return x.SearchMovie(ctx, &m.Info, t.usenet())
			}, u.judge)
		}
		return nil
	}
	x, err := s.show(ctx, u.id)
	if err != nil {
		return err
	}
	p, _, err := s.findProfile(ctx, x.Profile)
	if err != nil {
		return err
	}
	all, err := s.episodes(ctx, u.id)
	if err != nil {
		return err
	}
	series := s.series(ctx, x, all)
	u.language = x.Info.Language
	u.judge = func(r adapter.Release) *candidate {
		v, refs := series.Judge(r, p, []string{"en"})
		return &candidate{r: r, v: v, refs: refs}
	}
	u.match = series.Sort
	u.ask = func(ctx context.Context) ([]*candidate, error) {
		var lacking []*Episode
		for _, season := range all {
			for _, e := range season.Episodes {
				if slices.ContainsFunc(u.slots, func(o *slot) bool {
					return o.ref == e.ref() && slices.ContainsFunc(services, func(d integrations.Ready) bool { return o.lacks(d.ID, mode) })
				}) {
					lacking = append(lacking, e)
				}
			}
		}
		var words []string
		// Seasons come in packs or in single episodes, so both get their turn.
		if u.keen && x.Kind != "daily" {
			words = seasonWords(x, u.season, all)
			for n := range min(atOnce, len(lacking)) {
				words = append(words, episodeWords(x, series, lacking[n])...)
			}
		} else if len(lacking) >= 3 && x.Kind != "daily" && u.misses%2 == 0 {
			words = seasonWords(x, u.season, all)
		} else {
			start := 0
			if len(lacking) > atOnce {
				start = u.misses / 2 * atOnce % len(lacking)
			}
			for n := range min(atOnce, len(lacking)) {
				words = append(words, episodeWords(x, series, lacking[(start+n)%len(lacking)])...)
			}
		}
		u.more = len(lacking) >= 3 && u.misses < 2*(len(lacking)/atOnce+1)
		var out []*candidate
		names := x.names()
		for n, name := range append(names, x.others()...) {
			if n >= len(names) && len(out) > 0 {
				break
			}
			for _, w := range words {
				list, err := s.gather(ctx, t, func(ix adapter.IndexerService) ([]adapter.Release, error) {
					return ix.SearchTV(ctx, strings.TrimSpace(name+" "+w), t.usenet())
				}, u.judge)
				if err != nil {
					return nil, err
				}
				for _, c := range list {
					if (c.r.Hash != "" || c.r.Usenet) && !slices.ContainsFunc(out, func(o *candidate) bool { return o.r.Source == c.r.Source && (c.r.Usenet || o.r.Hash == c.r.Hash) }) {
						out = append(out, c)
					}
				}
			}
		}
		return out, nil
	}
	return nil
}

// taken lists the releases that another service already shows in the same mount folder as this one.
// Such a release has only one path there, so it can't be a copy of its own.
func (s *Service) taken(ctx context.Context, t *tools, service string) (map[string]bool, error) {
	all, err := s.conn.Ready(ctx, adapter.Debrid)
	if err != nil {
		return nil, err
	}
	shares := map[string]bool{}
	for _, d := range all {
		shares[d.ID] = slices.Contains(t.shares(service), d.Type)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT hash,service_id FROM copies WHERE current=1 UNION SELECT hash,service_id FROM episode_copies WHERE current=1 UNION SELECT hash,service_id FROM backups")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var hash, id string
		if err := rows.Scan(&hash, &id); err != nil {
			return nil, err
		}
		if shares[id] {
			out[hash] = true
		}
	}
	return out, rows.Err()
}

// fillOn looks for backups on one service: the same release first, then the best other one.
// It returns true if some releases haven't been tried yet.
func (s *Service) fillOn(ctx context.Context, t *tools, u *unit, d integrations.Ready, mode string) (left bool, _ error) {
	only := &tools{set: t.set, indexers: t.indexers, mounts: t.mounts}
	if _, ok := d.Service.(adapter.CacheChecker); ok {
		only.debrids = []integrations.Ready{d}
	} else {
		only.blind = []integrations.Ready{d}
	}
	taken, err := s.taken(ctx, t, d.Type)
	if err != nil {
		return false, err
	}
	var same []*candidate
	for _, x := range u.lacking(d.ID, mode) {
		if taken[x.hash] || t.reach(d.Type, x.hash) == nil {
			continue
		}
		n := slices.IndexFunc(same, func(c *candidate) bool { return c.r.Hash == x.hash })
		if n < 0 {
			c := &candidate{r: adapter.Release{Title: x.title, Hash: x.hash, Size: x.size}}
			json.Unmarshal([]byte(x.points), &c.v.Points)
			c.v.Points = slices.DeleteFunc(c.v.Points, func(p release.Point) bool { return p.Label == availability })
			same, n = append(same, c), len(same)
		}
		same[n].refs = append(same[n].refs, x.ref)
	}
	if len(same) > 0 {
		if left, err = s.fillFrom(ctx, t, only, u, d, mode, same); err != nil {
			return left, err
		}
	}
	if len(u.lacking(d.ID, mode)) == 0 {
		return false, nil
	}
	if !u.asked {
		if u.found, err = u.ask(ctx); err != nil {
			return left, err
		}
		u.asked = true
	}
	var list []*candidate
	for _, c := range u.found {
		if c.r.Hash == "" && !c.r.Usenet || !c.r.Usenet && t.mountFor(d.Type) == nil || c.v.Rejected != "" || taken[c.r.Hash] || slices.ContainsFunc(same, func(o *candidate) bool { return c.r.Hash != "" && o.r.Hash == c.r.Hash }) {
			continue
		}
		v := c.v
		v.Points = slices.Clone(v.Points)
		x := &candidate{r: c.r, v: v, refs: slices.Clone(c.refs), from: c.from}
		if x.without(u.wrongs); x.v.Rejected == "" {
			list = append(list, x)
		}
	}
	some, err := s.fillFrom(ctx, t, only, u, d, mode, list)
	return left || some, err
}

func (s *Service) fillFrom(ctx context.Context, t, only *tools, u *unit, d integrations.Ready, mode string, list []*candidate) (left bool, _ error) {
	only.wanted = u.missing(u.lacking(d.ID, mode))
	if err := s.checkCache(ctx, only, list, func(c *candidate, files []adapter.File) string {
		found := u.match(files, c.r.Title).Files
		if len(found) == 0 {
			return "Its files don't match."
		}
		c.refs = nil
		for r := range found {
			c.refs = append(c.refs, r)
		}
		c.without(u.wrongs)
		return c.v.Rejected
	}); err != nil {
		return false, err
	}
	var trouble *remote.Outage
	fails, misses, coming := 0, 0, map[release.Ref]bool{}
	for fails < tries {
		lacking := u.lacking(d.ID, mode)
		if len(lacking) == 0 {
			return false, nil
		}
		var best *candidate
		top := 0
		for _, c := range list {
			n, slow := 0, len(coming) > 0 && t.slow(c)
			for _, x := range lacking {
				if slices.Contains(c.refs, x.ref) && !(slow && coming[x.ref]) && x.suits(d.ID, c) {
					n++
				}
			}
			if c.tried || !c.ready() || c.v.Rejected != "" || n == 0 {
				continue
			}
			if c.service == nil && misses >= perTitle {
				left = true
				continue
			}
			if value := c.rank() + 10*n/len(lacking); best == nil || value > top {
				best, top = c, value
			}
		}
		if best == nil {
			break
		}
		best.tried = true
		guess := best.guess()
		err := s.fetchBackup(ctx, t, only, u, d, lacking, best)
		switch {
		case err == nil:
			continue
		case ctx.Err() != nil:
			return left, ctx.Err()
		case late(err, &trouble):
			for _, r := range best.refs {
				coming[r] = true
			}
			continue
		case errors.Is(err, errElsewhere), errors.Is(err, errNoBetter):
			continue
		case guess:
			errors.As(err, &trouble)
			if handled, err := s.guessed(ctx, best, err, list); err != nil && handled {
				return left, err
			} else if handled {
				misses++
				continue
			}
		}
		var no *adapter.Refused
		barred := errors.As(err, &no) && no.Forever
		if err := s.failed(ctx, best, err, u.id, u.name); err != nil {
			return left, err
		}
		if barred { // that's quick to find out, and says nothing about the next one
			misses++
		} else {
			fails++
		}
	}
	if fails >= tries {
		left = left || slices.ContainsFunc(list, func(c *candidate) bool { return !c.tried && c.ready() && c.v.Rejected == "" })
	}
	if trouble != nil {
		return left, trouble
	}
	return left, nil
}

// errElsewhere means a release's one path in the mount already leads to another service.
var errElsewhere = errors.New("another service has it in this mount")

// errNoBetter means a release only has episodes whose backups are about as good already.
var errNoBetter = errors.New("the backups are about as good")

// fetchBackup adds a release to a service, proves its files and keeps them as backups.
func (s *Service) fetchBackup(ctx context.Context, t, only *tools, u *unit, d integrations.Ready, lacking []*slot, c *candidate) error {
	if t.joint(d.Type) {
		if m, ok := t.mountFor(d.Type).(adapter.Locator); ok {
			if dir, on, err := m.Locate(ctx, c.r.Hash, c.r.Title); err != nil {
				return err
			} else if dir != "" && on != d.Type {
				return errElsewhere
			}
		}
	}
	dir, list, added, err := s.obtain(ctx, only, c)
	if err != nil {
		return err
	}
	type file struct {
		adapter.File
		held
		slots []*slot
		err   error
	}
	byName := map[string]*file{}
	sorted, worse := u.match(list, c.r.Title), false
	found := sorted.Files
	for _, x := range lacking {
		f, ok := found[x.ref]
		if !ok || u.wrongs[x.ref][c.r.Hash] || sorted.Part[x.ref] != "" { // a part alone is no backup of the whole
			continue
		}
		if !x.suits(d.ID, c) {
			worse = true
			continue
		}
		if byName[f.Name] == nil {
			byName[f.Name] = &file{File: f, held: holding(dir, sorted, x.ref)}
		}
		byName[f.Name].slots = append(byName[f.Name].slots, x)
	}
	if len(byName) == 0 {
		if worse {
			return errNoBetter
		}
		if len(found) > 0 {
			c.lacks = u.missing(lacking)
		}
		return &adapter.Refused{Message: "Its files don't match."}
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	for _, f := range byName {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			f.err = proveParts(ctx, filepath.Join(dir, f.Name), f.parts, c.usenet())
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, f := range byName { // one is enough to tell a release's language
		if f.err == nil && !slices.ContainsFunc(f.slots, func(x *slot) bool { return x.hash == c.r.Hash }) {
			if _, err := s.listen(ctx, filepath.Join(dir, f.Name), u.language); err != nil {
				return err
			}
			break
		}
	}
	points, _ := json.Marshal(append([]release.Point{}, c.v.Points...))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.Now().Unix()
	var refs []release.Ref
	var kept []*slot
	var trouble error
	for _, f := range byName {
		if f.err != nil {
			var no *adapter.Refused
			if trouble == nil || !errors.As(f.err, &no) {
				trouble = f.err
			}
			continue
		}
		size := f.size // counted once for a file with several episodes
		for _, x := range f.slots {
			if _, err := tx.ExecContext(ctx, `INSERT INTO backups(title_id,season,number,service_id,service,hash,title,target,size,score,points,added,ok_at,looked_at,check_at,parts,sure) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT(title_id,season,number,service_id) DO UPDATE SET service=excluded.service,hash=excluded.hash,title=excluded.title,target=excluded.target,size=excluded.size,score=excluded.score,points=excluded.points,
				added=excluded.added,health='',trouble='',since=0,ok_at=excluded.ok_at,looked_at=excluded.looked_at,check_at=excluded.check_at,passes=0,parts=excluded.parts,sure=excluded.sure,named='',suspect=0`,
				u.id, x.ref.Season, x.ref.Number, d.ID, d.Name, c.r.Hash, c.r.Title, filepath.Join(dir, f.Name), f.size, c.score, string(points), added, now, now, now+7*24*3600, packed(f.parts), f.sure); err != nil {
				return err
			}
			if err := arrive(ctx, tx, now, u.show, u.id, x.ref, true, size); err != nil {
				return err
			}
			size = 0
			refs, kept = append(refs, x.ref), append(kept, x)
		}
	}
	if len(kept) == 0 {
		return trouble
	}
	slices.SortFunc(refs, release.Ref.Compare)
	kind, about, detail := "movie.backup", "", c.r.Title+" on "+d.Name
	if u.show {
		kind, about, detail = "show.backup", part(refs...), release.Label(refs)+": "+detail
	}
	if kept[0].poor != nil {
		kind += "_upgraded"
		if c.r.Hash == kept[0].hash {
			detail += ", the same release as the current file"
		}
	}
	if err := events.AddAbout(ctx, tx, u.id, about, events.System, kind, u.name, detail); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, x := range kept {
		x.have[d.ID], x.same[d.ID], x.score[d.ID] = true, x.hash == c.r.Hash, c.score
		delete(x.poor, d.ID)
	}
	s.recounted(ctx, u.id)
	s.hub.Publish(HealthTopic)
	if u.show {
		s.hub.Publish(ShowTopic)
	} else {
		s.hub.Publish(Topic)
	}
	return nil
}

// spareFiles lists the backups the way linked files are listed, so they get the same checks.
func (s *Service) spareFiles(ctx context.Context) ([]*linked, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.id,h.id IS NOT NULL,b.title_id,COALESCE(m.title,h.title),b.season,b.number,b.target,b.service_id,b.service,b.hash,b.title,b.health,b.trouble,b.since,b.ok_at,b.looked_at,b.check_at,b.passes,b.parts
		FROM backups b LEFT JOIN movies m ON m.id=b.title_id LEFT JOIN shows h ON h.id=b.title_id WHERE m.id IS NOT NULL OR h.id IS NOT NULL ORDER BY b.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*linked
	for rows.Next() {
		f, r, parts := &linked{}, release.Ref{}, ""
		if err := rows.Scan(&f.spare, &f.show, &f.id, &f.name, &r.Season, &r.Number, &f.target, &f.serviceID, &f.service, &f.hash, &f.title,
			&f.health, &f.trouble, &f.since, &f.okAt, &f.lookedAt, &f.dueAt, &f.passes, &parts); err != nil {
			return nil, err
		}
		f.link, f.season, f.parts = f.target, r.Season, unpacked(parts)
		if f.show {
			f.refs = []release.Ref{r}
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// drop removes a backup and lets a new one be looked for.
func (s *Service) drop(ctx context.Context, db execer, row int64, id string, season int) error {
	_, err := db.ExecContext(ctx, "DELETE FROM backups WHERE id=?", row)
	return errors.Join(err, s.later(ctx, db, id, season, s.Now().Unix(), 0, ""))
}

// takeOver picks the best backup that plays right now. Bad says why the current file is being replaced.
func (s *Service) takeOver(ctx context.Context, id string, ref release.Ref, hash string) (*Backup, error) {
	list, err := s.backups(ctx, "b.title_id=? AND b.season=? AND b.number=? AND NOT EXISTS(SELECT 1 FROM wrong_releases w WHERE w.title_id=b.title_id AND w.season=b.season AND w.number=b.number AND w.hash=b.hash) AND NOT EXISTS(SELECT 1 FROM avoid a WHERE a.hash=b.hash AND a.service='*' AND (a.until=0 OR a.until>?))", id, ref.Season, ref.Number, s.Now().Unix())
	if err != nil {
		return nil, err
	}
	first := func(b *Backup) int {
		switch {
		case b.health != "":
			return 2
		case b.hash == hash: // then subtitles and quality carry over
			return 0
		}
		return 1
	}
	slices.SortStableFunc(list, func(a, b *Backup) int { return cmp.Compare(first(a), first(b)) })
	for _, b := range list {
		err := proveAll(ctx, b.target, b.parts)
		if err == nil {
			return b, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		s.log.Warn("a backup can't be read", "release", b.Title, "service", b.Service, "error", err)
	}
	return nil, nil
}

func (b *Backup) candidate() *candidate {
	c := &candidate{r: adapter.Release{Title: b.Title, Hash: b.hash, Size: b.Size}, service: &integrations.Ready{ID: b.serviceID, Name: b.Service}, score: b.Score}
	json.Unmarshal([]byte(b.points), &c.v.Points)
	return c
}

// switchMovie puts a backup in the place of a movie's broken file. It returns false if none works.
func (s *Service) switchMovie(ctx context.Context, m *Movie, hash, event string) (bool, error) {
	b, err := s.takeOver(ctx, m.ID, release.Ref{}, hash)
	if b == nil || err != nil {
		return false, err
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return false, err
	}
	return true, s.place(ctx, &tools{set: set}, m, b.candidate(), b.target, b.Size, b.added, request{}, event)
}

// switchOver does the same for the episodes of a search. Those left still need one.
func (h *hunt) switchOver(ctx context.Context, event string) error {
	type group struct {
		b      *Backup
		names  []string
		groups map[string][]*Episode
		about  map[string]held
	}
	byRelease := map[string]*group{}
	var order []string
	for _, e := range h.goal {
		b, err := h.takeOver(ctx, h.x.ID, e.ref(), e.Copy.Hash)
		if err != nil {
			return err
		}
		if b == nil {
			continue
		}
		key := b.serviceID + b.hash
		g := byRelease[key]
		if g == nil {
			g = &group{b: b, groups: map[string][]*Episode{}, about: map[string]held{}}
			byRelease[key], order = g, append(order, key)
		}
		if g.groups[b.target] == nil {
			g.names = append(g.names, b.target)
		}
		g.groups[b.target], g.about[b.target] = append(g.groups[b.target], e), held{size: b.Size, parts: b.parts, sure: b.sure, named: b.named}
	}
	if len(order) == 0 {
		return nil
	}
	set, err := h.Settings(ctx)
	if err != nil {
		return err
	}
	h.t = &tools{set: set}
	for _, key := range order {
		g := byRelease[key]
		if err := h.place(ctx, g.b.candidate(), "", g.names, g.groups, g.about, g.b.added, event); err != nil {
			return err
		}
	}
	return nil
}

// demote keeps a copy that's being replaced as a backup, if it still works and is on another service.
// The new copy's service needs no backup any more. With ill, one that can't be read right now is kept too, along
// with what's known about that, because a pause isn't over yet and it may be fine after all.
func (s *Service) demote(ctx context.Context, tx execer, table, owner, id string, ref release.Ref, service string, keep, ill bool) error {
	where, args := owner+"=?", []any{id}
	if table == "episode_copies" {
		where, args = where+" AND season=? AND number=?", append(args, ref.Season, ref.Number)
	}
	var err error
	more, more2 := "", ""
	if table == "episode_copies" {
		more, more2 = ",parts,sure,named", ",parts,MIN(sure,1),named"
		where += " AND doubt=''" // what may be the wrong episode is no backup
	}
	fine := "AND health=''"
	if ill {
		fine, more, more2 = "", more+",health,trouble,since", more2+",health,trouble,since"
	}
	if keep || ill {
		_, err = tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO backups(title_id,season,number,service_id,service,hash,title,target,size,score,points,added,ok_at,looked_at,check_at,passes%s)
			SELECT %s,%d,%d,service_id,service,hash,title,target,size,score,points,added,ok_at,looked_at,check_at,passes%s FROM %s WHERE %s AND current=1 %s AND service_id<>'' AND service_id NOT IN (SELECT id FROM integrations WHERE type='usenet') AND service_id<>?
			ON CONFLICT(title_id,season,number,service_id) DO NOTHING`, more, owner, ref.Season, ref.Number, more2, table, where, fine), append(slices.Clone(args), service)...)
	}
	_, err1 := tx.ExecContext(ctx, "UPDATE "+table+" SET current=0 WHERE "+strings.TrimSuffix(where, " AND doubt=''"), args...)
	_, err2 := tx.ExecContext(ctx, "DELETE FROM backups WHERE title_id=? AND season=? AND number=? AND service_id=?", id, ref.Season, ref.Number, service)
	_, err3 := tx.ExecContext(ctx, "DELETE FROM backup_searches WHERE title_id=? AND season=?", id, ref.Season)
	return errors.Join(err, err1, err2, err3)
}

// keepsBackups reports whether the user wants any.
func (s *Service) keepsBackups(ctx context.Context) bool {
	set, err := s.healthSettings(ctx)
	return err == nil && set.Backups != noBackups
}

// LookForBackups goes through everything that lacks one, starting now.
func (s *Service) LookForBackups(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE backup_searches SET next_at=0"); err != nil {
		return err
	}
	return s.queue.Add(ctx, jobs.Job{Type: jobBackups, Key: jobBackups, Priority: 10})
}

// Cover says how much of the library has backups.
type Cover struct {
	Files    int       `json:"files"`
	Covered  int       `json:"covered"` // have at least one
	Missing  int       `json:"missing"` // of the backups wanted
	Services []Covered `json:"services"`
	Now      string    `json:"now"`    // what's being looked at
	Next     int64     `json:"next"`   // when the next search is due
	Shared   []string  `json:"shared"` // services that share one mount folder
	Possible bool      `json:"possible"`
	Trouble  []string  `json:"trouble"`
}

type Covered struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (s *Service) cover(ctx context.Context, mode string) (*Cover, error) {
	c := &Cover{Services: []Covered{}, Shared: []string{}, Trouble: []string{}}
	t, services, err := s.backupPlaces(ctx)
	if err != nil {
		return nil, err
	}
	c.Possible = len(services) > 1
	for _, d := range services {
		if len(t.shares(d.Type)) > 0 {
			c.Shared = append(c.Shared, d.Name)
		}
	}
	units, err := s.units(ctx)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, u := range units {
		for _, x := range u.slots {
			c.Files++
			if len(x.have) > 0 {
				c.Covered++
			}
			for id := range x.have {
				count[id]++
			}
		}
		if !c.Possible || mode == noBackups || !u.incomplete(services, mode) {
			continue
		}
		for _, d := range services {
			c.Missing += len(u.lacking(d.ID, mode))
		}
		if mode == oneBackup {
			c.Missing = c.Files - c.Covered
		}
		if c.Next == 0 || u.next < c.Next {
			c.Next = max(u.next, 1)
		}
		if u.note != "" && !slices.Contains(c.Trouble, u.note) && u.next > s.Now().Unix() {
			c.Trouble = append(c.Trouble, u.note)
		}
	}
	for _, d := range services {
		c.Services = append(c.Services, Covered{d.Name, count[d.ID]})
	}
	s.mu.Lock()
	c.Now = s.seek
	s.mu.Unlock()
	return c, nil
}
