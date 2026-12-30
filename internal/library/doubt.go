package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/files"
	"cachearr/internal/integrations"
	"cachearr/internal/preview"
	"cachearr/internal/release"
)

// Names can mislead, so what a file says about itself is compared with what it should be: the languages
// of its sound, and how long it runs. Where that disagrees, the file is linked all the same, so there's
// something to watch, and marked for a person to check.

// listen turns down a file whose sound is in none of the wanted languages. A file that can't be looked
// into passes: it was proven to play already.
func (s *Service) listen(ctx context.Context, path, original string) (*preview.Info, error) {
	x, err := s.Probe(ctx, path)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if !errors.Is(err, preview.ErrMissing) {
			s.log.Warn("could not look into a file", "path", path, "error", err)
		}
		return nil, nil
	}
	if why := foreign(x, original); why != "" {
		return nil, &adapter.Refused{Message: why, Days: 90}
	}
	return x, nil
}

func foreign(x *preview.Info, original string) string {
	var tracks []string
	for _, a := range x.Audio {
		tracks = append(tracks, a.Language)
	}
	return release.Unheard(tracks, original, []string{"en"})
}

// sample looks into one or two files of a release before any of it is linked. If those are in the wrong
// language, or none runs as long as it should in a show that shares its name with others, the release
// is turned down as a whole. A release that a person picked is taken as it is.
func (h *hunt) sample(ctx context.Context, dir string, names []string, groups map[string][]*Episode, about map[string]held) (map[string]*preview.Info, error) {
	seen := map[string]*preview.Info{}
	if h.q.Hash != "" || len(names) == 0 {
		return seen, nil
	}
	some := names[:1:1]
	if len(names) > 1 {
		some = append(some, names[len(names)/2])
	}
	all, err := h.episodes(ctx, h.x.ID)
	if err != nil {
		return nil, err
	}
	off := ""
	for _, name := range some {
		target := filepath.Join(dir, name)
		x, err := h.listen(ctx, target, h.x.Info.Language)
		if err != nil {
			return nil, err
		}
		if x == nil {
			return seen, nil
		}
		seen[target] = x
		if len(about[name].parts) > 1 {
			return seen, nil
		}
		why := lengthDoubt(all, groups[name], int(x.Seconds))
		if why == "" {
			return seen, nil
		}
		off = why
	}
	if len(h.x.Info.Namesakes) > 0 && len(some) > 1 {
		h.log.Info("a release looks like another show's", "release", some, "reason", off)
		return nil, &adapter.Refused{Message: "It looks like another show of the same name. " + off, Days: 30}
	}
	return seen, nil
}

func minutesOf(es []*Episode) (n int) {
	for _, e := range es {
		if e.Runtime == 0 {
			return 0
		}
		n += e.Runtime
	}
	return
}

// usually is how long a season's files run compared with what's listed, leaving out some episodes. It's 0
// with fewer than three files to go by.
func usually(x *Season, but []*Episode) float64 {
	var all []float64
	count := map[string]int{}
	for _, e := range x.Episodes {
		count[e.link]++
	}
	for _, e := range x.Episodes {
		if e.Copy != nil && e.Copy.Seconds > 0 && e.Runtime > 0 && count[e.link] == 1 && !slices.ContainsFunc(but, func(o *Episode) bool { return o.Number == e.Number }) {
			all = append(all, float64(e.Copy.Seconds)/60/float64(e.Runtime))
		}
	}
	if len(all) < 3 {
		return 0
	}
	slices.Sort(all)
	return all[len(all)/2]
}

// lengthDoubt compares how long a file runs with how long it should. If the season's other files are off
// by as much, it's TMDB that's wrong.
func lengthDoubt(all []*Season, es []*Episode, seconds int) string {
	should := minutesOf(es)
	if should < 5 || seconds < 60 {
		return ""
	}
	ratio := float64(seconds) / 60 / float64(should)
	if ratio > 0.6 && ratio < 1.6 {
		return ""
	}
	for _, x := range all {
		if x.Number == es[0].Season {
			if m := usually(x, es); m > 0 && ratio/m > 0.8 && ratio/m < 1.25 {
				return ""
			}
		}
	}
	what := "the episode"
	if len(es) > 1 {
		what = "these episodes together"
	}
	text := fmt.Sprintf("It runs %d minutes, but %s should run about %d.", (seconds+30)/60, what, should)
	if ratio < 1 {
		return text + " Some of it may be missing."
	}
	return text + " It may hold another episode too, or be a different one."
}

// measure looks into files that were just linked. Those from before that are fine stay as they are.
func (h *hunt) measure(ctx context.Context, x *Show, es []*Episode, seen map[string]*preview.Info) error {
	all, err := h.episodes(ctx, x.ID)
	if err != nil {
		return err
	}
	groups := map[string][]*Episode{}
	for _, e := range es {
		if _, now := episodeOf(all, e.ref()); now != nil && now.Copy != nil && now.link != "" {
			groups[now.link] = append(groups[now.link], now)
		}
	}
	ctx, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	var wg sync.WaitGroup
	turns := make(chan struct{}, 2)
	for _, list := range groups {
		wg.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			if ctx.Err() == nil {
				h.weigh(ctx, x, all, list, seen[list[0].Copy.target])
			}
		})
	}
	wg.Wait()
	return nil // what's left is looked at with the regular checks
}

// weigh looks into one linked file and records how long it runs and what's odd about it.
func (s *Service) weigh(ctx context.Context, x *Show, all []*Season, es []*Episode, first *preview.Info) (seconds int, doubt string) {
	c := es[0].Copy
	var err error
	if first == nil {
		if first, err = s.Probe(ctx, c.target); err != nil {
			return 0, ""
		}
	}
	total := first.Seconds
	for _, p := range c.parts[min(1, len(c.parts)):] {
		o, err := s.Probe(ctx, p.Target)
		if err != nil {
			return 0, ""
		}
		total += o.Seconds
	}
	seconds = max(int(total), 1)
	series := s.series(ctx, x, all)
	_, unsure := series.Look(nameOf(c.target), c.Title)
	settled := 0
	unsure = unsure && !c.renumbered()
	if c.sure == 1 || c.sure == 0 && !c.Manual {
		if doubt = foreign(first, x.Info.Language); doubt == "" {
			doubt = lengthDoubt(all, es, seconds)
		}
		short := doubt != "" && seconds < minutesOf(es)*60
		if (doubt != "" && !short || doubt == "" && c.Doubt == "" && unsure && c.sure == 0) && foreign(first, x.Info.Language) == "" {
			if words, err := s.Clips.Words(ctx, c.target, first); err == nil && words != "" {
				switch said, other := heardIn(all, es, words); {
				case said:
					doubt, settled = "", 1
				case other != "":
					doubt = strings.TrimSpace(doubt + " What's said in it fits " + other + " better.")
				}
			}
		}
	}
	// A file that calls itself a first part may still run the full length.
	whole := minutesOf(es) > 0 && float64(seconds) > 0.8*60*float64(minutesOf(es)) && strings.HasPrefix(c.Doubt, "This is only part ")
	for _, e := range es {
		if _, err := s.db.ExecContext(ctx, `UPDATE episode_copies SET seconds=?1,sure=MAX(sure,?2),doubt=CASE WHEN manual=1 OR sure=2 THEN '' WHEN ?8 THEN ?3 WHEN doubt<>'' THEN doubt ELSE ?3 END
			WHERE show_id=?4 AND season=?5 AND number=?6 AND current=1 AND target=?7`, seconds, settled, doubt, x.ID, e.Season, e.Number, c.target, whole); err != nil {
			s.log.Error("could not save what a file is like", "error", err)
			return 0, ""
		}
	}
	if doubt != "" {
		s.log.Info("a file should be checked", "show", x.Info.Title, "file", c.target, "reason", doubt)
		s.hub.Publish(ShowTopic)
		s.hub.Publish(HealthTopic)
	}
	return seconds, doubt
}

// heardIn compares what's said in a file with what TMDB tells about its episode and those around it. Only
// words that belong to one of them count.
func heardIn(all []*Season, es []*Episode, words string) (ours bool, other string) {
	tokens := func(t string) map[string]bool {
		out := map[string]bool{}
		for _, w := range strings.Fields(release.Words(t)) {
			if k := release.Key(w); len(k) >= 5 {
				out[k] = true
			}
		}
		return out
	}
	const around = 3
	var near []*Episode
	common := map[string]int{}
	about := map[*Episode]map[string]bool{}
	for _, x := range all {
		for _, e := range x.Episodes {
			about[e] = tokens(e.Title + " " + e.Overview)
			for w := range about[e] {
				common[w]++
			}
			if x.Number == es[0].Season && e.Number >= es[0].Number-around && e.Number <= es[len(es)-1].Number+around {
				near = append(near, e)
			}
		}
	}
	said := tokens(words)
	mine, best, name := 0, 0, ""
	for _, e := range near {
		n := 0
		for w := range about[e] {
			if common[w] == 1 && said[w] {
				n++
			}
		}
		if slices.ContainsFunc(es, func(o *Episode) bool { return o.ref() == e.ref() }) {
			mine += n
		} else if n > best {
			best, name = n, strings.ToLower(release.Label([]release.Ref{e.ref()})[:1])+release.Label([]release.Ref{e.ref()})[1:]
		}
	}
	switch {
	case mine >= 3 && mine >= 2*best:
		return true, ""
	case best >= 5 && mine <= 1:
		return false, name
	}
	return false, ""
}

// gauge is what the regular checks do once for every file: see how long it runs. If only the first part of
// an episode is linked and its release has the rest, that's added.
func (s *Service) gauge(ctx context.Context, f *linked, claimed bool) error {
	ctx, stop := context.WithTimeout(ctx, 3*time.Minute)
	defer stop()
	x, err := s.show(ctx, f.id)
	if err != nil {
		return err
	}
	all, err := s.episodes(ctx, f.id)
	if err != nil {
		return err
	}
	var es []*Episode
	for _, r := range f.refs {
		if _, e := episodeOf(all, r); e != nil && e.Copy != nil && e.link == f.link && e.Copy.target == f.target {
			es = append(es, e)
		}
	}
	if len(es) == 0 {
		return nil
	}
	seconds, _ := s.weigh(ctx, x, all, es, nil)
	if seconds == 0 || len(es) != 1 || len(f.parts) > 1 || float64(seconds) > 0.75*60*float64(es[0].Runtime) {
		return nil
	}
	return s.complete(ctx, x, all, es[0], claimed)
}

// complete adds the other parts of an episode from the release that its first part is from.
func (s *Service) complete(ctx context.Context, x *Show, all []*Season, e *Episode, claimed bool) error {
	dir := filepath.Dir(e.Copy.target)
	if len(e.Copy.parts) > 1 || within(e.Copy.target, x.folder) {
		return nil
	}
	list, err := files.Walk(ctx, dir)
	if err != nil {
		return nil // next time
	}
	sorted := s.series(ctx, x, all).Sort(list, e.Copy.Title)
	parts := sorted.Parts[e.ref()]
	if len(parts) < 2 || filepath.Join(dir, parts[0].Name) != e.Copy.target {
		return nil
	}
	about := holding(dir, sorted, e.ref())
	if err := proveParts(ctx, e.Copy.target, about.parts, release.IsNZB(e.Copy.Hash)); err != nil {
		return err
	}
	if !claimed {
		inner, done, ok := s.claimIdle(ctx, x.ID)
		if !ok {
			return nil
		}
		defer done()
		ctx = inner
	}
	if on, _ := s.nowPlaying(ctx); episodePlaying(on, e.ref()) {
		return nil
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	c := &candidate{r: adapter.Release{Title: e.Copy.Title, Hash: e.Copy.Hash}, service: &integrations.Ready{Name: e.Copy.Service}, score: e.Copy.Score}
	c.v.Points = e.Copy.Points
	var added bool
	if err := s.db.QueryRowContext(ctx, "SELECT service_id,added FROM episode_copies WHERE show_id=? AND season=? AND number=? AND current=1", x.ID, e.Season, e.Number).Scan(&c.service.ID, &added); err != nil {
		return err
	}
	h := &hunt{Service: s, q: showRequest{ID: x.ID, Actor: events.System}, x: x, t: &tools{set: set}, left: map[release.Ref]*Episode{}}
	if e.Copy.Manual { // it stays a person's choice
		h.q.Hash = e.Copy.Hash
	}
	name := parts[0].Name
	if err := h.place(ctx, c, dir, []string{name}, map[string][]*Episode{name: {e}}, map[string]held{name: about}, added, "show.completed"); err != nil {
		return err
	}
	return h.measure(ctx, x, []*Episode{e}, nil)
}

// Confirm is a person saying that an episode's file is the right one after all.
func (s *Service) Confirm(ctx context.Context, actor, id string, season, number int) error {
	x, err := s.show(ctx, id)
	if err != nil {
		return err
	}
	all, err := s.episodes(ctx, id)
	if err != nil {
		return err
	}
	_, e := episodeOf(all, release.Ref{Season: season, Number: number})
	if e == nil || e.link == "" {
		return ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE episode_copies SET sure=2,doubt='' WHERE show_id=? AND current=1 AND target=?", id, e.Copy.target); err != nil {
		return err
	}
	if err := events.AddAbout(ctx, tx, id, part(e.ref()), actor, "show.confirmed", x.Info.Title, release.Label([]release.Ref{e.ref()})); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(ShowTopic)
	s.hub.Publish(HealthTopic)
	return nil
}
