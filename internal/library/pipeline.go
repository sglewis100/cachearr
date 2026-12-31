package library

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/files"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/naming"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

const (
	tries      = 3   // cached releases to try in one search
	betterBy   = 10  // points a new release must gain before it replaces a working one
	keepListed = 100 // results to keep, and half as many from Usenet, where the same is often posted many times
)

type candidate struct {
	lacks   string // the wanted episodes its files turned out not to have
	r       adapter.Release
	v       release.Verdict
	service *integrations.Ready
	untried []*integrations.Ready // where it may be cached, but only adding it will tell
	score   int
	size    int64         // of the whole release, where it's cached
	capped  bool          // a limit set for the service rules it out
	refs    []release.Ref // the episodes in it, for shows
	tried   bool
	gain    int // points it gets once it turns out to be cached somewhere

	from    adapter.IndexerService // for a Usenet release, who has its file
	unasked bool                   // a Usenet release that wasn't looked up
	looked  bool                   // whether a mount was asked if it has it
	have    bool                   // it does
	last    bool                   // only for when nothing cached will do
	files   []adapter.File         // as the service's cache lists them
	extent  string                 // how much of a show it has, by its name
	seasons []int                  // that it has whole
	split   map[release.Ref]int    // how many files make up an episode, where it's more than one
	nofile  string                 // why its file couldn't be downloaded
}

// sort notes which episodes a release has, now that its files are known.
func (c *candidate) sort(x *release.Sorted) {
	c.refs, c.split = nil, map[release.Ref]int{}
	for r := range x.Files {
		c.refs = append(c.refs, r)
	}
	for r, list := range x.Parts {
		c.split[r] = len(list)
	}
}

// tools are the services one search needs.
type tools struct {
	set      Settings
	indexers []integrations.Ready
	mounts   []adapter.Mounter
	debrids  []integrations.Ready // those that can be asked what they have cached
	blind    []integrations.Ready // those that can't
	wanted   string               // the episodes being looked for, for releases set aside for some episodes only
	failure  error                // why none of the first kind could be asked
	chosen   bool                 // a person chose the release, whatever happened to it before
	pick     string               // the hash of the one release a person asked for
	grabbed  int                  // NZB files downloaded so far
	own      *integrations.Ready  // the person's own Usenet provider
	nofile   string               // why the last file for it couldn't be downloaded
}

func (s *Service) tools(ctx context.Context) (*tools, error) {
	return s.toolsFor(ctx, s.Missing)
}

func (s *Service) toolsFor(ctx context.Context, lacking func(context.Context) (string, error)) (*tools, error) {
	if msg, err := lacking(ctx); err != nil || msg != "" {
		if err != nil {
			return nil, err
		}
		return nil, &Stop{msg}
	}
	t := &tools{}
	var err error
	if err = s.countServices(ctx); err != nil {
		return nil, err
	}
	if t.set, err = s.Settings(ctx); err != nil {
		return nil, err
	}
	if t.indexers, err = s.conn.Ready(ctx, adapter.Indexer); err != nil {
		return nil, err
	}
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
	if err != nil {
		return nil, err
	}
	for _, m := range mounts {
		if x, ok := m.Service.(adapter.Mounter); ok {
			t.mounts = append(t.mounts, x)
		}
	}
	all, err := s.conn.Ready(ctx, adapter.Debrid)
	t.addOwn(all)
	for _, d := range all {
		if t.mountFor(d.Type) == nil && t.usenetFor(&d) == nil {
			continue
		}
		if _, ok := d.Service.(adapter.CacheChecker); ok {
			t.debrids = append(t.debrids, d)
		} else {
			t.blind = append(t.blind, d)
		}
	}
	if len(t.debrids)+len(t.blind) == 0 && t.own == nil || len(t.indexers) == 0 {
		return nil, &Stop{"Some services aren't set up. Check the Services page."}
	}
	return t, err
}

// note shows progress on the movie's page.
func (s *Service) note(ctx context.Context, id, text string) {
	s.db.ExecContext(ctx, "UPDATE movies SET status='working', note=? WHERE id=?", text, id)
	s.hub.Publish(Topic)
}

// settle ends a search that didn't change the linked file.
func (s *Service) settle(ctx context.Context, m *Movie, note string, next time.Duration, miss bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	status, n, now := "wanted", 0, s.Now()
	if m.link != "" {
		status = "available"
	}
	if miss {
		n = 1
	}
	_, err := s.db.ExecContext(ctx, "UPDATE movies SET status=?, note=?, misses=misses+?, next_at=? WHERE id=?",
		status, note, n, now.Add(next).Unix(), m.ID)
	s.hub.Publish(Topic)
	return err
}

func (s *Service) search(ctx context.Context, q request) error {
	if q.Actor != "" {
		s.quiet(q.ID) // what the last search for backups found
	}
	count, y := counting(ctx)
	count, bad := collecting(count)
	err := s.searchMovie(count, q)
	var title, note string
	if y.goal > 0 && s.db.QueryRowContext(ctx, "SELECT json_extract(data,'$.title'),note FROM movies WHERE id=?", q.ID).Scan(&title, &note) == nil {
		bad.write(ctx, s, q.ID, title)
		y.note = note
		y.report(ctx, s.log, title, q.Actor != "", err)
	}
	if err != nil {
		return err
	}
	return s.alsoBackups(ctx, lookRequest{ID: q.ID, Season: anySeason, Fresh: q.Actor == "" && !q.Repair}, q.Actor != "")
}

func (s *Service) searchMovie(ctx context.Context, q request) error {
	ctx, done, err := s.claim(ctx, q.ID, false)
	if err != nil {
		return err
	}
	defer done()
	m, err := s.get(ctx, q.ID)
	if err != nil {
		return err
	}
	if q.Fix != "" {
		if err := s.examine(ctx, q.Actor, m.ID, 0, 0, q.Fix); err != nil {
			return s.ended(ctx, m, err)
		}
		q.Repair = true
	}
	if q.Repair {
		c, err := s.current(ctx, m.ID)
		if err != nil || c == nil || !c.bad() { // it works again, or was replaced
			return err
		}
		if done, err := s.switchMovie(ctx, m, c.Hash, "movie.switched"); done || err != nil {
			return s.ended(ctx, m, err)
		}
	} else if !q.Manual {
		if m.link != "" || m.Status == "skipped" {
			return nil
		}
		set, err := s.Settings(ctx)
		if err != nil {
			return err
		}
		if status, note, next := s.plan(&m.Info, set); status == "waiting" {
			_, err := s.db.ExecContext(ctx, "UPDATE movies SET status=?, note=?, next_at=? WHERE id=?", status, note, next, m.ID)
			s.hub.Publish(Topic)
			return err
		}
	}
	if q.Hash == "" && !q.Repair {
		if wait, err := s.stillComing(ctx, m); wait || err != nil {
			return s.ended(ctx, m, err)
		}
	}
	return s.ended(ctx, m, s.run(ctx, m, q))
}

func (c *Copy) bad() bool { return c.Health == broken || c.Health == wrong }

// ended explains a search that couldn't finish.
func (s *Service) ended(ctx context.Context, m *Movie, err error) error {
	var stop *Stop
	var out *remote.Outage
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.Canceled): // Cachearr is stopping, and picks this up at the next start
		return ctx.Err()
	case errors.As(err, &stop):
		return s.settle(ctx, m, stop.Message, time.Hour, false)
	case errors.As(err, &out): // nobody's fault, so it isn't counted as a miss
		if m.link != "" { // it already has a file, so nothing is retried by itself
			return s.settle(ctx, m, out.Message+" The current file stays as it is. Try again in 15 minutes.", 0, false)
		}
		if out.Late {
			return s.settle(ctx, m, out.Message+checksOften, lookAgain, false)
		}
		return s.settle(ctx, m, out.Message+" Cachearr will try again in 15 minutes.", 15*time.Minute, false)
	}
	s.settle(ctx, m, "Something went wrong. Cachearr will try again soon.", 15*time.Minute, false)
	return err
}

func (s *Service) run(ctx context.Context, m *Movie, q request) error {
	t, err := s.tools(ctx)
	if err != nil {
		return err
	}
	t.pick = q.Hash
	profile, _, err := s.findProfile(ctx, m.Profile)
	if err != nil {
		return err
	}
	s.note(ctx, m.ID, "Searching your indexers.")
	tell(ctx, func(y *tally) { y.goal = 1 })
	var list []*candidate
	for n, name := range append([]string{m.Info.Title}, release.OtherNames(m.Info.Title, m.Info.Aliases)...) {
		// Its other names are only worth a search when nothing suitable is ready yet.
		if n > 0 && (q.Upgrade || slices.ContainsFunc(list, func(c *candidate) bool {
			return q.Hash == "" && c.ready() && c.v.Rejected == "" || q.Hash != "" && c.r.Hash == q.Hash
		})) {
			break
		}
		if n > 0 {
			s.note(ctx, m.ID, "Searching as "+name+".")
		}
		fresh, err := s.find(ctx, t, m, name, profile)
		if err != nil {
			return err
		}
		fresh = slices.DeleteFunc(fresh, func(c *candidate) bool { return slices.ContainsFunc(list, c.same) })
		if len(fresh) > 0 {
			s.note(ctx, m.ID, "Checking what's cached.")
		}
		if err := s.checkCache(ctx, t, fresh, func(c *candidate, files []adapter.File) string {
			_, why := s.movieFile(ctx, m, files, c.r.Title)
			return why
		}); err != nil {
			return err
		}
		list = append(list, fresh...)
	}
	wrongs, err := s.wrongs(ctx, m.ID)
	if err != nil {
		return err
	}
	for _, c := range list { // now that every hash is known
		if wrongs[release.Ref{}][c.r.Hash] && c.v.Rejected == "" {
			c.v.Rejected = reported
		}
	}
	sortCandidates(list)
	// Only a search that got this far counts as one, whatever comes of it.
	if _, err := s.db.ExecContext(ctx, "UPDATE movies SET searched_at=? WHERE id=?", s.Now().Unix(), m.ID); err != nil {
		return err
	}
	defer func() { // saved last, so it includes why any attempt failed
		if err := s.saveResults(context.WithoutCancel(ctx), t, m.ID, list); err != nil {
			s.log.Error("could not save search results", "error", err)
		}
	}()
	current, err := s.current(ctx, m.ID)
	if err != nil {
		return err
	}
	// A person may pick a release the rules turned down, as long as it's cached.
	usable := []*candidate{}
	for _, c := range list {
		if c.ready() && (q.Hash == "" && c.v.Rejected == "" || q.Hash != "" && c.r.Hash == q.Hash) {
			usable = append(usable, c)
		}
	}
	if q.Hash == "" {
		s.there(ctx, t, usable)
	}
	slices.SortStableFunc(usable, func(a, b *candidate) int { return b.order() - a.order() })
	if q.Hash != "" {
		if len(usable) == 0 {
			return &Stop{"That release is no longer cached."}
		}
	} else if works := current != nil && current.Health != wrong && files.Prove(ctx, m.link) == nil; !works && q.Upgrade {
		return &remote.Outage{Message: "The current file can't be read right now."} // the health checks see to that
	} else if works {
		had, enough := len(usable), worth(current, &m.Info, profile, s.held(current))+betterBy
		usable = slices.DeleteFunc(usable, func(c *candidate) bool { return c.r.Hash == current.Hash || c.last || c.hope() < enough })
		if len(usable) == 0 {
			note := "Nothing found is clearly better than the current file."
			if had == 0 && !current.Manual && release.Judge(adapter.Release{Title: current.Title, Size: current.Size}, &m.Info, profile, []string{"en"}).Blocked {
				note = "The current file is blocked by this movie's quality profile. It stays until something else suitable is cached."
			}
			return s.settle(ctx, m, note, 0, false)
		}
	}
	if q.Hash == "" && current != nil && !current.bad() && len(usable) > 0 && s.holdMovie(ctx, m, q) {
		return errPlaying
	}
	if err := forget(ctx, s.db, m.ID, aMovie); err != nil {
		return err
	}
	fails, misses, failed := 0, 0, 0
	var coming *candidate
	var trouble, wait *remote.Outage
	for n := 0; n < len(usable) && fails < tries; {
		c := usable[n]
		if !c.ready() || c.service == nil && misses >= t.budget() || coming != nil && t.slow(c) {
			n++
			continue
		}
		guess := c.guess()
		if guess {
			s.note(ctx, m.ID, "Trying a release on "+c.service.Name+".")
		} else {
			s.note(ctx, m.ID, "Getting it ready on "+c.service.Name+".")
		}
		err := s.take(ctx, t, m, c, q)
		if err == nil {
			return nil
		}
		if guess {
			errors.As(err, &trouble)
			if handled, err := s.guessed(ctx, c, err, list); err != nil && handled {
				return err
			} else if handled {
				misses++
				continue // the same release may be left to try elsewhere
			}
		}
		if late(err, &wait) {
			n++
			if coming == nil {
				coming = c
			}
			continue
		}
		rejected := c.v.Rejected
		if err := s.failed(ctx, c, err, m.ID, m.Info.Title); err != nil {
			return err
		}
		if c.elsewhere(guess, err, rejected) {
			misses++
			continue
		}
		n, fails, failed = n+1, fails+1, failed+1
	}
	if coming != nil {
		if m.link == "" {
			if err := s.await(ctx, s.db, t, m.ID, aMovie, coming); err != nil {
				return err
			}
		}
		return wait
	}
	if trouble == nil {
		errors.As(t.failure, &trouble)
	}
	if trouble != nil && failed == 0 {
		return trouble
	}
	if q.Hash != "" {
		if usable[0].service == nil {
			return &Stop{"That release isn't cached, so nothing changed."}
		}
		return &Stop{"That release didn't work, so nothing changed. " + usable[0].v.Rejected}
	}
	left := slices.ContainsFunc(usable, func(c *candidate) bool { return c.service == nil && len(c.untried) > 0 })
	note := "Nothing found yet."
	switch ok := slices.IndexFunc(list, func(c *candidate) bool { return c.v.Rejected == "" }); {
	case t.nofile != "":
		note = t.nofile
	case ok < 0 && slices.ContainsFunc(list, func(c *candidate) bool { return c.capped }):
		note = overLimits
	case failed > 0:
		note = "The releases found didn't work."
	case left:
		note = "None of the releases tried so far are cached."
	case ok >= 0:
		note = "Releases exist, but none are cached yet."
	case slices.ContainsFunc(list, func(c *candidate) bool { return c.v.Blocked }):
		note = "The only suitable releases are blocked by this movie's quality profile."
	case len(list) > 0:
		note = "No suitable release found yet."
	}
	if current != nil && current.bad() {
		if m.Misses == 0 {
			if err := events.AddFor(ctx, s.db, m.ID, events.System, "movie.repair_failed", m.Info.Title, note); err != nil {
				return err
			}
		}
		return s.settle(ctx, m, note+" The current file stays until there's a replacement. Cachearr will keep looking.", 0, true)
	}
	if m.link != "" {
		return s.settle(ctx, m, note+" The current file stays as it is.", 0, false)
	}
	pause := s.pause(m)
	if left { // the rest get their turn soon
		pause = min(pause, time.Hour)
	}
	if m.Misses == severalMisses-1 {
		if err := events.AddFor(ctx, s.db, m.ID, events.System, "movie.not_found", m.Info.Title, note); err != nil {
			return err
		}
	}
	return s.settle(ctx, m, note+" Cachearr will keep looking.", pause, true)
}

// mountTrouble says why a file that can't be read isn't its release's fault, or "" if it may well be.
func (s *Service) mountTrouble(ctx context.Context, c *candidate) (string, error) {
	p, err := s.newPatrol(ctx)
	if err != nil {
		return "", err
	}
	text := p.findTrouble(ctx, &linked{serviceID: c.service.ID, service: c.service.Name, hash: c.r.Hash})
	return text, ctx.Err()
}

// severalMisses is when a search that finds nothing becomes worth telling someone about.
const severalMisses = 3

// failed keeps a release that didn't work from being tried again soon. Any other trouble is passed on.
func (s *Service) failed(ctx context.Context, c *candidate, err error, id, title string) error {
	var no *adapter.Refused
	if !errors.As(err, &no) {
		return err
	}
	c.v.Rejected = no.Message
	s.log.Info("a release didn't work", "title", title, "release", c.r.Title, "service", c.service.Name, "reason", no.Message)
	if no.Limit {
		c.capped = c.nofile == ""
		return nil
	}
	if no.Passing {
		return s.skipped(ctx, id, title, c.r.Title, no.Message)
	}
	if no.Broken {
		// A full cache or a mount in trouble makes good releases look bad, so other files are tried first.
		if text, err := s.mountTrouble(ctx, c); err != nil {
			return err
		} else if text != "" {
			return &remote.Outage{Message: text}
		}
		if err := s.strike(ctx, s.db, c.service.Type, c.r.Hash, c.r.Title, no.Message, false, s.Now()); err != nil {
			return err
		}
		return s.skipped(ctx, id, title, c.r.Title, no.Message)
	}
	until := s.Now().Add(24 * time.Hour).Unix()
	if no.Days > 0 {
		until = s.Now().AddDate(0, 0, no.Days).Unix()
	}
	if no.Forever {
		until = 0
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO avoid(service,hash,until,reason,title,wanted) VALUES(?,?,?,?,?,?) ON CONFLICT DO UPDATE SET wanted=CASE WHEN until=0 OR strikes>0 THEN '' ELSE excluded.wanted END, until=CASE WHEN until=0 THEN 0 ELSE excluded.until END, reason=excluded.reason, title=excluded.title",
		c.service.Type, c.r.Hash, until, no.Message, c.r.Title, c.lacks); err != nil {
		return err
	}
	if no.Forever {
		if err := events.Add(ctx, s.db, events.System, "release.blocked", c.r.Title, no.Message); err != nil {
			return err
		}
	}
	return s.skipped(ctx, id, title, c.r.Title, no.Message)
}

// worth scores the current file by today's preferences, which may have changed since it was linked.
func worth(c *Copy, m *adapter.Movie, p release.Profile, held int) int {
	v := release.Judge(adapter.Release{Title: c.Title, Size: c.Size}, m, p, []string{"en"})
	if v.Rejected != "" && c.Manual {
		return 100 // the person chose it knowingly
	}
	return v.Score() + held
}

// pause spaces out searches: often for new movies, rarely for old ones that keep missing.
func (s *Service) pause(m *Movie) time.Duration {
	age := 365 * 24 * time.Hour
	if t, err := time.Parse(day, ready(&m.Info, "digital")); err == nil {
		age = s.Now().Sub(t)
	}
	switch {
	case age < 14*24*time.Hour:
		return s.Timing.For(timing.Movie1)
	case age < 90*24*time.Hour:
		return s.Timing.For(timing.Movie2)
	}
	return time.Duration(min(m.Misses+1, s.Timing.Number(timing.Longest))) * 24 * time.Hour
}

// same reports whether another candidate is this very release.
func (c *candidate) same(o *candidate) bool {
	if c.r.Usenet {
		return o.r.Source == c.r.Source
	}
	return o.r.Hash == c.r.Hash && (c.r.Hash != "" || o.r.Title == c.r.Title)
}

// find searches for a movie by one of its names.
func (s *Service) find(ctx context.Context, t *tools, m *Movie, name string, p release.Profile) ([]*candidate, error) {
	as := m.Info
	as.Title = name
	return s.gather(ctx, t, func(x adapter.IndexerService) ([]adapter.Release, error) {
		return x.SearchMovie(ctx, &as, t.usenet())
	},
		func(r adapter.Release) *candidate {
			return &candidate{r: r, v: release.Judge(r, &m.Info, p, []string{"en"})}
		})
}

// gather asks every indexer and judges what they offer.
func (s *Service) gather(ctx context.Context, t *tools, ask func(adapter.IndexerService) ([]adapter.Release, error), judge func(adapter.Release) *candidate) ([]*candidate, error) {
	var found []*candidate
	var failure error
	worked := false
	// Each can take a while, so they all search at the same time.
	type answer struct {
		svc  adapter.IndexerService
		rs   []adapter.Release
		err  error
		name string
		took time.Duration
	}
	defer clock(ctx, func(y *tally) *time.Duration { return &y.indexers })()
	answers := make([]answer, len(t.indexers))
	var asked sync.WaitGroup
	for n, ix := range t.indexers {
		if svc, ok := ix.Service.(adapter.IndexerService); ok {
			asked.Go(func() {
				start := time.Now()
				rs, err := ask(svc)
				answers[n] = answer{svc, rs, err, ix.Name, time.Since(start)}
			})
		}
	}
	asked.Wait()
	for _, a := range answers {
		svc, rs := a.svc, a.rs
		if svc == nil {
			continue
		}
		s.heard(ctx, "an indexer", a.name, a.took, a.err)
		if a.err != nil {
			failure = a.err
			continue
		}
		worked = true
		var mine []*candidate
		for _, r := range rs {
			if len(r.Title) > 500 { // no release has such a name, and it couldn't be a folder either
				continue
			}
			c := judge(r)
			c.from = svc
			mine = append(mine, c)
		}
		slices.SortStableFunc(mine, func(a, b *candidate) int { return b.v.Score() - a.v.Score() })
		// Ask for the hash only where it's missing and the release is otherwise wanted,
		// or blocked by preference, since a person may still choose it.
		var wg sync.WaitGroup
		slots, left := make(chan struct{}, 5), 40
		for _, c := range mine {
			if c.r.Usenet || c.r.Hash != "" || c.v.Rejected != "" && !c.v.Blocked || left == 0 {
				continue
			}
			left--
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				svc.Resolve(ctx, &c.r) // a failure leaves it without a hash, handled below
			})
		}
		wg.Wait()
		found = append(found, mine...)
	}
	if !worked && failure != nil {
		return nil, failure
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// The same torrent often comes from several indexers.
	seen := map[string]bool{}
	return slices.DeleteFunc(found, func(c *candidate) bool {
		if c.v.Rejected == "" && c.r.Hash == "" && !c.r.Usenet {
			c.v.Rejected = "The indexer didn't provide its details."
		}
		dup := c.r.Hash != "" && seen[c.r.Hash]
		seen[c.r.Hash] = true
		return dup
	}), nil
}

// uncached outweighs every other factor together, so a release that can't play yet is always below zero.
const uncached = -100

// checkCache finds out where each release is cached. Fits says what is wrong with its files, if anything.
func (s *Service) checkCache(ctx context.Context, t *tools, list []*candidate, fits func(*candidate, []adapter.File) string) error {
	defer clock(ctx, func(y *tally) *time.Duration { return &y.cache })()
	defer tell(ctx, func(y *tally) {
		y.found += len(list)
		for _, c := range list {
			if c.v.Rejected == "" && c.ready() {
				y.cached++
			}
		}
	})
	var hashes []string
	for _, c := range list {
		c.score = c.v.Score()
		if c.r.Hash != "" && !c.r.Usenet && !release.IsNZB(c.r.Hash) {
			hashes = append(hashes, c.r.Hash)
		}
	}
	if len(hashes) == 0 && !t.usenet() {
		return nil
	}
	count := map[*candidate]int{}
	why := map[*candidate]string{} // what's wrong with it where it is cached
	checked := 0
	var failure error
	rooms := map[string]*allowance{}
	for n := range t.debrids {
		room, err := s.allowance(ctx, &t.debrids[n])
		if err != nil {
			return err
		}
		rooms[t.debrids[n].ID] = room
	}
	mark := func(c *candidate, d *integrations.Ready, x adapter.Cached, avoid map[string]avoided) {
		c.size = max(c.size, x.Size)
		if len(x.Files) > 0 {
			c.files = x.Files
		}
		no, bad := avoid[c.r.Hash]
		if bad && no.forever {
			why[c] = no.why
			return
		}
		if no := rooms[d.ID].over(c.bytes()); no != "" && !rooms[d.ID].held[c.r.Hash] {
			why[c], c.capped = no, c.v.Rejected == ""
			return
		}
		if c.service == nil {
			c.service = d
		}
		switch {
		case c.v.Rejected != "":
		case bad:
			why[c] = no.why
		default:
			if len(x.Files) > 0 {
				c.v.Rejected = fits(c, x.Files)
			}
			if c.v.Rejected == "" {
				count[c]++
			}
		}
	}
	for n := range t.debrids {
		d := &t.debrids[n]
		if t.mountFor(d.Type) == nil || len(hashes) == 0 { // for Usenet only
			checked++
			continue
		}
		start := time.Now()
		have, err := d.Service.(adapter.CacheChecker).Cached(ctx, hashes)
		s.heard(ctx, "a debrid service", d.Name, time.Since(start), err)
		if err != nil {
			failure = err
			continue
		}
		checked++
		avoid, err := s.avoided(ctx, t, d.Type)
		if err != nil {
			return err
		}
		for _, c := range list {
			if x, ok := have[c.r.Hash]; ok {
				mark(c, d, x, avoid)
			}
		}
	}
	if err := s.checkUsenet(ctx, t, list, func(c *candidate, d *integrations.Ready, x *adapter.Cached, avoid map[string]avoided) {
		mark(c, d, *x, avoid)
	}); err != nil {
		return err
	}
	if checked == 0 && failure != nil {
		if len(t.blind) == 0 && t.own == nil {
			return failure
		}
		t.failure = failure
	}
	for n := range t.blind {
		d := &t.blind[n]
		avoid, err := s.avoided(ctx, t, d.Type)
		if err != nil {
			return err
		}
		room, err := s.allowance(ctx, d)
		if err != nil {
			return err
		}
		for _, c := range list {
			if c.r.Hash == "" || release.IsNZB(c.r.Hash) || count[c] > 0 {
				continue
			}
			if no := room.over(c.bytes()); no != "" && !room.held[c.r.Hash] {
				why[c], c.capped = no, c.v.Rejected == ""
				continue
			}
			if no, bad := avoid[c.r.Hash]; !bad {
				c.untried = append(c.untried, d)
			} else if no.why != notCached && why[c] == "" {
				why[c] = no.why
			}
		}
	}
	if err := s.offerOwn(ctx, t, list, func(c *candidate) bool { return count[c] > 0 }); err != nil {
		return err
	}
	for c, no := range why {
		switch {
		case c.service != nil && c.service == t.own:
		case count[c] > 0:
		case len(c.untried) > 0: // it failed on one service, but another may do
			c.service = nil
		case c.v.Rejected == "":
			c.v.Rejected = no
		}
	}
	for c, n := range count {
		c.v.Points = append(c.v.Points, s.cachedOn(n))
		c.score = c.v.Score()
	}
	for _, c := range list {
		if c.service != nil || c.v.Rejected != "" {
			continue
		}
		c.gain = s.gain(1)
		p := release.Point{Label: availability, Value: "Not cached", Got: uncached, Max: 7}
		if c.unasked {
			p.Value, p.Got = "Usenet, not looked up yet", 0
		} else if len(c.untried) > 0 {
			p.Value, p.Got = "Not tried on "+names(c.untried)+" yet", 0
		} else if checked < len(t.debrids) { // it may be cached on the service that didn't answer
			p.Value, p.Got = "Couldn't check every service", 0
		}
		c.v.Points = append(c.v.Points, p)
		c.score = c.v.Score()
	}
	return nil
}

type avoided struct {
	why     string
	forever bool
}

// avoided lists the releases not to use on a service. One whose files are broken on another service
// is left out as well if both come through the same mount: it has only one path there.
func (s *Service) avoided(ctx context.Context, t *tools, service string) (map[string]avoided, error) {
	out := map[string]avoided{}
	now := s.Now()
	read := func(own bool, q string, args ...any) error {
		rows, err := s.db.QueryContext(ctx, q, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var h, wanted string
			var a avoided
			if err := rows.Scan(&h, &a.why, &a.forever, &wanted); err != nil {
				return err
			}
			if wanted != "" && !covers(wanted, t.wanted) { // it may have what's needed now
				continue
			}
			a.forever = a.forever && own
			if old, ok := out[h]; !ok || a.forever && !old.forever {
				out[h] = a
			}
		}
		return rows.Err()
	}
	if err := read(true, "SELECT hash,reason,until=0,wanted FROM avoid WHERE service IN (?,?) AND (until=0 OR until>?)", service, everywhere, now.Unix()); err != nil {
		return nil, err
	}
	for _, other := range t.shares(service) {
		if err := read(false, "SELECT hash,reason,0,wanted FROM avoid WHERE service=? AND strikes>0 AND (until>? OR struck_at>?)", other, now.Unix(), now.AddDate(0, 0, -1).Unix()); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// covers reports whether a list of episodes made by part holds all of another such list.
func covers(list, wanted string) bool {
	for _, w := range strings.Fields(wanted) {
		if !strings.Contains(list, " "+w+" ") {
			return false
		}
	}
	return strings.TrimSpace(wanted) != ""
}

// sortCandidates puts usable releases first, then uncached ones, then rejected ones.
func sortCandidates(list []*candidate) {
	rank := func(c *candidate) int {
		switch {
		case c.v.Rejected != "":
			return 2
		case c.service != nil:
			return 0
		}
		return 1
	}
	slices.SortStableFunc(list, func(a, b *candidate) int {
		if x := rank(a) - rank(b); x != 0 {
			return x
		}
		if a.score != b.score { // an uncached release is far below an untried one
			return b.score - a.score
		}
		return b.r.Seeders - a.r.Seeders
	})
}

func listed[T any](list []T, usenet func(T) bool) (out []T) {
	torrents, posts := 0, 0
	for _, x := range list {
		n, most := &torrents, keepListed
		if usenet(x) {
			n, most = &posts, keepListed/2
		}
		if *n++; *n <= most {
			out = append(out, x)
		}
	}
	return
}

// waits says where a release may still turn out to be, or "".
func (c *candidate) waits(t *tools) string {
	switch {
	case c.v.Rejected != "" || c.r.Hash != "" && c.service != nil:
	case t.own != nil && c.service == t.own:
		return t.own.Name
	case c.unasked:
		for n := range t.debrids {
			if t.usenetFor(&t.debrids[n]) != nil {
				return t.debrids[n].Name
			}
		}
	}
	return names(c.untried)
}

func (s *Service) saveResults(ctx context.Context, t *tools, id string, list []*candidate) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM results WHERE movie_id=?", id); err != nil {
		return err
	}
	for n, c := range listed(list, func(c *candidate) bool { return c.r.Usenet }) {
		points, _ := json.Marshal(append([]release.Point{}, c.v.Points...))
		service := ""
		if c.service != nil && c.r.Hash != "" {
			service = c.service.Name
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO results(movie_id,place,hash,title,indexer,size,score,points,service,reason,untried) SELECT ?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM movies WHERE id=?)",
			id, n, c.r.Hash, c.r.Title, c.r.Indexer, c.r.Size, c.score, string(points), service, c.v.Rejected, c.waits(t), id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(Topic)
	return nil
}

// take adds a cached release, proves that it plays, and only then links it.
func (s *Service) take(ctx context.Context, t *tools, m *Movie, c *candidate, q request) error {
	tell(ctx, func(y *tally) { y.tried++ })
	defer clock(ctx, func(y *tally) *time.Duration { return &y.ready })()
	dir, list, added, err := s.obtain(ctx, t, c)
	if err != nil {
		return err
	}
	f, why := s.movieFile(ctx, m, list, c.r.Title)
	if why != "" {
		return &adapter.Refused{Message: why}
	}
	target, size := filepath.Join(dir, f.Name), f.Size
	if err := prove(ctx, target, c.usenet()); err != nil {
		return err
	}
	if q.Hash == "" {
		if _, err := s.listen(ctx, target, m.Info.Language); err != nil {
			return err
		}
	}
	event := "movie.linked"
	if !q.Anyway && !q.Repair {
		if old, err := s.current(ctx, m.ID); err != nil {
			return err
		} else if old != nil && !old.bad() && files.Prove(ctx, m.link) == nil {
			if s.holdMovie(ctx, m, q) { // it may have been started in the meantime
				return errPlaying
			}
			if q.Hash == "" {
				event = "movie.upgraded"
			}
		}
	}
	return s.place(ctx, t, m, c, target, size, added, q, event)
}

// place links a file that was just proven, and records it.
func (s *Service) place(ctx context.Context, t *tools, m *Movie, c *candidate, target string, size int64, added bool, q request, event string) error {
	keep := s.keepsBackups(ctx)
	// From here on, finish even if the movie is being removed: a half-made link would be left behind.
	outer := ctx
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer stop()
	if outer.Err() != nil {
		return outer.Err()
	}
	old := m.link
	before, err := s.current(ctx, m.ID)
	if err != nil {
		return err
	}
	if err := s.link(ctx, t.set, m, target, &fileFacts{c.r.Title, target, c.service.Name, false}, before.facts()); err != nil {
		return err
	}
	points, _ := json.Marshal(append([]release.Point{}, c.v.Points...))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.demote(ctx, tx, "copies", "movie_id", m.ID, release.Ref{}, c.service.ID, keep, event == movieStoodIn); err != nil {
		return err
	}
	now := s.Now().Unix()
	if _, err := tx.ExecContext(ctx, "INSERT INTO copies(movie_id,service_id,service,hash,title,target,size,score,points,manual,added,linked_at,ok_at,looked_at,check_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
		m.ID, c.service.ID, c.service.Name, c.r.Hash, c.r.Title, target, size, c.score, string(points), q.Hash != "", added, now, now, now, now+24*3600); err != nil {
		return err
	}
	if event == "movie.switched" || event == movieStoodIn { // it came in as a backup before
		size = 0
	}
	if err := arrive(ctx, tx, now, false, m.ID, release.Ref{}, false, size); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE movies SET wanted=1, status='available', note='', misses=0, searched_at=?, next_at=0, folder=?, link=? WHERE id=?", now, m.folder, m.link, m.ID); err != nil {
		return err
	}
	actor := events.System
	if q.Hash != "" { // chosen knowingly, whatever was said about it before
		if err := pardon(ctx, tx, c.r.Hash, m.ID, release.Ref{}); err != nil {
			return err
		}
		actor = q.Actor
	}
	if err := events.AddFor(ctx, tx, m.ID, actor, event, m.Info.Title, c.r.Title+" on "+c.service.Name); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tell(ctx, func(y *tally) { y.linked = 1 })
	s.recounted(ctx, m.ID)
	if old != "" && old != m.link { // the file format changed, or something else its name says
		follow(old, m.link)
		if err := files.Unlink(old); err != nil {
			s.log.Error("could not remove the old link", "path", old, "error", err)
		}
	}
	if before != nil && before.Title != c.r.Title {
		s.dropSubtitles(ctx, m.link)
	}
	s.hub.Publish(Topic)
	s.hub.Publish(HealthTopic)
	s.dress(outer, m)
	s.tell(outer, m.ID, m.folder)
	return nil
}

// obtain adds a release if it isn't there yet, and lists its files once they show up.
func (s *Service) obtain(ctx context.Context, t *tools, c *candidate) (dir string, list []adapter.File, added bool, err error) {
	mount := t.reach(c.service.Type, c.r.Hash)
	if m := t.usenetOn(c.service.Type); c.r.Usenet && m != nil { // its hash may not be known yet
		mount = m
	}
	if mount == nil {
		err = &remote.Outage{Message: "No mount can add this release to " + c.service.Name + " any more."}
		return
	}
	if m, ok := mount.(adapter.UsenetMount); ok && (release.IsNZB(c.r.Hash) || c.r.Usenet) {
		return s.obtainUsenet(ctx, t, m, c)
	}
	if dir, err = mount.Find(ctx, c.r.Hash, c.r.Title, true); err != nil {
		return
	}
	if x, ok := mount.(adapter.Locator); ok && dir != "" && t.joint(c.service.Type) {
		// It's there already, maybe through another service, as a backup is.
		_, on, err := x.Locate(ctx, c.r.Hash, c.r.Title)
		if err != nil {
			return "", nil, false, err
		}
		for _, list := range [][]integrations.Ready{t.debrids, t.blind} {
			for n := range list {
				if list[n].Type == on && on != c.service.Type {
					c.service, c.untried = &list[n], nil
					c.available(s.cachedOn(1))
				}
			}
		}
	}
	if added = dir == ""; added {
		if err = s.allowed(ctx, c); err != nil {
			return
		}
		if err = mount.Add(ctx, c.service.Type, c.r.Hash, c.r.Title); err != nil {
			var no *adapter.Refused
			if errors.As(err, &no) { // the mount may not say which service it was
				x := *no
				x.Message = strings.Replace(x.Message, "The debrid service", c.service.Name, 1)
				err = &x
			}
			return
		}
		if err = s.count(ctx, c); err != nil {
			return
		}
	}
	if len(c.untried) > 0 && c.service.ID == c.untried[0].ID { // now it's known
		c.available(s.cachedOn(1))
		c.untried = nil
	}
	dir, list, err = s.appear(ctx, mount, c, c.r.Hash, dir)
	return
}

func (s *Service) obtainUsenet(ctx context.Context, t *tools, mount adapter.UsenetMount, c *candidate) (dir string, list []adapter.File, added bool, err error) {
	if c.r.Hash == "" {
		if err = s.fetchOwn(ctx, t, mount, c); err != nil {
			return
		}
	}
	hash, err := s.theirs(ctx, c.r.Hash)
	if err != nil {
		return
	}
	if dir, err = mount.Find(ctx, hash, c.r.Title, true); err != nil {
		return
	}
	if dir == "" {
		if added, err = s.addUsenet(ctx, mount, c); err != nil {
			return
		}
		if hash, err = s.theirs(ctx, c.r.Hash); err != nil {
			return
		}
	}
	dir, list, err = s.appear(ctx, mount, c, hash, dir)
	return
}

func (c *candidate) usenet() bool { return c.r.Usenet || release.IsNZB(c.r.Hash) }

// prove shows that a file can be streamed, or says whose fault it is that it can't.
func prove(ctx context.Context, target string, usenet bool) error {
	how := files.Prove
	if usenet {
		how = files.ProveWell
	}
	err := how(ctx, target)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, files.ErrSlow):
		return &remote.Outage{Message: "The mount is too slow to read right now."}
	}
	return &adapter.Refused{Message: "The file couldn't be read.", Broken: true}
}

// appear waits for the release to show up in the mount. While Decypharr is
// starting it can forget something just added, so it's asked again twice before giving up. The
// debrid service already has the release by then, so asking again adds no second copy.
func (s *Service) appear(ctx context.Context, mount adapter.Mounter, c *candidate, hash, dir string) (string, []adapter.File, error) {
	wait, patience := s.Wait, time.Duration(0)
	if p, ok := mount.(adapter.Patient); ok && p.Patience() > 0 { // it's looked for again later rather than waited for
		wait, patience = min(wait, 10*time.Second), p.Patience()
	}
	deadline := time.Now().Add(wait)
	var empty time.Time // since when its folder has been there without files
	for n := 1; ; n++ {
		if dir == "" {
			var err error
			if dir, err = mount.Find(ctx, hash, c.r.Title, n%8 == 0); err != nil {
				return "", nil, err
			}
		}
		if dir != "" {
			list, err := files.Walk(ctx, dir)
			switch {
			case err != nil || patience > 0:
				empty = time.Time{}
			case empty.IsZero():
				empty = time.Now()
			}
			if err == nil && len(list) > 0 {
				_, err := s.db.ExecContext(ctx, "DELETE FROM avoid WHERE service=? AND hash=? AND reason='Late' AND strikes=0", c.service.Type, c.r.Hash)
				return dir, list, err
			}
			// The service says it has the release, but not what's in it. Another release is a better bet.
			if !empty.IsZero() && time.Since(empty) > wait/4 {
				return "", nil, &adapter.Refused{Message: c.service.Name + " has it, but its folder is empty."}
			}
			// Look it up again next time, because it may be listed and then forgotten.
			dir = ""
		}
		if time.Now().After(deadline) {
			// An empty mount is the mount's problem, not this release's.
			if names, err := files.List(ctx, mount.Root()); err != nil || len(names) == 0 {
				return "", nil, &remote.Outage{Message: "The mount is empty or can't be read."}
			}
			// While it's starting, Decypharr drops new items and ignores being asked again. They return
			// when it next refreshes, so only a second failure is held against the release.
			r, err := s.db.ExecContext(ctx, "INSERT INTO avoid(service,hash,until,reason) VALUES(?,?,?,'Late') ON CONFLICT DO NOTHING", c.service.Type, c.r.Hash, s.Now().Unix()-1)
			if err != nil {
				return "", nil, err
			}
			first, _ := r.RowsAffected()
			if patience > 0 {
				var since int64
				if err := s.db.QueryRowContext(ctx, "SELECT until FROM avoid WHERE service=? AND hash=?", c.service.Type, c.r.Hash).Scan(&since); err != nil {
					return "", nil, err
				}
				if s.Now().Sub(time.Unix(since, 0)) < patience {
					return "", nil, &remote.Outage{Message: slowNote(c.service.Name), Late: true}
				}
			} else if first > 0 {
				return "", nil, &remote.Outage{Message: "The release was added, but it isn't in the mount yet."}
			}
			return "", nil, &adapter.Refused{Message: "It was added but never appeared in the mount."}
		}
		select {
		case <-ctx.Done():
			return "", nil, ctx.Err()
		case <-time.After(min(2*time.Second, wait/5)):
		}
	}
}

// link puts the movie in the library, keeping its folder, and its name where possible.
func (s *Service) link(ctx context.Context, set Settings, m *Movie, target string, new, old *fileFacts) error {
	p, err := s.naming(ctx, naming.Movies)
	if err != nil {
		return err
	}
	folder, facts := m.folder, movieFacts(&m.Info)
	if folder == "" {
		if folder, err = s.newFolder(ctx, set.Folder, p, facts, m.ID); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Dir(folder)); err != nil {
		return &Stop{"The movies folder can't be reached. Check it in Settings."}
	}
	if err := os.MkdirAll(folder, 0o775); err != nil {
		s.log.Error("could not create a movie's folder", "error", err)
		return &Stop{"Cachearr can't write to the movies folder. Check its permissions."}
	}
	path := nameFor(p, folder, new.into(facts), old.into(facts), m.link, filepath.Ext(target))
	if err := files.Link(target, path); err != nil {
		s.log.Error("could not link a movie", "error", err)
		return &Stop{"Cachearr couldn't create the link. A real file may already be there, or the folder may be read-only."}
	}
	m.folder, m.link = folder, path
	return nil
}

// newFolder names a title's folder. One that another title has gets the ID as well.
func (s *Service) newFolder(ctx context.Context, root string, p naming.Profile, f naming.Facts, id string) (string, error) {
	folder := filepath.Join(root, p.FolderName(f))
	used, err := s.folderTaken(ctx, &titled{id: id}, folder)
	if used {
		folder += fmt.Sprintf(" {tmdb-%d}", f.TMDB)
	}
	return folder, err
}

// extras are the files Cachearr writes beside a movie.
var extras = []string{"movie.nfo", "poster.jpg", "fanart.jpg"}

type uniqueID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

func nfo(m adapter.Movie) []byte {
	x := struct {
		XMLName  xml.Name   `xml:"movie"`
		Title    string     `xml:"title"`
		Original string     `xml:"originaltitle,omitempty"`
		Year     int        `xml:"year,omitempty"`
		Plot     string     `xml:"plot,omitempty"`
		Runtime  int        `xml:"runtime,omitempty"`
		Released string     `xml:"premiered,omitempty"`
		Genres   []string   `xml:"genre"`
		TMDB     int        `xml:"tmdbid"`
		IDs      []uniqueID `xml:"uniqueid"`
	}{Title: cmp.Or(m.Listed, m.Title), Original: m.Original, Year: m.Year, Plot: m.Overview, Runtime: m.Runtime, Released: m.Cinema, Genres: m.Genres, TMDB: m.TMDB,
		IDs: []uniqueID{{"tmdb", true, fmt.Sprint(m.TMDB)}}}
	if m.IMDB != "" {
		x.IDs = append(x.IDs, uniqueID{"imdb", false, m.IMDB})
	}
	b, _ := xml.MarshalIndent(x, "", "  ")
	return append([]byte(xml.Header), append(b, '\n')...)
}

// dress writes the details and pictures. The movie plays without them, so failures are only logged.
func (s *Service) dress(ctx context.Context, m *Movie) {
	if err := files.Write(filepath.Join(m.folder, "movie.nfo"), nfo(m.Info)); err != nil {
		s.log.Warn("could not write movie details", "error", err)
	}
	s.pictures(ctx, m.folder, m.Info.Poster, m.Info.Backdrop)
}

func (s *Service) pictures(ctx context.Context, folder, poster, backdrop string) {
	for name, a := range map[string][2]string{"poster.jpg": {"w780", poster}, "fanart.jpg": {"w1280", backdrop}} {
		if a[1] == "" {
			continue
		}
		b, err := s.Art(ctx, a[0], a[1])
		if err == nil {
			err = files.Write(filepath.Join(folder, name), b)
		}
		if err != nil {
			s.log.Warn("could not save a picture", "error", err)
		}
	}
}

// tell asks every media server to look at one folder.
func (s *Service) tell(ctx context.Context, id, folder string) {
	list, err := s.conn.Ready(ctx, adapter.MediaServer)
	if err != nil {
		s.log.Error("could not list media servers", "error", err)
		return
	}
	for _, r := range list {
		x, ok := r.Service.(adapter.LibraryRefresher)
		if !ok {
			continue
		}
		action, detail := "movie.server_told", r.Name
		if err := x.Refresh(ctx, folder); err != nil {
			action, detail = "movie.server_failed", r.Name+": "+err.Error()
		}
		if err := events.AddFor(ctx, s.db, id, events.System, action, "", detail); err != nil {
			s.log.Error("could not record an event", "error", err)
		}
	}
	s.hub.Publish(Topic)
	s.hub.Publish(ShowTopic)
}

var artFile = regexp.MustCompile(`^[A-Za-z0-9]{1,64}\.(jpg|png)$`)

// Art returns a picture, keeping a copy so TMDB is asked only once.
func (s *Service) Art(ctx context.Context, size, name string) ([]byte, error) {
	if !slices.Contains([]string{"w185", "w342", "w500", "w780", "w1280"}, size) || !artFile.MatchString(name) {
		return nil, ErrNotFound
	}
	path := filepath.Join(s.art, size+"-"+name)
	if b, err := os.ReadFile(path); err == nil {
		return b, nil
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	b, err := meta.Image(ctx, size, name)
	if err != nil {
		return nil, explain(err)
	}
	if err := os.MkdirAll(s.art, 0o700); err == nil {
		err = files.Write(path, b)
	}
	return b, nil
}

// refresh renews movie details monthly, well inside TMDB's six-month limit on keeping them.
func (s *Service) refresh(ctx context.Context) error {
	old := s.Now().Add(-30 * 24 * time.Hour)
	if list, err := os.ReadDir(s.art); err == nil {
		for _, f := range list {
			if i, err := f.Info(); err == nil && i.ModTime().Before(s.Now().Add(-90*24*time.Hour)) {
				os.Remove(filepath.Join(s.art, f.Name()))
			}
		}
	}
	// Films without a release date are looked at daily, because dates get announced.
	list, err := s.list(ctx, "WHERE refreshed_at<? OR status='waiting' AND refreshed_at<? ORDER BY refreshed_at LIMIT 200", old.Unix(), s.Now().Add(-20*time.Hour).Unix())
	if err != nil || len(list) == 0 {
		jobs.Say(ctx, nothingDue)
		return err
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		jobs.Trouble(ctx, noMetadata, metadataPage)
		return nil
	}
	changed := 0
	for _, m := range list {
		n, err := s.renew(ctx, meta, m.ID, false)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if n != nil && n.Changed {
			changed++
		}
	}
	jobs.Say(ctx, updated(len(list), "movie", changed))
	s.hub.Publish(Topic)
	return nil
}

// renew gets a movie's details again. When asked by a person, its files are written even if nothing changed.
func (s *Service) renew(ctx context.Context, meta adapter.MetadataSource, id string, asked bool) (*News, error) {
	ctx, done, err := s.claim(ctx, id, false)
	if err != nil {
		return nil, err
	}
	defer done()
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	info, err := meta.Movie(ctx, m.Info.TMDB)
	if err != nil {
		return nil, err
	}
	if info == nil || info.Title == "" { // gone from TMDB: keep what's needed to identify the movie
		_, err := s.db.ExecContext(ctx, "UPDATE movies SET refreshed_at=? WHERE id=?", s.Now().Unix(), id)
		return &News{gone: true}, err
	}
	if m.Info.Listed != "" {
		retitle(&info.Title, &info.Listed, &info.Aliases, m.Info.Title)
	}
	changed := fmt.Sprint(*info) != fmt.Sprint(m.Info)
	data, _ := json.Marshal(info)
	if _, err := s.db.ExecContext(ctx, "UPDATE movies SET data=?, title=?, year=?, refreshed_at=? WHERE id=?", string(data), info.Title, info.Year, s.Now().Unix(), id); err != nil {
		return nil, err
	}
	if m.Status == "waiting" {
		set, err := s.Settings(ctx)
		if err != nil {
			return nil, err
		}
		status, note, next := s.plan(info, set)
		if _, err := s.db.ExecContext(ctx, "UPDATE movies SET status=?, note=?, next_at=? WHERE id=?", status, note, next, id); err != nil {
			return nil, err
		}
	}
	n := &News{Changed: !sameMovie(*info, m.Info)}
	if m.Info = *info; m.link != "" {
		n.folder = m.folder
		if changed || asked {
			s.dress(ctx, m)
		}
	}
	return n, nil
}
