package library

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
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
	"cachearr/internal/jobs"
	"cachearr/internal/naming"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

// singles is how many episodes to look for one by one in a single run. The rest follow.
var singles = 12

// addTime is when a run stops adding releases, except a chosen or a first one, so that it ends in time.
var addTime = 5*time.Minute + 30*time.Second

const (
	ownTime    = 6 * time.Minute // and no new try on their own Usenet provider, except a first one
	postTries  = 4               // posts of one episode to try there in one search
	groupTries = 5               // posts of one release group that may fail before the rest of them are left alone
	searchTime = 5 * time.Minute // no new indexer search starts after this, so a run ends in time
)

type showRequest struct {
	ID      string
	Season  int // or anySeason for whichever is due
	Episode int // or 0 for the whole season
	Hash    string
	Anyway  bool // to switch to it even for files being played
	Actor   string
	Eager   bool   // someone is waiting for the whole show
	Repair  bool   // to replace broken files
	Upgrade bool   // nobody asked, so files that work stay unless something clearly better is found
	Turn    int    // how often upgrades were looked for before
	Rest    bool   // the next round of a search, for the episodes that didn't have their turn yet
	Got     int    // episodes linked in the rounds before
	Of      int    // and how many it was about
	Order   bool   // to put files with the episodes they really are
	Fix     string // what a person said is wrong with an episode: check (it won't play) or wrong
}

func (r showRequest) manual() bool { return r.Season != anySeason }

func (s *Service) enqueueShow(ctx context.Context, r showRequest, priority int) error {
	return s.queue.Add(ctx, jobs.Job{Type: jobShowSearch, Payload: r, Key: fmt.Sprintf("%s:%s:%d:%d:%s:%t:%t:%t:%t:%s:%t", jobShowSearch, r.ID, r.Season, r.Episode, r.Hash, r.Anyway, r.Eager, r.Repair, r.Rest, r.Fix, r.Order), Priority: priority, MaxAttempts: 2})
}

// SearchShow looks again now, for an episode or for what a season is missing. With a hash, it
// switches to that release from the latest results, and anyway means even for files being played.
func (s *Service) SearchShow(ctx context.Context, actor, id string, season, number int, hash string, anyway bool) error {
	list, err := s.episodes(ctx, id)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(list, func(x *Season) bool { return x.Number == season })
	if n < 0 {
		return ErrNotFound
	}
	now, some, old := s.Now().Unix(), false, false
	for _, e := range list[n].Episodes {
		aired := e.AirAt != 0 && e.AirAt <= now && e.Status != "old"
		old = old || e.Status == "old" && number == e.Number
		some = some || aired && (number == e.Number || number == 0 && (e.Status == "missing" || hash != ""))
	}
	if old {
		return &Stop{"This show keeps only its latest episodes, and this one is older. Choose to get this episode first, and it will be kept as well."}
	}
	if !some && number > 0 {
		return &Stop{"This episode hasn't aired yet."}
	} else if !some {
		return &Stop{"No episodes are missing from this season."}
	}
	if hash != "" {
		var ok bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM episode_results WHERE show_id=? AND season=? AND number IN (?,0) AND hash=? AND (service<>'' OR untried<>''))", id, season, number, hash).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return &Stop{"That release isn't in the latest results. Search again first."}
		}
		if !anyway {
			playing, _ := s.nowPlaying(ctx)
			for _, e := range list[n].Episodes {
				if (number == 0 || number == e.Number) && e.link != "" && !e.Copy.bad() && list[n].playing(playing, e) {
					return errPlaying
				}
			}
		}
	}
	s.seasonNote(ctx, id, season, number, "Starting the search.")
	if err := s.enqueueShow(ctx, showRequest{ID: id, Season: season, Episode: number, Hash: hash, Anyway: anyway, Actor: actor}, 20); err != nil {
		s.db.ExecContext(context.WithoutCancel(ctx), "UPDATE seasons SET working=-1, progress='' WHERE show_id=? AND number=?", id, season)
		s.hub.Publish(ShowTopic)
		return err
	}
	return nil
}

// SearchWholeShow looks again now for everything a show is missing, one season after another.
func (s *Service) SearchWholeShow(ctx context.Context, actor, id string) error {
	if _, err := s.show(ctx, id); err != nil {
		return err
	}
	if err := s.setAside(ctx, s.db, id); err != nil {
		return err
	}
	r, err := s.db.ExecContext(ctx, "UPDATE episodes SET next_at=0 WHERE show_id=? AND wanted=1 AND aside=0 AND link='' AND air_at<>0 AND air_at<=?", id, s.Now().Unix())
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		if u, _, _, err := s.lacksBackups(ctx, lookRequest{ID: id, Season: anySeason}); err != nil {
			return err
		} else if len(u) > 0 {
			return s.alsoBackups(ctx, lookRequest{ID: id, Season: anySeason}, true)
		}
		return &Stop{"No episodes are missing, so there's nothing to look for."}
	}
	s.setWhole(id, true)
	if err := s.enqueueShow(ctx, showRequest{ID: id, Season: anySeason, Actor: actor, Eager: true}, 20); err != nil {
		s.setWhole(id, false)
		return err
	}
	return nil
}

// setWhole marks a show as being searched from top to bottom.
func (s *Service) setWhole(id string, on bool) {
	s.mu.Lock()
	was := s.whole[id]
	if on {
		s.whole[id] = true
	} else {
		delete(s.whole, id)
	}
	s.mu.Unlock()
	if was != on {
		s.hub.Publish(ShowTopic)
	}
}

// seasonNote shows progress on the show's page.
func (s *Service) seasonNote(ctx context.Context, id string, season, number int, text string) {
	s.db.ExecContext(ctx, "UPDATE seasons SET working=?, progress=? WHERE show_id=? AND number=?", number, text, id, season)
	s.hub.Publish(ShowTopic)
}

// hunt is one search of a season or an episode.
type hunt struct {
	*Service
	q         showRequest
	x         *Show
	season    *Season
	series    *release.Series
	profile   release.Profile
	t         *tools
	list      []*candidate
	goal      []*Episode // what this search is for
	left      map[release.Ref]*Episode
	asked     map[release.Ref]bool            // those looked for as fully as possible
	wrongs    map[release.Ref]map[string]bool // releases a person reported
	broken    map[release.Ref]bool            // whether the current file can no longer be read
	coming    map[release.Ref]*candidate      // those in a release that was added but takes a while to show up
	trouble   *remote.Outage                  // with a service that has to be tried, while others still work
	started   time.Time
	final     bool                // everything cached had its turn
	ownTried  bool                // on their own Usenet provider
	rest      int                 // episodes left for the next round
	groups    map[string]int      // failures of each release group's posts
	posts     map[release.Ref]int // failed posts for each episode
	added     bool                // a release was tried
	late      bool                // it ran out of time, and goes on in the next round
	next      *ahead              // the next search, already started
	after     []*Episode          // those to look for one by one, after the current one
	following *Season             // the season whose turn is next
}

func (s *Service) searchShow(ctx context.Context, q showRequest) error {
	if q.Actor != "" && !q.Rest {
		s.quiet(q.ID) // what the last search for backups found
	}
	again, err := s.searchEpisodes(ctx, q)
	if err != nil || again {
		return err
	}
	return s.alsoBackups(ctx, lookRequest{ID: q.ID, Season: q.Season, Episode: q.Episode, Fresh: q.Actor == "" && !q.Repair}, q.Actor != "")
}

func (s *Service) searchEpisodes(ctx context.Context, q showRequest) (again bool, _ error) {
	if q.Eager {
		defer func() {
			if !again {
				s.setWhole(q.ID, false)
			}
		}()
	}
	ctx, done, err := s.claim(ctx, q.ID, false)
	if err != nil {
		return false, err
	}
	defer done()
	x, err := s.show(ctx, q.ID)
	if err != nil {
		return false, err
	}
	if err := errors.Join(s.setAside(ctx, s.db, q.ID), s.trim(ctx, x)); err != nil {
		return false, err
	}
	count, y := counting(ctx)
	count, bad := collecting(count)
	more, rest, err := s.searchSeason(count, q, x)
	bad.write(ctx, s, q.ID, x.Info.Title)
	y.report(ctx, s.log, x.Info.Title, q.Actor != "", err)
	if err := errors.Join(err, s.trim(ctx, x)); err != nil {
		return false, err
	}
	if rest != nil { // the same season goes on, after giving other titles a chance
		return true, s.enqueueShow(context.WithoutCancel(ctx), *rest, 20)
	}
	if more { // another season may be due as well; one at a time leaves room for other titles
		priority := 0
		if q.Eager {
			priority = 20
		}
		if err := s.enqueueShow(context.WithoutCancel(ctx), showRequest{ID: q.ID, Season: anySeason, Actor: q.Actor, Eager: q.Eager}, priority); err != nil {
			return false, err
		}
		again = true
	}
	return again, nil
}

// searchSeason does one season's search, and reports whether another season is due.
func (s *Service) searchSeason(ctx context.Context, q showRequest, x *Show) (again bool, rest *showRequest, _ error) {
	all, err := s.episodes(ctx, q.ID)
	if err != nil {
		return false, nil, err
	}
	now := s.Now().Unix()
	h := &hunt{Service: s, q: q, x: x, left: map[release.Ref]*Episode{}, asked: map[release.Ref]bool{}, broken: map[release.Ref]bool{}, started: time.Now()}
	due := func(e *Episode) bool { return e.Status == "missing" && e.Next <= now }
	for _, season := range all {
		if q.Season == season.Number || !q.manual() && slices.ContainsFunc(season.Episodes, due) {
			h.season = season
			break
		}
	}
	if h.season == nil {
		return false, nil, nil
	}
	if q.Season == anySeason && x.Kind != "daily" {
		h.following = afterwards(all, h.season, due)
	}
	s.freshOrders(ctx, x)
	h.series = s.series(ctx, x, all)
	h.series.Picked = h.q.Hash != ""
	if q.Order {
		return false, nil, h.fixOrder(ctx, all)
	}
	if q.Fix != "" {
		if err := s.examine(ctx, q.Actor, q.ID, q.Season, q.Episode, q.Fix); err != nil {
			h.goal = slices.DeleteFunc(slices.Clone(h.season.Episodes), func(e *Episode) bool { return e.Number != q.Episode })
			for _, e := range h.goal {
				h.left[e.ref()] = e
			}
			again, err := h.settle(ctx, err)
			return again, nil, err
		}
		h.q.Fix = ""
		h.q.Repair = true
		q = h.q
		if all, err = s.episodes(ctx, q.ID); err != nil { // with what was just found out
			return false, nil, err
		}
		h.season = all[slices.IndexFunc(all, func(x *Season) bool { return x.Number == q.Season })]
	}
	if h.wrongs, err = s.wrongs(ctx, x.ID); err != nil {
		return false, nil, err
	}
	p, _, err := s.findProfile(ctx, x.Profile)
	if err != nil {
		return false, nil, err
	}
	for _, e := range h.season.Episodes {
		aired := e.AirAt != 0 && e.AirAt <= now && e.Status != "old"
		ok := due(e)
		switch {
		case q.Repair:
			ok = e.Copy != nil && e.Copy.bad() && (q.Episode == 0 || e.Number == q.Episode)
		case q.Upgrade:
			ok = e.Status != "old" && short(e.Copy, p, h.gain(1)) && !h.hold(ctx, e)
		case q.Rest: // what's due is what the last round left
		case q.Episode > 0:
			ok = e.Number == q.Episode && aired
		case q.Hash != "":
			ok = aired
		case q.manual():
			ok = e.Status == "missing"
		}
		if ok {
			h.goal = append(h.goal, e)
			h.left[e.ref()] = e
		}
	}
	if q.Upgrade {
		if len(h.goal) == 0 {
			return false, nil, errPlaying
		}
		// Those looked for one by one take turns.
		n := q.Turn * upgradeOnes % len(h.goal)
		h.goal = slices.Concat(h.goal[n:], h.goal[:n])
	}
	err = nil
	if q.Repair && len(h.goal) > 0 {
		err = h.switchOver(ctx, "show.switched")
	}
	if err == nil && len(h.left) > 0 {
		err = h.run(ctx)
	}
	if h.t != nil && h.trouble == nil {
		errors.As(h.t.failure, &h.trouble)
	}
	if err == nil && h.trouble != nil && len(h.left) == len(h.goal) {
		err = h.trouble
	}
	tell(ctx, func(y *tally) {
		y.goal = len(h.goal)
		if y.part = fmt.Sprintf("Season %d", h.season.Number); h.season.Number == 0 {
			y.part = "Specials"
		}
		if q.Episode > 0 {
			y.part += fmt.Sprintf(", episode %d", q.Episode)
		}
	})
	again, failure := h.settle(ctx, err)
	if q.Upgrade && failure == nil { // the caller decides when to look again
		return false, nil, err
	}
	if h.rest > 0 && failure == nil {
		next := h.q
		next.Rest, next.Got, next.Of = true, h.q.Got+len(h.goal)-len(h.left), max(h.q.Of, len(h.goal))
		return false, &next, nil
	}
	return again, nil, failure
}

// afterwards is the season a show's search goes on with, if it starts with a search for all of it.
func afterwards(all []*Season, now *Season, due func(*Episode) bool) *Season {
	for _, x := range all {
		n := 0
		for _, e := range x.Episodes {
			if due(e) {
				n++
			}
		}
		if x != now && n > 0 {
			if n < 3 {
				return nil
			}
			return x
		}
	}
	return nil
}

// series describes a show the way release names are matched against it.
func (s *Service) series(ctx context.Context, x *Show, all []*Season) *release.Series {
	now := s.Now().Unix()
	var slots []release.Slot
	for _, season := range all {
		for _, e := range season.Episodes {
			slots = append(slots, release.Slot{Ref: e.ref(), Date: e.Aired, Runtime: e.Runtime, Aired: e.AirAt != 0 && e.AirAt <= now, Title: e.Title})
		}
	}
	out := release.NewSeries(&x.Info, x.Kind, slots)
	out.By = x.Order
	out.Matched = s.choices(ctx, x.ID)
	names, given := s.namedReleases(ctx, x.ID), s.otherOrders(ctx, x)
	out.Given(given)
	s.mu.Lock()
	before := s.learned[x.ID]
	s.mu.Unlock()
	if out.LearnAs(before, names) {
		return out
	}
	out.Consider(given)
	out.Learn(names)
	known := *out // a search changes its own
	s.mu.Lock()
	s.learned[x.ID] = &known
	s.mu.Unlock()
	if len(out.Names) < len(names) { // the others show nothing new
		all, _ := json.Marshal(names)
		kept, _ := json.Marshal(append([]string{}, out.Names...))
		if _, err := s.db.ExecContext(ctx, "DELETE FROM named_releases WHERE show_id=? AND title IN (SELECT value FROM json_each(?)) AND title NOT IN (SELECT value FROM json_each(?))", x.ID, string(all), string(kept)); err != nil {
			s.log.Error("could not tidy the names of releases", "error", err)
		}
	}
	return out
}

// settle records how a search ended, for every episode it was about.
func (h *hunt) settle(ctx context.Context, err error) (again bool, _ error) {
	if err != nil && errors.Is(ctx.Err(), context.Canceled) { // Cachearr is stopping, and picks this up at the next start
		return false, ctx.Err()
	}
	tooLong := errors.Is(ctx.Err(), context.DeadlineExceeded)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	var stop *Stop
	var out *remote.Outage
	trouble, wait := "", time.Duration(0)
	switch {
	case err == nil:
	case errors.As(err, &stop):
		trouble, wait = stop.Message, time.Hour
	case errors.As(err, &out):
		trouble, wait = out.Message, 15*time.Minute
	case tooLong:
		trouble, wait = "It took too long. Cachearr goes on with the rest soon.", 5*time.Minute
	default:
		h.log.Error("show search failed", "error", err)
		trouble, wait = "Something went wrong.", 15*time.Minute
	}
	tx, terr := h.db.BeginTx(ctx, nil)
	if terr != nil {
		return false, terr
	}
	defer tx.Rollback()
	now := h.Now()
	got, of := len(h.goal)-len(h.left), len(h.goal)
	var unfound, unrepaired []release.Ref
	for _, e := range h.goal {
		if h.q.Upgrade {
			break
		}
		if c := h.coming[e.ref()]; c != nil && h.left[e.ref()] != nil && e.link == "" {
			if err := h.await(ctx, tx, h.t, h.x.ID, e.ref(), c); err != nil {
				return false, err
			}
		} else if err := forget(ctx, tx, h.x.ID, e.ref()); err != nil {
			return false, err
		}
	}
	for _, e := range h.goal {
		if h.left[e.ref()] == nil || h.q.Hash != "" && h.q.Episode == 0 {
			continue
		}
		if h.q.Upgrade { // its file stays, and so does what the page says
			continue
		}
		if !h.asked[e.ref()] && trouble == "" { // its turn comes in the next run
			note, next := "Not looked for yet. Its turn comes in a few minutes.", now.Add(5*time.Minute)
			if h.goesOn() {
				h.rest++
				note, next = "Not looked for yet. Its turn comes next.", now
			}
			if e.link != "" {
				note = e.Note
			}
			if _, err := tx.ExecContext(ctx, "UPDATE episodes SET next_at=?, note=? WHERE show_id=? AND season=? AND number=?", next.Unix(), note, h.x.ID, e.Season, e.Number); err != nil {
				return false, err
			}
			continue
		}
		note, next, miss := trouble, wait, 0
		if c := h.coming[e.ref()]; trouble == "" && c != nil {
			note, next = slowNote(c.service.Name), 15*time.Minute
		} else if trouble == "" {
			note, next, miss = h.why(e), h.pauseFor(e), 1
			if bad := e.Copy != nil && e.Copy.bad(); bad && e.misses == 0 {
				unrepaired = append(unrepaired, e.ref())
			} else if !bad && e.link == "" && e.misses == severalMisses-1 {
				unfound = append(unfound, e.ref())
			}
			if h.untried(e) { // the rest get their turn soon
				next = min(next, time.Hour)
			}
		}
		if e.Copy != nil && e.Copy.bad() {
			note = strings.TrimSpace(note + " The current file stays until there's a replacement. Cachearr will keep looking.")
		} else if e.link != "" && h.q.Fix == "" {
			note = strings.TrimSpace(note + " The current file stays as it is.")
		}
		if _, err := tx.ExecContext(ctx, "UPDATE episodes SET note=?, misses=misses+?, next_at=? WHERE show_id=? AND season=? AND number=?", note, miss, now.Add(next).Unix(), h.x.ID, e.Season, e.Number); err != nil {
			return false, err
		}
	}
	for action, refs := range map[string][]release.Ref{"show.not_found": unfound, "show.repair_failed": unrepaired} {
		if len(refs) > 0 {
			if err := events.AddAbout(ctx, tx, h.x.ID, part(refs...), events.System, action, h.x.Info.Title, release.Label(refs)); err != nil {
				return false, err
			}
		}
	}
	if trouble != "" && !h.q.Upgrade { // every season would meet the same trouble
		if _, err := tx.ExecContext(ctx, "UPDATE episodes SET next_at=MAX(next_at,?) WHERE show_id=? AND link=''", now.Add(wait).Unix(), h.x.ID); err != nil {
			return false, err
		}
	}
	if h.q.Rest {
		got, of = got+h.q.Got, max(of, h.q.Of)
	}
	note, working, progress := h.season.Note, -1, ""
	if h.q.Upgrade && got > 0 {
		note = fmt.Sprintf("Found something better for %d of %d episodes.", got, len(h.goal))
	}
	if h.q.Episode == 0 && of > 0 && !h.q.Upgrade {
		switch {
		case h.q.Hash != "" && got == 0:
			note = "That release didn't work, so nothing changed."
		case h.q.Hash != "" && got == 1:
			note = "Linked 1 episode from that release."
		case h.q.Hash != "":
			note = fmt.Sprintf("Linked %d episodes from that release.", got)
		case h.q.Repair && got == of:
			note = "Replaced the broken files."
		case h.q.Repair:
			note = fmt.Sprintf("Replaced %d of %d broken files. Cachearr will keep looking for the rest.", got, of)
		case got == of && got == 1:
			note = "Linked the missing episode."
		case got == of:
			note = fmt.Sprintf("Linked all %d episodes.", got)
		case trouble == "" && of == 1:
			note = h.why(h.goal[0])
		case trouble == "":
			note = fmt.Sprintf("Linked %d of %d episodes. Cachearr will keep looking for the rest.", got, of)
		}
	}
	if trouble != "" && h.q.Episode == 0 && !h.q.Upgrade {
		note = trouble
		if got > 0 {
			note = fmt.Sprintf("Linked %d of %d episodes, then stopped. %s", got, len(h.goal), trouble)
		}
	}
	if h.rest > 0 && trouble == "" {
		working, progress = 0, fmt.Sprintf("Linked %d of %d episodes so far. Carrying on with the next ones.", got, of)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE seasons SET working=?, progress=?, note=? WHERE show_id=? AND number=?", working, progress, note, h.x.ID, h.season.Number); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	tell(ctx, func(y *tally) {
		if y.note = note; h.q.Episode > 0 && len(h.left) > 0 {
			y.note = cmp.Or(trouble, h.why(h.goal[0]))
		}
	})
	h.hub.Publish(ShowTopic)
	var more bool
	err = h.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM episodes WHERE show_id=? AND season<>? AND wanted=1 AND aside=0 AND link='' AND air_at<>0 AND air_at<=? AND next_at<=?)", h.x.ID, h.season.Number, now.Unix(), now.Unix()).Scan(&more)
	return more, err
}

// goesOn reports whether the next round follows right away, since someone is waiting for it.
func (h *hunt) goesOn() bool {
	return h.q.Actor != "" && h.q.Hash == "" && !h.q.Repair && !h.q.Upgrade && h.q.Episode == 0
}

// untried reports whether some releases of an episode haven't been tried everywhere.
func (h *hunt) untried(e *Episode) bool {
	return slices.ContainsFunc(h.list, func(c *candidate) bool {
		return c.v.Rejected == "" && c.service == nil && len(c.untried) > 0 && slices.Contains(c.refs, e.ref())
	})
}

// why explains an episode that's still without a file.
func (h *hunt) why(e *Episode) string {
	has := func(ok func(*candidate) bool) bool {
		return slices.ContainsFunc(h.list, func(c *candidate) bool { return slices.Contains(c.refs, e.ref()) && ok(c) })
	}
	switch {
	case h.q.Hash != "":
		return "That release didn't work, so nothing changed."
	case e.link != "" && !e.Copy.bad():
		return "Nothing found is clearly better."
	case h.t.nofile != "" && has(func(c *candidate) bool {
		return c.nofile != "" || c.service == h.t.own && !c.tried && c.v.Rejected == ""
	}):
		return h.t.nofile
	case !has(func(c *candidate) bool { return c.v.Rejected == "" }) && has(func(c *candidate) bool { return c.capped }):
		return overLimits
	case has(func(c *candidate) bool { return c.tried }):
		last := ""
		has(func(c *candidate) bool { // a reason that's of the release itself
			if c.tried && c.v.Rejected != "" {
				last = " " + c.v.Rejected
			}
			return last != ""
		})
		return "The releases found didn't work." + last
	case h.untried(e):
		return "None of the releases tried so far are cached."
	case has(func(c *candidate) bool { return c.v.Rejected == "" }):
		return "Releases exist, but none are cached yet."
	case has(func(c *candidate) bool { return c.v.Blocked }):
		return "The only suitable releases are blocked by this show's quality profile."
	case has(func(*candidate) bool { return true }):
		return "No suitable release found yet."
	}
	return "Nothing found yet."
}

// pauseFor spaces out searches: often just after airing, rarely for old episodes that keep missing.
func (h *hunt) pauseFor(e *Episode) time.Duration {
	switch age := h.Now().Sub(time.Unix(e.AirAt, 0)); {
	case age < 24*time.Hour:
		return h.Timing.For(timing.Episode1)
	case age < 7*24*time.Hour:
		return h.Timing.For(timing.Episode2)
	case age < 60*24*time.Hour:
		return h.Timing.For(timing.Episode3)
	}
	return time.Duration(min(e.misses+1, h.Timing.Number(timing.Longest))) * 24 * time.Hour
}

func (h *hunt) say(ctx context.Context, text string) {
	h.seasonNote(ctx, h.x.ID, h.season.Number, h.q.Episode, text)
}

func (h *hunt) run(ctx context.Context) error {
	var err error
	if h.t, err = h.toolsFor(ctx, h.MissingShows); err != nil {
		return err
	}
	if h.profile, _, err = h.findProfile(ctx, h.x.Profile); err != nil {
		return err
	}
	defer h.stopAhead()
	defer func() {
		if err := h.save(context.WithoutCancel(ctx)); err != nil {
			h.log.Error("could not save search results", "error", err)
		}
	}()
	now := h.Now().Unix()
	aired, finished := 0, true
	for _, e := range h.season.Episodes {
		if e.AirAt != 0 && e.AirAt <= now {
			aired++
		} else {
			finished = false
		}
	}
	n, pack := h.season.Number, false
	// A whole season in one release is quicker, and older shows are often cached only that way.
	packs := func() error {
		pack = true
		h.say(ctx, "Searching for the whole season.")
		if err := h.look(ctx, h.packWords(n, h.goal)...); err != nil {
			return err
		}
		if len(h.left) > 0 && h.x.boxed(n, slices.ContainsFunc(h.series.Slots, func(x release.Slot) bool { return x.Season > 1 })) {
			return h.look(ctx, "complete")
		}
		return nil
	}
	only := map[release.Ref]bool{} // the episodes in a release picked for the season
	if h.q.Hash != "" && h.q.Episode == 0 {
		var title string
		if err := h.db.QueryRowContext(ctx, "SELECT title FROM episode_results WHERE show_id=? AND season=? AND number=0 AND hash=?", h.x.ID, n, h.q.Hash).Scan(&title); err != nil {
			return &Stop{"That release isn't in the latest results. Search again first."}
		}
		_, refs := h.series.Judge(adapter.Release{Title: title}, h.profile, []string{"en"})
		for _, r := range refs {
			only[r] = true
		}
	}
	if h.q.Rest {
		pack = true // that was done in the first round
	} else if h.q.Episode == 0 && h.x.Kind != "daily" && len(h.goal) >= 3 && len(only) != 1 {
		if err := packs(); err != nil {
			return err
		}
	}
	// A release picked for one episode may come from the season's results.
	if h.q.Hash != "" && h.q.Episode > 0 && h.x.Kind != "daily" && n > 0 {
		var own bool
		if err := h.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM episode_results WHERE show_id=? AND season=? AND number=? AND hash=?)", h.x.ID, n, h.q.Episode, h.q.Hash).Scan(&own); err != nil {
			return err
		}
		if !own {
			if err := packs(); err != nil {
				return err
			}
		}
	}
	count := 0
	for at, e := range h.goal {
		if h.left[e.ref()] == nil || h.q.Episode > 0 && h.q.Hash != "" && h.seen(h.q.Hash) || len(only) > 0 && (!only[e.ref()] || h.seen(h.q.Hash)) {
			continue
		}
		if count == singles || h.q.Upgrade && count == upgradeOnes || count > 0 && time.Since(h.started) > searchTime {
			break
		}
		count++
		h.after = nil
		if count < singles && h.q.Episode == 0 {
			h.after = h.goal[at+1:]
		}
		h.say(ctx, fmt.Sprintf("Searching for episode %d.", e.Number))
		if err := h.look(ctx, episodeWords(h.x, h.series, e)...); err != nil {
			return err
		}
		h.asked[e.ref()] = true
		if h.late {
			delete(h.asked, e.ref())
			break
		}
	}
	h.after = nil
	if h.late {
		return nil
	}
	if !pack && len(h.left) > 0 && finished && aired > 1 && h.x.Kind != "daily" && time.Since(h.started) < searchTime {
		if err := packs(); err != nil {
			return err
		}
	}
	if !h.q.Upgrade {
		if err := h.lookFurther(ctx, pack); err != nil {
			return err
		}
	}
	h.final = true // nothing cached will do for the rest, so their own Usenet provider gets its turn
	if len(h.left) == 0 || h.t.own == nil {
		return nil
	}
	if err := h.assign(ctx); err != nil {
		return err
	}
	if time.Since(h.started) > ownTime && h.goesOn() { // those with posts left get another turn
		for r := range h.left {
			if slices.ContainsFunc(h.list, func(c *candidate) bool { return h.ownNext(c) && slices.Contains(c.refs, r) }) {
				delete(h.asked, r)
			}
		}
	}
	return nil
}

// packWords are what to search for to find a whole season.
func (h *hunt) packWords(n int, goal []*Episode) []string {
	words := []string{fmt.Sprintf("S%02d", n)}
	for _, e := range goal { // releases may have some of its episodes in another season
		for _, r := range h.series.Elsewhere(e.ref()) {
			if w := fmt.Sprintf("S%02d", r.Season); !slices.Contains(words, w) {
				words = append(words, w)
			}
		}
	}
	if h.x.Kind == "anime" {
		words = append(words, "")
	}
	return words
}

// ownNext reports whether a post for their own Usenet provider is still worth a try. Any one failing
// says little about the next, so each episode has its own count.
func (h *hunt) ownNext(c *candidate) bool {
	return !c.tried && c.ready() && c.v.Rejected == "" && h.groups[c.v.Info.Group] < groupTries &&
		slices.ContainsFunc(c.refs, func(r release.Ref) bool { return h.left[r] != nil && h.posts[r] < postTries })
}

// names are what indexers may call a show.
func (x *Show) names() []string {
	if x.Kind == "anime" && x.Info.Romaji != "" {
		return []string{x.Info.Title, x.Info.Romaji}
	}
	if full := x.full(); len(full) > 0 {
		return []string{full[0], x.Info.Title}
	}
	return []string{x.Info.Title}
}

// full are longer names, for a show that shares its title with another.
func (x *Show) full() []string {
	if len(x.Info.Namesakes) == 0 {
		return nil
	}
	return release.FullNames(x.Info.Title, x.Info.Aliases)
}

// others are names to try when those don't find enough.
func (x *Show) others() []string {
	return slices.DeleteFunc(append(x.full(), release.OtherNames(x.Info.Title, x.Info.Aliases)...), func(n string) bool {
		return slices.ContainsFunc(x.names(), func(o string) bool { return release.Key(o) == release.Key(n) })
	})
}

// boxed reports whether a season may come in a release of the complete show.
func (x *Show) boxed(season int, several bool) bool {
	return season > 0 && adapter.Over(x.Info.Stage) && several
}

// episodeWords are what to search for to find one episode.
func episodeWords(x *Show, series *release.Series, e *Episode) []string {
	code := fmt.Sprintf("S%02dE%02d", e.Season, e.Number)
	switch {
	case x.Kind == "daily" && e.Aired != "":
		return []string{release.Dotted(e.Aired), code} // both are in use
	case x.Kind == "anime" && series.Running(e.ref()) > 0:
		return []string{fmt.Sprintf("%02d", series.Running(e.ref())), code}
	}
	if name := series.Findable(e.ref()); name != "" { // sites number specials differently
		words := []string{code, name}
		for _, r := range series.Elsewhere(e.ref()) {
			words = append(words, fmt.Sprintf("S%02dE%02d", r.Season, r.Number))
		}
		return words
	}
	words := []string{code}
	for _, r := range series.Elsewhere(e.ref()) {
		words = append(words, fmt.Sprintf("S%02dE%02d", r.Season, r.Number))
	}
	return words
}

// seasonWords are what to search for to find a whole season.
func seasonWords(x *Show, season int, all []*Season) []string {
	words := []string{fmt.Sprintf("S%02d", season)}
	if x.Kind == "anime" {
		words = append(words, "")
	}
	if x.boxed(season, slices.ContainsFunc(all, func(o *Season) bool { return o.Number > 1 })) {
		words = append(words, "complete")
	}
	return words
}

func (h *hunt) seen(hash string) bool {
	return slices.ContainsFunc(h.list, func(c *candidate) bool { return c.r.Hash == hash })
}

// look runs searches for the show with the words added, and links what suits.
func (h *hunt) look(ctx context.Context, words ...string) error {
	return h.lookAs(ctx, h.x.names(), words...)
}

// lookFurther searches under the show's other names for what's still missing, or for a picked release that isn't found yet.
func (h *hunt) lookFurther(ctx context.Context, pack bool) error {
	for _, name := range h.x.others() {
		done := func() bool {
			return len(h.left) == 0 || h.q.Hash != "" && h.seen(h.q.Hash) || time.Since(h.started) > searchTime
		}
		if done() {
			return nil
		}
		h.say(ctx, "Searching as "+name+".")
		if pack {
			if err := h.lookAs(ctx, []string{name}, fmt.Sprintf("S%02d", h.season.Number)); err != nil {
				return err
			}
		}
		for _, e := range h.goal {
			if h.left[e.ref()] == nil || !h.asked[e.ref()] || done() {
				continue
			}
			if err := h.lookAs(ctx, []string{name}, episodeWords(h.x, h.series, e)...); err != nil {
				return err
			}
		}
	}
	return nil
}

func (h *hunt) lookAs(ctx context.Context, names []string, words ...string) error {
	found, err := h.offers(ctx, names, words)
	if err != nil {
		return err
	}
	var fresh []*candidate
	for _, c := range found {
		if h.q.Hash == "" {
			c.without(h.wrongs)
		}
		if !slices.ContainsFunc(h.list, c.same) {
			fresh = append(fresh, c)
		}
	}
	fresh = append(fresh, h.relearn(ctx, fresh)...)
	h.t.wanted, h.t.pick = h.missing(), h.q.Hash
	if err := h.checkCache(ctx, h.t, fresh, func(c *candidate, list []adapter.File) string {
		c.sort(h.series.Sort(list, c.r.Title))
		if len(c.refs) == 0 {
			return "Its files don't match these episodes."
		}
		if h.q.Hash == "" {
			c.without(h.wrongs)
		}
		return c.v.Rejected
	}); err != nil {
		return err
	}
	h.list = append(h.list, fresh...)
	stamp := h.Now().Unix()
	if _, err := h.db.ExecContext(ctx, "UPDATE seasons SET searched_at=? WHERE show_id=? AND number=? AND ?=0", stamp, h.x.ID, h.season.Number, h.q.Episode); err != nil {
		return err
	}
	for _, e := range h.goal {
		if h.q.Episode > 0 || h.left[e.ref()] != nil {
			if _, err := h.db.ExecContext(ctx, "UPDATE episodes SET searched_at=? WHERE show_id=? AND season=? AND number=?", stamp, h.x.ID, e.Season, e.Number); err != nil {
				return err
			}
		}
	}
	h.lookAhead(ctx)
	return h.assign(ctx)
}

// assign links the best release for what's left, over and over. Between similar ones, the release
// with more of the season wins, so a season's episodes match each other.
func (h *hunt) assign(ctx context.Context) error {
	if h.q.Hash == "" {
		h.there(ctx, h.t, slices.DeleteFunc(slices.Clone(h.list), func(c *candidate) bool {
			return c.tried || !c.ready() || c.v.Rejected != "" || !slices.ContainsFunc(c.refs, func(r release.Ref) bool { return h.left[r] != nil })
		}))
	}
	if h.groups == nil {
		h.groups, h.posts = map[string]int{}, map[release.Ref]int{}
	}
	for fails, misses := 0, 0; len(h.left) > 0 && fails < tries; {
		var best *candidate
		top := 0
		for _, c := range h.list {
			if c.last && !h.final && h.q.Hash == "" {
				continue
			}
			own := h.t.own != nil && c.service == h.t.own && h.q.Hash == ""
			if own && (!h.ownNext(c) || h.ownTried && time.Since(h.started) > ownTime) {
				continue
			}
			if c.tried || !c.ready() || c.service == nil && (misses >= h.t.budget() || time.Since(h.started) > searchTime) || h.q.Hash == "" && c.v.Rejected != "" || h.q.Hash != "" && c.r.Hash != h.q.Hash {
				continue
			}
			n, slow := 0, len(h.coming) > 0 && h.t.slow(c)
			for _, r := range c.refs {
				if e := h.left[r]; e != nil && (!c.last || h.asked[r] || h.q.Hash != "") && !(slow && h.coming[r] != nil) && h.improves(ctx, c, e, c.split[r]) {
					n++
				}
			}
			if n == 0 {
				continue
			}
			if value := c.order() + 10*n/len(h.goal) - 40*h.groups[c.v.Info.Group]; best == nil || value > top || value == top && c.r.Seeders > best.r.Seeders {
				best, top = c, value
			}
		}
		if best == nil {
			return nil
		}
		if h.q.Hash == "" && h.added && time.Since(h.started) > addTime { // those it's for get another turn
			for r := range h.left {
				if slices.ContainsFunc(h.list, func(c *candidate) bool {
					return !c.tried && c.ready() && c.v.Rejected == "" && slices.Contains(c.refs, r)
				}) {
					delete(h.asked, r)
				}
			}
			h.late = true
			return nil
		}
		best.tried, h.added = true, true
		h.ownTried = h.ownTried || h.t.own != nil && best.service == h.t.own
		guess := best.guess()
		if guess {
			h.say(ctx, "Trying a release on "+best.service.Name+".")
		} else {
			h.say(ctx, "Getting it ready on "+best.service.Name+".")
		}
		if err := h.take(ctx, best); err != nil {
			if guess {
				errors.As(err, &h.trouble)
				if handled, err := h.guessed(ctx, best, err, h.list); err != nil && handled {
					return err
				} else if handled {
					best.tried = false
					misses++
					continue
				}
			}
			if late(err, &h.trouble) {
				if h.coming == nil {
					h.coming = map[release.Ref]*candidate{}
				}
				for _, r := range best.refs {
					if h.coming[r] == nil {
						h.coming[r] = best
					}
				}
				continue
			}
			rejected := best.v.Rejected
			if err := h.failed(ctx, best, err, h.x.ID, h.x.Info.Title); err != nil {
				return err
			}
			if best.elsewhere(guess, err, rejected) {
				best.tried = false
				misses++
				continue
			}
			if h.t.own == nil || best.service != h.t.own {
				fails++
				continue
			}
			for _, r := range best.refs {
				h.posts[r]++
			}
			if g := best.v.Info.Group; g != "" && best.nofile == "" {
				h.groups[g]++
			}
			if best.nofile != "" { // a limit, or an indexer that's down, so no use in going on
				fails++
			}
		}
	}
	return nil
}

// improves reports whether a release may replace what an episode has now.
func (h *hunt) improves(ctx context.Context, c *candidate, e *Episode, parts int) bool {
	if h.q.Hash == "" && h.wrongs[e.ref()][c.r.Hash] {
		return false
	}
	if e.link == "" || e.Copy.Health == wrong {
		return true
	}
	if h.q.Hash != "" {
		return h.q.Anyway || e.Copy.bad() || !h.hold(ctx, e)
	}
	half := parts > 1 && len(e.Copy.parts) == 0 && e.Copy.sure < 2 // what's there may be the first part alone
	if c.r.Hash == e.Copy.Hash && !e.Copy.bad() {
		return half && !h.hold(ctx, e)
	}
	bad, known := h.broken[e.ref()]
	if !known {
		bad = files.Prove(ctx, e.link) != nil && ctx.Err() == nil
		h.broken[e.ref()] = bad
	}
	if bad { // the health checks see to it, unless a person is asking
		return !h.q.Upgrade
	}
	share := int64(0) // how many episodes the file holds
	for _, o := range h.season.Episodes {
		if o.link == e.link {
			share++
		}
	}
	v := h.series.Current(e.Copy.Title, e.Copy.Size/max(share, 1), e.ref(), h.profile, []string{"en"})
	now := v.Score() + h.held(e.Copy)
	if v.Rejected != "" && e.Copy.Manual {
		now = 100
	}
	if e.Copy.Doubt != "" && !e.Copy.Manual { // something that fits is worth more
		now -= 2 * betterBy
	}
	return !c.last && c.hope() >= now+betterBy && !h.hold(ctx, e)
}

// missing lists the episodes still being looked for.
func (h *hunt) missing() string {
	var refs []release.Ref
	for r := range h.left {
		refs = append(refs, r)
	}
	return part(refs...)
}

// take adds a cached release, proves that its episodes play, and only then links them.
func (h *hunt) take(ctx context.Context, c *candidate) error {
	tell(ctx, func(y *tally) { y.tried++ })
	defer clock(ctx, func(y *tally) *time.Duration { return &y.ready })()
	dir, list, added, err := h.obtain(ctx, h.t, c)
	if err != nil {
		return err
	}
	// Usually one file holds one episode, but some hold two.
	groups := map[string][]*Episode{}
	about := map[string]held{}
	sorted := h.series.Sort(list, c.r.Title)
	found := sorted.Files
	for r, f := range found {
		if e := h.left[r]; e != nil && h.improves(ctx, c, e, len(sorted.Parts[r])) {
			groups[f.Name] = append(groups[f.Name], e)
			about[f.Name] = holding(dir, sorted, r)
		}
	}
	for r := range found {
		if e := h.left[r]; len(groups) == 0 && e != nil && e.link != "" && h.hold(ctx, e) {
			return errPlaying
		}
	}
	if len(groups) == 0 {
		if len(found) > 0 || h.season.Number == 0 || len(h.x.Info.Namesakes) > 0 { // it may still suit another show, or other specials
			c.lacks = h.missing()
		}
		return &adapter.Refused{Message: "Its files don't match these episodes."}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	var trouble error
	names, slots := []string{}, make(chan struct{}, 3)
	for name := range groups {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			err := proveParts(ctx, filepath.Join(dir, name), about[name].parts, c.usenet())
			mu.Lock()
			defer mu.Unlock()
			var no *adapter.Refused
			if err == nil {
				names = append(names, name)
			} else if !errors.As(err, &no) || trouble == nil {
				trouble = err
			}
		})
	}
	wg.Wait()
	if len(names) == 0 {
		return trouble
	}
	slices.Sort(names)
	event := "show.linked"
	if h.q.Hash == "" && !h.q.Repair && !slices.ContainsFunc(names, func(n string) bool {
		return slices.ContainsFunc(groups[n], func(e *Episode) bool { return e.link == "" || e.Copy.bad() || h.broken[e.ref()] })
	}) {
		event = "show.upgraded"
	}
	seen, err := h.sample(ctx, dir, names, groups, about)
	if err != nil {
		return err
	}
	if err := h.place(ctx, c, dir, names, groups, about, added, event); err != nil {
		return err
	}
	return h.measure(ctx, h.x, slices.Concat(slices.Collect(maps.Values(groups))...), seen)
}

// place links files that were just proven, and records them.
func (h *hunt) place(ctx context.Context, c *candidate, dir string, names []string, groups map[string][]*Episode, about map[string]held, added bool, event string) error {
	keep := h.keepsBackups(ctx)
	// From here on, finish even if the show is being removed: a half-made link would be left behind.
	outer := ctx
	if outer.Err() != nil {
		return outer.Err()
	}
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer stop()
	var linked []*Episode
	stale, changed, moved := map[string]bool{}, map[string]bool{}, map[string]string{}
	links := map[*Episode]string{}
	for _, name := range names {
		es := groups[name]
		slices.SortFunc(es, func(a, b *Episode) int { return a.Number - b.Number })
		path, err := h.link(ctx, es, filepath.Join(dir, name), c, about[name].parts)
		if err != nil {
			return err
		}
		for _, e := range es {
			if e.link != "" && e.link != path {
				stale[e.link] = true
				moved[e.link] = path
			}
			if e.link != "" && e.Copy != nil && (e.Copy.Title != c.r.Title || filepath.Base(e.Copy.target) != filepath.Base(name) || len(e.Copy.parts) != len(about[name].parts)) {
				changed[path] = true
			}
			links[e] = path
			linked = append(linked, e)
		}
	}
	points, _ := json.Marshal(append([]release.Point{}, c.v.Points...))
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := h.Now().Unix()
	if _, err := tx.ExecContext(ctx, "UPDATE shows SET folder=? WHERE id=?", h.x.folder, h.x.ID); err != nil {
		return err
	}
	var refs []release.Ref
	for _, name := range names {
		for n, e := range groups[name] {
			if err := h.demote(ctx, tx, "episode_copies", "show_id", h.x.ID, e.ref(), c.service.ID, keep, event == showStoodIn); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO episode_copies(show_id,season,number,service_id,service,hash,title,target,size,score,points,manual,added,linked_at,ok_at,looked_at,check_at,parts,sure,doubt,named) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
				h.x.ID, e.Season, e.Number, c.service.ID, c.service.Name, c.r.Hash, c.r.Title, filepath.Join(dir, name), about[name].size, c.score, string(points), h.q.Hash != "", added, now, now, now, now+24*3600, packed(about[name].parts), about[name].sure, about[name].doubt, about[name].named); err != nil {
				return err
			}
			size := about[name].size
			if n > 0 || event == "show.switched" || event == showStoodIn || h.q.Order { // one file with several episodes, or one that came in as a backup before
				size = 0
			}
			if err := arrive(ctx, tx, now, true, h.x.ID, e.ref(), false, size); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE episodes SET link=?, note='', misses=0, next_at=0 WHERE show_id=? AND season=? AND number=?", links[e], h.x.ID, e.Season, e.Number); err != nil {
				return err
			}
			refs = append(refs, e.ref())
		}
	}
	actor := events.System
	if h.q.Hash != "" {
		if err := pardon(ctx, tx, c.r.Hash, h.x.ID, refs...); err != nil {
			return err
		}
	}
	if h.q.Hash != "" || h.q.Order {
		actor = h.q.Actor
	}
	label := release.Label(refs)
	if err := events.AddAbout(ctx, tx, h.x.ID, part(refs...), actor, event, h.x.Info.Title, fmt.Sprintf("%s: %s on %s", label, c.r.Title, c.service.Name)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	tell(ctx, func(y *tally) { y.linked += len(linked) })
	h.recounted(ctx, h.x.ID)
	for _, e := range linked {
		e.link = links[e]
		delete(h.left, e.ref())
	}
	for old := range stale { // a file name can change with its format, or stop holding two episodes
		var used bool
		if err := h.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM episodes WHERE show_id=? AND link=?)", h.x.ID, old).Scan(&used); err != nil || used {
			continue
		}
		follow(old, moved[old])
		if err := unlinkEpisode(old); err != nil {
			h.log.Error("could not remove the old link", "path", old, "error", err)
		}
	}
	h.dropSubtitles(ctx, slices.Collect(maps.Keys(changed))...)
	h.hub.Publish(ShowTopic)
	h.hub.Publish(HealthTopic)
	for _, name := range names {
		if err := files.Write(details(links[groups[name][0]]), episodeNFO(groups[name])); err != nil {
			h.log.Warn("could not write episode details", "error", err)
		}
	}
	h.dressShow(outer, h.x)
	h.tell(outer, h.x.ID, h.x.folder)
	return nil
}

var plainTitle = regexp.MustCompile(`(?i)^(tba|tbd|episode \d+)?$`)

// link puts the file in the library, keeping its name where possible. Titles get corrected after
// airing, and a new name could cost people what they've watched.
func (h *hunt) link(ctx context.Context, es []*Episode, target string, c *candidate, parts []piece) (string, error) {
	p, err := h.naming(ctx, naming.Shows)
	if err != nil {
		return "", err
	}
	list, err := h.episodes(ctx, h.x.ID)
	if err != nil {
		return "", err
	}
	facts := episodeFacts(&h.x.Info, es, earlier(list, es[0].Season))
	folder := h.x.folder
	if folder == "" {
		if folder, err = h.newFolder(ctx, h.t.set.Shows, p, facts, h.x.ID); err != nil {
			return "", err
		}
	}
	if _, err := os.Stat(filepath.Dir(folder)); err != nil {
		return "", &Stop{"The shows folder can't be reached. Check it in Settings."}
	}
	dir := filepath.Join(folder, p.SeasonName(facts))
	was, used := facts, map[string]bool{}
	was.Episodes = nil
	for _, season := range list {
		for _, e := range season.Episodes {
			if e.link == "" {
				continue
			}
			if e.Season == es[0].Season { // a season stays in one folder, whatever new ones are called
				dir = filepath.Dir(e.link)
			}
			switch {
			case e.link == es[0].link && es[0].link != "":
				was.Episodes = append(was.Episodes, e.Number)
			case !slices.ContainsFunc(es, func(o *Episode) bool { return o.ref() == e.ref() }):
				used[e.link] = true
			}
		}
	}
	if err := os.MkdirAll(dir, 0o775); err != nil {
		h.log.Error("could not create a show's folder", "error", err)
		return "", &Stop{"Cachearr can't write to the shows folder. Check its permissions."}
	}
	new := &fileFacts{c.r.Title, target, c.service.Name, len(parts) > 1}
	path := nameFor(p, dir, new.into(facts), es[0].Copy.facts().into(was), es[0].link, filepath.Ext(target))
	if used[path] {
		path = filepath.Join(filepath.Dir(path), coded(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), new.into(facts))+filepath.Ext(path))
	}
	if err := linkAll(target, path, parts); err != nil {
		h.log.Error("could not link an episode", "error", err)
		return "", &Stop{"Cachearr couldn't create the link. A real file may already be there, or the folder may be read-only."}
	}
	h.x.folder = folder
	return path, nil
}

func (h *hunt) save(ctx context.Context) error {
	sortCandidates(h.list)
	// Sites also return other seasons and episodes, which are no use here.
	list := slices.DeleteFunc(slices.Clone(h.list), func(c *candidate) bool {
		return !slices.ContainsFunc(slices.Concat(c.refs, h.series.Holds(c.r.Title)), func(r release.Ref) bool {
			return r.Season == h.season.Number && (h.q.Episode == 0 || r.Number == h.q.Episode)
		})
	})
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Later rounds and automatic searches look for less, so what they find is added to the list.
	now := h.Now().Unix()
	type row struct {
		ShowResult
		points string
		at     int64
		usenet bool
	}
	var all []row
	for _, c := range list {
		points, _ := json.Marshal(append([]release.Point{}, c.v.Points...))
		x := row{ShowResult{Result: Result{Hash: c.r.Hash, Title: c.r.Title, Indexer: c.r.Indexer, Size: c.r.Size, Score: c.score, Reason: c.v.Rejected, Untried: c.waits(h.t)}, Covers: release.Label(c.refs)}, string(points), now, c.r.Usenet}
		if c.service != nil && c.r.Hash != "" {
			x.Service = c.service.Name
		}
		all = append(all, x)
	}
	if h.q.Rest || h.q.Actor == "" || h.q.Hash != "" {
		rows, err := tx.QueryContext(ctx, "SELECT hash,title,indexer,size,score,points,service,reason,covers,untried,at FROM episode_results WHERE show_id=? AND season=? AND number=? AND at>? ORDER BY place", h.x.ID, h.season.Number, h.q.Episode, now-24*3600)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x row
			if err := rows.Scan(&x.Hash, &x.Title, &x.Indexer, &x.Size, &x.Score, &x.points, &x.Service, &x.Reason, &x.Covers, &x.Untried, &x.at); err != nil {
				return err
			}
			x.usenet = x.Hash == "" || release.IsNZB(x.Hash)
			if !slices.ContainsFunc(all, func(o row) bool {
				return x.Hash != "" && o.Hash == x.Hash || o.Title == x.Title && o.Indexer == x.Indexer && (x.Hash == "" || o.Hash == "")
			}) {
				all = append(all, x)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		place := func(x row) int {
			switch {
			case x.Reason != "":
				return 2
			case x.Service != "":
				return 0
			}
			return 1
		}
		slices.SortStableFunc(all, func(a, b row) int { return cmp.Or(place(a)-place(b), b.Score-a.Score) })
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM episode_results WHERE show_id=? AND season=? AND number=?", h.x.ID, h.season.Number, h.q.Episode); err != nil {
		return err
	}
	for n, x := range listed(all, func(x row) bool { return x.usenet }) {
		if _, err := tx.ExecContext(ctx, "INSERT INTO episode_results(show_id,season,number,place,hash,title,indexer,size,score,points,service,reason,covers,untried,at) SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM shows WHERE id=?)",
			h.x.ID, h.season.Number, h.q.Episode, n, x.Hash, x.Title, x.Indexer, x.Size, x.Score, x.points, x.Service, x.Reason, x.Covers, x.Untried, x.at, h.x.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func episodeNFO(es []*Episode) []byte {
	out := []byte(xml.Header)
	for _, e := range es {
		b, _ := xml.MarshalIndent(struct {
			XMLName xml.Name `xml:"episodedetails"`
			Title   string   `xml:"title"`
			Season  int      `xml:"season"`
			Episode int      `xml:"episode"`
			Plot    string   `xml:"plot,omitempty"`
			Runtime int      `xml:"runtime,omitempty"`
			Aired   string   `xml:"aired,omitempty"`
		}{Title: e.Title, Season: e.Season, Episode: e.Number, Plot: e.Overview, Runtime: e.Runtime, Aired: e.Aired}, "", "  ")
		out = append(append(out, b...), '\n')
	}
	return out
}

// dressShow writes the show's details and pictures.
func (s *Service) dressShow(ctx context.Context, x *Show) {
	i := x.Info
	d := struct {
		XMLName  xml.Name   `xml:"tvshow"`
		Title    string     `xml:"title"`
		Original string     `xml:"originaltitle,omitempty"`
		Year     int        `xml:"year,omitempty"`
		Plot     string     `xml:"plot,omitempty"`
		First    string     `xml:"premiered,omitempty"`
		Status   string     `xml:"status,omitempty"`
		Genres   []string   `xml:"genre"`
		Studios  []string   `xml:"studio"`
		TMDB     int        `xml:"tmdbid"`
		IDs      []uniqueID `xml:"uniqueid"`
	}{Title: cmp.Or(i.Listed, i.Title), Original: i.Original, Year: i.Year, Plot: i.Overview, First: i.First, Status: i.Stage, Genres: i.Genres, Studios: i.Networks, TMDB: i.TMDB,
		IDs: []uniqueID{{"tmdb", true, fmt.Sprint(i.TMDB)}}}
	if i.TVDB > 0 {
		d.IDs = append(d.IDs, uniqueID{"tvdb", false, fmt.Sprint(i.TVDB)})
	}
	if i.IMDB != "" {
		d.IDs = append(d.IDs, uniqueID{"imdb", false, i.IMDB})
	}
	b, _ := xml.MarshalIndent(d, "", "  ")
	if err := files.Write(filepath.Join(x.folder, "tvshow.nfo"), append([]byte(xml.Header), append(b, '\n')...)); err != nil {
		s.log.Warn("could not write show details", "error", err)
	}
	s.pictures(ctx, x.folder, i.Poster, i.Backdrop)
}
