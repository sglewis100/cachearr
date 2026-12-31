package library

import (
	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/files"
	"cachearr/internal/jobs"
	"cachearr/internal/release"
	"cachearr/internal/remote"
	"cachearr/internal/sports"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type sportRequest struct {
	ID    string
	Hash  string // the one release a person chose
	Actor string // "" if nobody asked
}

// extrasUntil is how long other parts, condensed games and highlights are looked for once the event itself is here.
const extrasUntil = 14 * 24 * time.Hour

// sportsDue starts the searches whose time has come, the latest events first.
func (s *Service) sportsDue(ctx context.Context) error {
	if err := s.settleScores(ctx); err != nil {
		return err
	}
	now := s.Now()
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET status='wanted',note='',next_at=?1 WHERE status='waiting' AND ends<=?1 AND gone=0", now.Unix()); err != nil {
		return err
	}
	set, err := s.SportSettings(ctx)
	if err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE sport_events SET status='stopped',next_at=0,note='No longer looking: '||(SELECT CASE WHEN l.lost<0 THEN ?1 ELSE l.lost END FROM sport_leagues l WHERE l.id=league_id)||' days have passed.'
		WHERE status='wanted' AND always=0 AND by_hand<>2 AND NOT EXISTS (SELECT 1 FROM sport_programs p WHERE p.id=program_id AND p.always=1)
		AND ends<?2-86400*(SELECT CASE WHEN l.lost<0 THEN ?1 ELSE l.lost END+1 FROM sport_leagues l WHERE l.id=league_id)`, set.Lost, now.Unix()); err != nil {
		return err
	}
	list, err := s.eventIDs(ctx, "SELECT id FROM sport_events WHERE gone=0 AND status IN ('wanted','available') AND next_at>0 AND next_at<=? AND by_hand<>2 ORDER BY ends DESC LIMIT 20", now.Unix())
	if err != nil {
		return err
	}
	more, err := s.eventIDs(ctx, "SELECT id FROM sport_events WHERE gone=0 AND status='wanted' AND next_at>0 AND next_at<=? AND by_hand=2 ORDER BY ends DESC LIMIT ?", now.Unix(), inTurns)
	if err != nil {
		return err
	}
	list = append(list, more...)
	for _, id := range list {
		if err := s.queueEvent(ctx, sportRequest{ID: id}, 0); err != nil {
			return err
		}
	}
	jobs.Say(ctx, searching(len(list), "event"))
	stuck, err := s.eventIDs(ctx, "SELECT id FROM sport_events WHERE status='working'")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range stuck { // a crash left it like this
		if s.busy[id] == nil {
			if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET status=CASE WHEN EXISTS(SELECT 1 FROM sport_files WHERE event_id=id) THEN 'available' ELSE 'wanted' END,note='',next_at=? WHERE id=? AND status='working'", now.Unix(), id); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) queueEvent(ctx context.Context, q sportRequest, priority int) error {
	return s.queue.Add(ctx, jobs.Job{Type: jobSportSearch, Payload: q, Key: jobSportSearch + " " + q.ID + " " + q.Hash, Priority: priority})
}

// SearchEvent is a person asking for an event, whatever was decided about it before.
func (s *Service) SearchEvent(ctx context.Context, actor, id, hash string) error {
	e, err := s.sportEvent(ctx, id)
	if err != nil {
		return err
	}
	if msg, err := s.MissingSports(ctx); err != nil || msg != "" {
		return cmp.Or(err, error(&Stop{msg}))
	}
	if hash != "" {
		var n int
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sport_results WHERE event_id=? AND hash=? AND service<>''", id, hash).Scan(&n); err != nil {
			return err
		} else if n == 0 {
			return &Stop{"That release is no longer in the results. Search again first."}
		}
	}
	if e.Ends > s.Now().Unix() {
		return &Stop{"This event isn't over yet."}
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET by_hand=CASE WHEN status IN ('skipped','stopped') THEN 1 ELSE by_hand END,counted=CASE WHEN status='skipped' AND counted=0 THEN 2 ELSE counted END,status='working',note='Waiting for its turn.' WHERE id=?", id); err != nil {
		return err
	}
	s.hub.Publish(SportTopic)
	return s.queueEvent(ctx, sportRequest{id, hash, actor}, 9)
}

// wantedParts lists what an event should have. The core ones are the event itself, the others come beside it.
func (e *SportEvent) wantedParts(l *Following) (core, extra []string) {
	switch {
	case e.Home == "" || l.Length == "full" || l.Length == "":
		core = e.spec.Parts
	case l.Length == "condensed":
		core = []string{sports.Condensed}
	default:
		core, extra = e.spec.Parts, []string{sports.Condensed}
	}
	if l.Highlights {
		extra = append(extra, sports.Highlights)
	}
	return core, extra
}

// lacks lists the parts that aren't here yet, those that matter most first.
func (e *SportEvent) lacks(l *Following) (out []string) {
	core, extra := e.wantedParts(l)
	have := func(p string) bool {
		return slices.ContainsFunc(e.Files, func(f *SportFile) bool { return f.Part == p })
	}
	if !have(sports.Full) {
		for _, p := range slices.Backward(core) { // the main card is the event
			if !have(p) {
				out = append(out, p)
			}
		}
	}
	for _, p := range extra {
		if !have(p) {
			out = append(out, p)
		}
	}
	return
}

// eventAgain is when to look next: often in the first hours after an event, and less and less after that.
func (s *Service) eventAgain(e *SportEvent) time.Duration {
	switch since := s.Now().Sub(time.Unix(e.Ends, 0)); {
	case since < 12*time.Hour:
		return time.Hour
	case since < 3*24*time.Hour:
		return 3 * time.Hour
	case since < 14*24*time.Hour:
		return 12 * time.Hour
	case since < 90*24*time.Hour:
		return 3 * 24 * time.Hour
	}
	return 14 * 24 * time.Hour
}

func (s *Service) searchEvent(ctx context.Context, q sportRequest) error {
	ctx, done, err := s.claim(ctx, q.ID, false)
	if err != nil {
		return err
	}
	defer done()
	e, err := s.sportEvent(ctx, q.ID)
	if err != nil {
		return err
	}
	l, err := s.league(ctx, e.LeagueID)
	if err != nil {
		return err
	}
	if q.Actor == "" && e.Status != "wanted" && e.Status != "available" && e.Status != "working" {
		return nil
	}
	count, bad := collecting(ctx)
	err = s.runEvent(count, e, l, q)
	bad.write(ctx, s, e.ID, e.Name)
	var stop *Stop
	var out *remote.Outage
	switch {
	case err == nil:
		return nil
	case errors.Is(ctx.Err(), context.Canceled):
		return ctx.Err()
	case errors.As(err, &stop):
		return s.settleEvent(ctx, e, stop.Message, time.Hour)
	case errors.As(err, &out) && out.Late:
		return s.settleEvent(ctx, e, out.Message, lookAgain)
	case errors.As(err, &out):
		return s.settleEvent(ctx, e, out.Message+" Cachearr will try again in 15 minutes.", 15*time.Minute)
	}
	return errors.Join(err, s.settleEvent(ctx, e, "Something went wrong. Cachearr will try again soon.", 15*time.Minute))
}

// settleEvent ends a search, and plans the next one unless everything is here.
func (s *Service) settleEvent(ctx context.Context, e *SportEvent, note string, next time.Duration) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	at := int64(0)
	if next > 0 {
		at = s.Now().Add(next).Unix()
	}
	_, err := s.db.ExecContext(ctx, "UPDATE sport_events SET status=CASE WHEN EXISTS(SELECT 1 FROM sport_files WHERE event_id=?1) THEN 'available' ELSE 'wanted' END,note=?2,next_at=?3 WHERE id=?1", e.ID, note, at)
	s.hub.Publish(SportTopic)
	return err
}

func (s *Service) noteEvent(ctx context.Context, id, text string) {
	s.db.ExecContext(ctx, "UPDATE sport_events SET status='working',note=? WHERE id=?", text, id)
	s.hub.Publish(SportTopic)
}

func (s *Service) runEvent(ctx context.Context, e *SportEvent, l *Following, q sportRequest) error {
	t, err := s.toolsFor(ctx, s.MissingSports)
	if err != nil {
		return err
	}
	t.pick = q.Hash
	profile, _, err := s.findProfile(ctx, cmp.Or(e.Profile, l.Profile, t.set.Profile))
	if err != nil {
		return err
	}
	lacks := e.lacks(l)
	if len(lacks) == 0 && q.Actor == "" {
		return s.settleEvent(ctx, e, "", 0)
	}
	parts := map[*candidate]string{}
	var list []*candidate
	for n, words := range e.spec.Queries {
		if n > 0 && slices.ContainsFunc(list, func(c *candidate) bool {
			return c.ready() && c.v.Rejected == "" && (parts[c] == sports.Full || parts[c] == lacks0(lacks))
		}) {
			break
		}
		s.noteEvent(ctx, e.ID, "Searching your indexers.")
		fresh, err := s.gather(ctx, t, func(x adapter.IndexerService) ([]adapter.Release, error) {
			return x.Search(ctx, words, false, t.usenet())
		}, func(r adapter.Release) *candidate {
			c := &candidate{r: r}
			part, why := e.spec.Match(r.Title)
			if why != "" {
				c.v = release.Verdict{Info: release.Parse(r.Title), Rejected: why}
				return c
			}
			c.v = release.JudgeEvent(r, sports.Length(e.Sport, e.Name, part), profile)
			if p := s.broadcast(e, l, r.Title); p.Max > 0 && c.v.Rejected == "" {
				c.v.Points = append(c.v.Points, p)
			}
			parts[c] = part
			return c
		})
		if err != nil {
			return err
		}
		fresh = slices.DeleteFunc(fresh, func(c *candidate) bool { return slices.ContainsFunc(list, c.same) })
		if len(fresh) > 0 {
			s.noteEvent(ctx, e.ID, "Checking what's cached.")
		}
		if err := s.checkCache(ctx, t, fresh, func(c *candidate, list []adapter.File) string {
			_, why := e.choose(list, parts[c])
			return why
		}); err != nil {
			return err
		}
		list = append(list, fresh...)
	}
	sortCandidates(list)
	if t.failure == nil { // a day on which not everything could be asked proves nothing
		if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET searched_at=? WHERE id=?", s.Now().Unix(), e.ID); err != nil {
			return err
		}
	}
	defer func() {
		if err := s.saveEventResults(context.WithoutCancel(ctx), t, e.ID, list, parts); err != nil {
			s.log.Error("could not save search results", "error", err)
		}
	}()
	if q.Hash != "" {
		n := slices.IndexFunc(list, func(c *candidate) bool { return c.r.Hash == q.Hash })
		if n < 0 || !list[n].ready() {
			return s.settleEvent(ctx, e, "That release is no longer cached, so nothing changed.", 0)
		}
		c := list[n]
		if err := s.takeEvent(ctx, t, e, l, c, parts[c], nil, q); err != nil {
			var no *adapter.Refused
			if errors.As(err, &no) {
				return s.settleEvent(ctx, e, "That release didn't work, so nothing changed. "+no.Message, 0)
			}
			return err
		}
		return s.finishEvent(ctx, e, l, "")
	}
	failed, misses := 0, 0
	var trouble, wait *remote.Outage
	for _, need := range lacks {
		if !slices.Contains(e.lacks(l), need) { // it came with another part
			continue
		}
		usable := []*candidate{}
		for _, c := range list {
			full := parts[c] == sports.Full && !slices.ContainsFunc(e.Files, func(f *SportFile) bool { return slices.Contains(e.spec.Parts, f.Part) }) && slices.Contains(e.spec.Parts, need)
			if c.ready() && c.v.Rejected == "" && (parts[c] == need || full) {
				usable = append(usable, c)
			}
		}
		s.there(ctx, t, usable)
		slices.SortStableFunc(usable, func(a, b *candidate) int { return b.order() - a.order() })
		for n, fails := 0, 0; n < len(usable) && fails < tries; {
			c := usable[n]
			if !c.ready() || c.v.Rejected != "" || c.service == nil && misses >= t.budget() || wait != nil && t.slow(c) {
				n++
				continue
			}
			guess := c.guess()
			s.noteEvent(ctx, e.ID, map[bool]string{true: "Trying a release on ", false: "Getting it ready on "}[guess]+c.service.Name+".")
			err := s.takeEvent(ctx, t, e, l, c, parts[c], lacks, q)
			if err == nil {
				break
			}
			if guess {
				errors.As(err, &trouble)
				if handled, err := s.guessed(ctx, c, err, list); err != nil && handled {
					return err
				} else if handled {
					misses++
					continue
				}
			}
			if late(err, &wait) {
				n++
				continue
			}
			rejected := c.v.Rejected
			if err := s.failed(ctx, c, err, e.ID, e.Name); err != nil {
				return err
			}
			if c.elsewhere(guess, err, rejected) {
				misses++
				continue
			}
			n, fails, failed = n+1, fails+1, failed+1
		}
	}
	if len(e.Files) == 0 {
		if wait != nil {
			return wait
		}
		if trouble == nil {
			errors.As(t.failure, &trouble)
		}
		if trouble != nil && failed == 0 {
			return trouble
		}
	}
	note := "Nothing found yet."
	switch ok := slices.IndexFunc(list, func(c *candidate) bool { return c.v.Rejected == "" }); {
	case t.nofile != "":
		note = t.nofile
	case failed > 0:
		note = "The releases found didn't work."
	case ok >= 0:
		note = "Releases exist, but none are cached yet."
	case ok < 0 && slices.ContainsFunc(list, func(c *candidate) bool { return c.capped }):
		note = overLimits
	case slices.ContainsFunc(list, func(c *candidate) bool { return c.v.Blocked }):
		note = "The only suitable releases are blocked by the quality profile."
	}
	return s.finishEvent(ctx, e, l, note)
}

func lacks0(list []string) string {
	if len(list) == 0 {
		return sports.Whole
	}
	return list[0]
}

// finishEvent settles an event after a search that got through.
func (s *Service) finishEvent(ctx context.Context, e *SportEvent, l *Following, note string) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET by_hand=1 WHERE id=? AND by_hand=?", e.ID, asked); err != nil { // it had its turn
		return err
	}
	lacks := e.lacks(l)
	if len(e.Files) == 0 {
		_, err := s.db.ExecContext(ctx, "UPDATE sport_events SET misses=misses+1 WHERE id=?", e.ID)
		if set, bad := s.SportSettings(ctx); bad != nil {
			return bad
		} else if lost := map[bool]int{true: set.Lost, false: l.Lost}[l.Lost < 0]; !e.Always && !e.AllAlways && e.Day < s.Now().AddDate(0, 0, -lost).Format(day) { // a person asked for one more look
			_, bad := s.db.ExecContext(ctx, "UPDATE sport_events SET status='stopped',next_at=0,note=? WHERE id=?", note+" It's more than "+plural(lost, "day")+" old, so Cachearr doesn't keep looking.", e.ID)
			s.hub.Publish(SportTopic)
			return errors.Join(err, bad)
		}
		return errors.Join(err, s.settleEvent(ctx, e, note+" Cachearr will keep looking.", s.eventAgain(e)))
	}
	if len(lacks) == 0 || s.Now().Sub(time.Unix(e.Ends, 0)) > extrasUntil {
		return s.settleEvent(ctx, e, "", 0)
	}
	return s.settleEvent(ctx, e, "", s.eventAgain(e))
}

// broadcast gives points for whose broadcast of a game it is. A followed team's own comes first.
func (s *Service) broadcast(e *SportEvent, l *Following, name string) release.Point {
	if e.Home == "" {
		return release.Point{}
	}
	p := release.Point{Label: "Broadcast", Value: "Not stated", Got: 5, Max: 10}
	follows := func(team string) bool {
		return slices.ContainsFunc(l.Teams, func(t SportTeam) bool { return t.Name == team })
	}
	home, away := follows(e.Home), follows(e.Away)
	switch f := e.spec.Feed(name); {
	case f == "":
	case f == "national":
		p.Value, p.Got = "National", 4
	default:
		team, mine, other := e.Home, home, away
		if f == "away" {
			team, mine, other = e.Away, away, home
		}
		p.Value, p.Got = team, 2
		if mine && !other {
			p.Value, p.Got = team+", which you follow", 10
		} else if mine == other && f == l.Feed {
			p.Got = 8
		}
	}
	return p
}

type pickedFile struct {
	part string
	file adapter.File
}

// choose picks the files of a release that are the event, or says why it can't.
func (e *SportEvent) choose(list []adapter.File, part string) ([]pickedFile, string) {
	var videos []adapter.File
	for _, f := range list {
		if release.IsVideo(f.Name) && !strings.Contains(strings.ToLower(path.Base(f.Name)), "sample") {
			videos = append(videos, f)
		}
	}
	if len(videos) == 0 {
		if slices.ContainsFunc(list, func(f adapter.File) bool { return strings.HasSuffix(strings.ToLower(f.Name), ".rar") }) {
			return nil, "The event is packed inside an archive."
		}
		return nil, "It has no video file."
	}
	slices.SortStableFunc(videos, func(a, b adapter.File) int {
		return cmp.Or(cmp.Compare(b.Size, a.Size), strings.Compare(a.Name, b.Name))
	})
	if len(videos) == 1 || videos[1].Size < videos[0].Size/5 {
		return []pickedFile{{part, videos[0]}}, ""
	}
	by := map[string]pickedFile{}
	for _, f := range videos { // each by its own name
		base := path.Base(f.Name)
		p, why := e.spec.Match(strings.TrimSuffix(base, path.Ext(base)))
		if why != "" {
			continue
		}
		if _, two := by[p]; two {
			return nil, "It has several large videos, and it isn't clear which is the event."
		}
		by[p] = pickedFile{p, f}
	}
	if x, ok := by[part]; ok {
		return []pickedFile{x}, ""
	}
	var out []pickedFile
	if part == sports.Full { // a file for each part
		for _, p := range e.spec.Parts {
			if x, ok := by[p]; ok {
				out = append(out, x)
			}
		}
		if len(out) > 1 {
			return out, ""
		}
	}
	return nil, "It has several large videos, and it isn't clear which is the event."
}

// takeEvent adds a release, proves that it plays, and links what the event lacks. Without a list, it replaces
// what's there.
func (s *Service) takeEvent(ctx context.Context, t *tools, e *SportEvent, l *Following, c *candidate, part string, lacks []string, q sportRequest) error {
	dir, list, _, err := s.obtain(ctx, t, c)
	if err != nil {
		return err
	}
	some, why := e.choose(list, part)
	if why != "" {
		return &adapter.Refused{Message: why}
	}
	if q.Hash == "" && part != sports.Full && len(some) > 1 {
		some = slices.DeleteFunc(some, func(x pickedFile) bool { return !slices.Contains(lacks, x.part) })
	}
	for _, x := range some {
		if err := prove(ctx, filepath.Join(dir, x.file.Name), c.usenet()); err != nil {
			return err
		}
	}
	if s.eventPlaying(ctx, e) && q.Hash != "" {
		return errPlaying
	}
	return s.placeEvent(ctx, e, l, c, dir, some, q)
}

// eventPlaying reports whether a media server is playing one of the event's files.
func (s *Service) eventPlaying(ctx context.Context, e *SportEvent) bool {
	if len(e.Files) == 0 {
		return false
	}
	list, _ := s.nowPlaying(ctx)
	return slices.ContainsFunc(list, func(p adapter.Playing) bool {
		return slices.ContainsFunc(e.Files, func(f *SportFile) bool {
			return bare(p.Title) == bare(f.shown) && (!p.Episode || p.Season == f.season && p.Number == f.number)
		})
	})
}

func (s *Service) placeEvent(outer context.Context, e *SportEvent, l *Following, c *candidate, dir string, some []pickedFile, q sportRequest) error {
	if outer.Err() != nil {
		return outer.Err()
	}
	ctx, stop := context.WithTimeout(context.WithoutCancel(outer), 60*time.Second)
	defer stop()
	before := slices.Clone(e.Files)
	now := s.Now()
	points, _ := json.Marshal(append([]release.Point{}, c.v.Points...))
	var fresh []*SportFile
	for _, x := range some {
		fresh = append(fresh, &SportFile{Part: x.part, serviceID: c.service.ID, Service: c.service.Name, Hash: c.r.Hash, Release: c.r.Title, target: filepath.Join(dir, x.file.Name), Size: x.file.Size, Score: c.score, Points: points, Manual: q.Hash != "", LinkedAt: now.Unix()})
	}
	// The whole event in one file takes the place of its parts, and the other way round.
	core := func(p string) bool { return p == sports.Full || slices.Contains(e.spec.Parts, p) }
	gone := slices.DeleteFunc(slices.Clone(before), func(f *SportFile) bool {
		return !slices.ContainsFunc(fresh, func(n *SportFile) bool {
			return n.Part == f.Part || core(f.Part) && core(n.Part) && (f.Part == sports.Full || n.Part == sports.Full)
		})
	})
	kept := slices.DeleteFunc(slices.Clone(before), func(f *SportFile) bool { return slices.Contains(gone, f) })
	s.linking.Lock()
	defer s.linking.Unlock()
	e.Files = append(kept, fresh...)
	if err := s.arrange(ctx, e, l, fresh); err != nil {
		e.Files = before
		return err
	}
	for _, f := range fresh {
		if err := s.linkEvent(f); err != nil {
			e.Files = before
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, f := range gone {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sport_files WHERE event_id=? AND part=?", e.ID, f.Part); err != nil {
			return err
		}
	}
	for n, f := range fresh {
		if _, err := tx.ExecContext(ctx, "INSERT INTO sport_files(event_id,part,service_id,service,hash,title,target,size,score,points,manual,link,shown,year,season,number,linked_at,check_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
			e.ID, f.Part, f.serviceID, f.Service, f.Hash, f.Release, f.target, f.Size, f.Score, string(f.Points), f.Manual, f.link, f.shown, f.year, f.season, f.number, f.LinkedAt, now.Add(24*time.Hour).Unix()); err != nil {
			return err
		}
		size := f.Size
		if n > 0 && fresh[0].target == f.target {
			size = 0
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO sport_arrivals VALUES(?,?,?,?)", now.Unix(), e.ID, f.Part, size); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sport_events SET had=1,misses=0,searched_at=? WHERE id=?", now.Unix(), e.ID); err != nil {
		return err
	}
	action, actor := "sport.linked", events.System
	if q.Hash != "" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM avoid WHERE hash=? AND until>0", c.r.Hash); err != nil {
			return err
		}
		actor = q.Actor
	}
	if err := events.AddFor(ctx, tx, e.ID, actor, action, e.Name, c.r.Title+" on "+c.service.Name); err != nil {
		return err
	}
	mains, _ := e.wantedParts(l)
	main := mains[len(mains)-1]
	if slices.ContainsFunc(fresh, func(f *SportFile) bool { return f.Part == main || f.Part == sports.Full }) && now.Before(time.Unix(e.Ends, 0).Add(sports.Window)) {
		if err := s.score(ctx, tx, e.ID, true, true); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, f := range gone {
		if !slices.ContainsFunc(e.Files, func(n *SportFile) bool { return n.link == f.link }) {
			if err := files.Unlink(f.link); err != nil {
				s.log.Error("could not remove an old link", "path", f.link, "error", err)
			}
			s.dropFolder(ctx, f)
		}
	}
	s.hub.Publish(SportTopic)
	s.dressEvent(outer, e, l, fresh)
	told := map[string]bool{}
	for _, f := range fresh {
		if dir := filepath.Dir(f.link); !told[dir] {
			told[dir] = true
			s.tell(outer, e.ID, dir)
		}
	}
	return nil
}

func (s *Service) saveEventResults(ctx context.Context, t *tools, id string, list []*candidate, parts map[*candidate]string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM sport_results WHERE event_id=?", id); err != nil {
		return err
	}
	for n, c := range listed(list, func(c *candidate) bool { return c.r.Usenet }) {
		points, _ := json.Marshal(append([]release.Point{}, c.v.Points...))
		service := ""
		if c.service != nil && c.r.Hash != "" {
			service = c.service.Name
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO sport_results SELECT ?1,?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM sport_events WHERE id=?1)",
			id, n, parts[c], c.r.Hash, c.r.Title, c.r.Indexer, c.r.Size, c.score, string(points), service, c.v.Rejected, c.waits(t)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// checkSports reads files again once a day, puts back links that were deleted, and lets go of what's broken or old.
func (s *Service) checkSports(ctx context.Context) error {
	if err := s.removeOld(ctx); err != nil {
		return err
	}
	now := s.Now()
	list, err := s.sportFiles(ctx, "WHERE check_at<=? ORDER BY check_at LIMIT 300", now.Unix())
	if err != nil {
		return err
	}
	if len(list) == 0 {
		jobs.Quiet(ctx)
		return nil
	}
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
	if err != nil {
		return err
	}
	set, err := s.savedSettings(ctx)
	if err != nil {
		return err
	}
	if names, err := files.List(ctx, set.Sports); err != nil || len(names) == 0 {
		jobs.Trouble(ctx, "The sports folder is empty or can't be read.", "/settings/library")
		return nil
	}
	for _, m := range mounts { // an empty mount says nothing about a file
		if x, ok := m.Service.(adapter.Mounter); ok && slices.ContainsFunc(list, func(f *SportFile) bool { return within(f.target, x.Root()) }) {
			if names, err := files.List(ctx, x.Root()); err != nil || len(names) == 0 {
				jobs.Trouble(ctx, m.Name+"'s mount is empty or can't be read.", "/settings/services/mounts")
				return nil
			}
		}
	}
	var broken []*SportFile
	good := 0
	for _, f := range list {
		if err := files.Prove(ctx, f.target); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			broken = append(broken, f)
			continue
		}
		good++
		if err := s.linkEvent(f); err != nil { // puts back one that was deleted
			s.log.Warn("could not put back a link", "path", f.link, "error", err)
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE sport_files SET failed_at=0,check_at=? WHERE event_id=? AND part=?", now.Add(24*time.Hour).Unix(), f.event, f.Part); err != nil {
			return err
		}
	}
	if len(broken) > 3 && len(broken) > good { // something bigger is wrong
		jobs.Trouble(ctx, "Many files can't be read, so nothing is replaced for now.", "/file-health")
		_, err := s.db.ExecContext(ctx, "UPDATE sport_files SET check_at=? WHERE check_at<=?", now.Add(time.Hour).Unix(), now.Unix())
		return err
	}
	lost := 0
	for _, f := range broken {
		if f.failedAt == 0 || now.Unix()-f.failedAt < 50*60 { // believed the second time
			if _, err := s.db.ExecContext(ctx, "UPDATE sport_files SET failed_at=CASE WHEN failed_at=0 THEN ?1 ELSE failed_at END,check_at=?1+3600 WHERE event_id=?2 AND part=?3", now.Unix(), f.event, f.Part); err != nil {
				return err
			}
			continue
		}
		c := &candidate{service: s.serviceOf(ctx, f.serviceID), r: adapter.Release{Hash: f.Hash, Title: f.Release}}
		if c.service != nil {
			if text, err := s.mountTrouble(ctx, c); err != nil {
				return err
			} else if text != "" {
				jobs.Trouble(ctx, text, "/file-health")
				return nil
			}
			if err := s.strike(ctx, s.db, c.service.Type, f.Hash, f.Release, "The file couldn't be read.", false, now); err != nil {
				return err
			}
		}
		lost++
		if err := s.dropFiles(ctx, f.event, f.Part, false); err != nil {
			return err
		}
		e, err := s.sportEvent(ctx, f.event)
		if err != nil {
			return err
		}
		if err := events.AddFor(ctx, s.db, e.ID, events.System, "sport.lost", e.Name, f.Release); err != nil {
			return err
		}
		if err := s.sortLeague(ctx, e.LeagueID); err != nil {
			return err
		}
	}
	text := plural(good, "file") + " fine"
	if lost > 0 {
		text += ", " + plural(lost, "file") + " gone"
	}
	jobs.Say(ctx, text)
	return nil
}

// removeOld takes away events that were only to be kept for a while.
func (s *Service) removeOld(ctx context.Context) error {
	set, err := s.SportSettings(ctx)
	if err != nil {
		return err
	}
	list, err := s.eventIDs(ctx, `SELECT DISTINCT e.id FROM sport_events e JOIN sport_files f ON f.event_id=e.id JOIN sport_leagues l ON l.id=e.league_id LEFT JOIN sport_programs p ON p.id=e.program_id
		WHERE e.always=0 AND COALESCE(p.always,0)=0 AND CASE WHEN l.keep<0 THEN ?1 ELSE l.keep END>0 AND NOT (l.sport='Combat' AND e.day<?3) AND e.ends<?2-86400*CASE WHEN l.keep<0 THEN ?1 ELSE l.keep END`, set.Keep, s.Now().Unix(), longAgo(s.Now().UTC())) // what's from the archives was asked for at that age
	if err != nil {
		return err
	}
	for _, id := range list {
		e, err := s.sportEvent(ctx, id)
		if err != nil {
			return err
		}
		if s.eventPlaying(ctx, e) {
			continue
		}
		if err := s.dropFiles(ctx, id, "", true); err != nil {
			return err
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE sport_events SET by_hand=-1,status='skipped',next_at=0,note='Removed because it was old enough, as set in its league or in Settings.' WHERE id=?", id); err != nil {
			return err
		}
		if err := events.AddFor(ctx, s.db, id, events.System, "sport.expired", e.Name, ""); err != nil {
			return err
		}
	}
	return nil
}
