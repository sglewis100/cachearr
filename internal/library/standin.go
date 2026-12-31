package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"syscall"
	"time"

	"cachearr/internal/events"
	"cachearr/internal/release"
	"cachearr/internal/remote"
	"cachearr/internal/timing"
)

// Backups that stand in while repairs are paused. The files they replace aren't blamed for anything: they're
// kept as backups, still in doubt, and read again like the rest once the pause is over.

const (
	movieStoodIn = "movie.stood_in"
	showStoodIn  = "show.stood_in"
	standInFor   = 2 * time.Minute // how long one round goes on with it. The rest waits for the next round.
)

// standIn switches what can't be read to a backup that plays. It returns how many movies and episodes that was.
func (p *patrol) standIn(ctx context.Context) (n int, _ error) {
	if !p.set.Repair || !p.Timing.On(timing.Standby) {
		return 0, nil
	}
	short, stop := context.WithTimeout(ctx, standInFor)
	defer stop()
	type unit struct {
		show   bool
		id     string
		season int
	}
	spare, seen, units := map[unit]bool{}, map[unit]bool{}, []unit{}
	for _, f := range p.spares {
		spare[unit{f.show, f.id, f.season}] = true
	}
	for _, f := range p.list {
		if u := (unit{f.show, f.id, f.season}); inDoubt(f.health) && spare[u] && !seen[u] {
			seen[u] = true
			units = append(units, u)
		}
	}
	// In any order, so that a few slow ones don't keep the rest waiting every time.
	rand.Shuffle(len(units), func(a, b int) { units[a], units[b] = units[b], units[a] })
	for _, u := range units {
		if short.Err() != nil {
			break
		}
		inner, done, ok := p.claimIdle(short, u.id)
		if !ok {
			continue
		}
		var got int
		var err error
		if u.show {
			got, err = p.standInShow(inner, u.id, u.season)
		} else {
			got, err = p.standInMovie(inner, u.id)
		}
		gone := inner.Err() != nil // time is up, or something else wants the title
		done()
		n += got
		var out *remote.Outage
		var no *Stop
		if err != nil && !gone && !errors.As(err, &out) && !errors.As(err, &no) && !errors.Is(err, ErrNotFound) {
			return n, err
		}
	}
	if n == 0 {
		return 0, ctx.Err()
	}
	text := "1 movie or episode plays from its backup now."
	if n > 1 {
		text = fmt.Sprintf("%d movies and episodes play from their backups now.", n)
	}
	_, err := p.db.ExecContext(ctx, "UPDATE settings SET value=json_set(value,'$.in',COALESCE(json_extract(value,'$.in'),0)+?) WHERE key='brake' AND json_extract(value,'$.on')", n)
	return n, errors.Join(err, events.Add(ctx, p.db, events.System, "health.stood_in", "", text))
}

func inDoubt(health string) bool { return health == suspect || health == broken }

func (p *patrol) standInMovie(ctx context.Context, id string) (int, error) {
	m, err := p.get(ctx, id)
	if err != nil {
		return 0, err
	}
	c, err := p.current(ctx, id)
	if err != nil || c == nil || !inDoubt(c.Health) {
		return 0, err
	}
	if on, _ := p.nowPlaying(ctx); moviePlaying(on, m) {
		return 0, nil
	}
	if ok, err := p.switchMovie(ctx, m, c.Hash, movieStoodIn); !ok || err != nil {
		return 0, err
	}
	return 1, nil
}

func (p *patrol) standInShow(ctx context.Context, id string, number int) (int, error) {
	x, err := p.show(ctx, id)
	if err != nil {
		return 0, err
	}
	all, err := p.episodes(ctx, id)
	if err != nil {
		return 0, err
	}
	i := slices.IndexFunc(all, func(x *Season) bool { return x.Number == number })
	if i < 0 {
		return 0, nil
	}
	h := &hunt{Service: p.Service, x: x, season: all[i], left: map[release.Ref]*Episode{}}
	on, _ := p.nowPlaying(ctx)
	for _, e := range h.season.Episodes {
		if e.link != "" && e.Copy != nil && inDoubt(e.Copy.Health) && !h.season.playing(on, e) {
			h.goal, h.left[e.ref()] = append(h.goal, e), e
		}
	}
	err = h.switchOver(ctx, showStoodIn)
	return len(h.goal) - len(h.left), err
}

// Decypharr remembers when it couldn't check a link, and refuses the file from then on, until it's restarted.
// A file that's really gone, or a service that's down, takes longer to fail.

const (
	stuckFiles = "stuck"
	instantly  = 250 * time.Millisecond
	stuckMin   = 3 // files, from more than one release
)

type forgetful struct{ root, name string }

func refused(err error, took time.Duration) bool {
	return errors.Is(err, syscall.EIO) && took < instantly
}

// note keeps track of what a mount refuses right away.
func (p *patrol) note(f *linked, err error, took time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.stuck, f.target)
	for _, m := range p.forgetful {
		if within(f.target, m.root) && refused(err, took) {
			p.stuck[f.target] = m.name
		}
	}
}

// saveStuck forgets files that are no longer in trouble, or no longer there.
func (p *patrol) saveStuck(ctx context.Context) error {
	keep := map[string]string{}
	for _, f := range p.all() {
		if name := p.stuck[f.target]; name != "" && inDoubt(f.health) {
			keep[f.target] = name
		}
	}
	p.stuck = keep
	return save(ctx, p.db, stuckFiles, keep)
}

// Stuck is a mount that refuses files without trying.
type Stuck struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
}

func stuckOn(stuck map[string]string, files []*linked) []Stuck {
	count, releases := map[string]int{}, map[string]map[string]bool{}
	for _, f := range files {
		name := stuck[f.target]
		if name == "" || !inDoubt(f.health) {
			continue
		}
		if count[name]++; releases[name] == nil {
			releases[name] = map[string]bool{}
		}
		releases[name][f.hash] = true
	}
	out := []Stuck{}
	for name, n := range count {
		if n >= stuckMin && len(releases[name]) > 1 {
			out = append(out, Stuck{name, n})
		}
	}
	slices.SortFunc(out, func(a, b Stuck) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func (s *Service) stuck(ctx context.Context, list []*linked) ([]Stuck, error) {
	kept := map[string]string{}
	if err := s.saved(ctx, stuckFiles, &kept); err != nil || len(kept) == 0 {
		return []Stuck{}, err
	}
	spares, err := s.spareFiles(ctx)
	return stuckOn(kept, slices.Concat(list, spares)), err
}

// advice is the same in a sentence, for a notification.
func (p *patrol) advice() string {
	out := ""
	for _, x := range stuckOn(p.stuck, p.all()) {
		out += " Restarting " + x.Name + " may be all it takes."
	}
	return out
}
