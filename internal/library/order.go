package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/files"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
)

// Order says what's known about a season whose releases don't all follow TMDB's numbers.
type Order struct {
	Wrong []Mixup `json:"wrong"` // linked episodes that look like another one
	Doubt []Mixup `json:"doubt"` // linked by number only, though releases differ on the numbers
}

// Mixup is an episode whose file may be another one's.
type Mixup struct {
	Number int    `json:"number"`
	Is     string `json:"is"` // what the file looks like, if that's known
}

func (s *Service) namedReleases(ctx context.Context, id string) (out []string) {
	rows, err := s.db.QueryContext(ctx, "SELECT title FROM named_releases WHERE show_id=?", id)
	if err != nil {
		s.log.Error("could not read the names of releases", "error", err)
		return nil
	}
	defer rows.Close()
	for rows.Next() {
		var t string
		if rows.Scan(&t) == nil {
			out = append(out, t)
		}
	}
	return out
}

// learn finds out from the names of releases which order they follow, and reports whether that's news.
func (s *Service) learn(ctx context.Context, id string, series *release.Series, titles []string) bool {
	was := slices.Clone(series.Names)
	kept, changed := series.Learn(append(slices.Clone(was), titles...))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return changed
	}
	defer tx.Rollback()
	for _, t := range kept {
		if !slices.Contains(was, t) {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO named_releases(show_id,title) SELECT id,? FROM shows WHERE id=?", t, id); err != nil {
				s.log.Error("could not save the names of releases", "error", err)
				return changed
			}
		}
	}
	if err := tx.Commit(); err != nil {
		s.log.Error("could not save the names of releases", "error", err)
	}
	return changed
}

// relearn judges what was found again, now that more is known about the order of the episodes. It
// returns those of the older ones that turn out to be of use after all.
func (h *hunt) relearn(ctx context.Context, fresh []*candidate) (again []*candidate) {
	var titles []string
	for _, c := range fresh {
		titles = append(titles, c.r.Title)
	}
	if !h.learn(ctx, h.x.ID, h.series, titles) {
		return nil
	}
	judge := func(c *candidate) {
		v, refs := h.series.Judge(c.r, h.profile, []string{"en"})
		if v.Rejected == "" && c.r.Hash == "" && !c.r.Usenet {
			v.Rejected = c.v.Rejected
		}
		c.v, c.refs = v, refs
		if len(c.files) > 0 {
			c.sort(h.series.Sort(c.files, c.r.Title))
		}
		if h.q.Hash == "" {
			c.without(h.wrongs)
		}
	}
	for _, c := range fresh {
		judge(c)
	}
	h.list = slices.DeleteFunc(h.list, func(c *candidate) bool {
		if c.tried {
			return false
		}
		before := *c
		judge(c)
		if before.v.Rejected != "" && c.v.Rejected == "" && len(before.refs) == 0 { // its cache wasn't checked
			again = append(again, c)
			return true
		}
		if before.v.Rejected != "" {
			c.v.Rejected, c.v.Blocked = before.v.Rejected, before.v.Blocked
		}
		for _, p := range before.v.Points {
			if p.Label == availability {
				c.available(p)
			}
		}
		return false
	})
	// Another season's missing episodes may be among this one's releases.
	for _, x := range h.series.Slots {
		if x.Season != h.season.Number && slices.ContainsFunc(h.series.Elsewhere(x.Ref), func(r release.Ref) bool { return r.Season == h.season.Number }) {
			if _, err := h.db.ExecContext(ctx, "UPDATE episodes SET next_at=0 WHERE show_id=? AND season=? AND number=? AND link=''", h.x.ID, x.Season, x.Number); err != nil {
				h.log.Error("could not plan a search", "error", err)
			}
		}
	}
	return again
}

// nameOf is a linked file as its release has it, with the folder it's in.
func nameOf(target string) string {
	return filepath.Join(filepath.Base(filepath.Dir(target)), filepath.Base(target))
}

// settled means its file's name has no say in which episode it is.
func (c *Copy) settled() bool { return c.Manual || c.sure > 0 || c.renumbered() }

// renumbered means it was put with its episode by another order's numbers, and nothing was odd about it.
func (c *Copy) renumbered() bool { return c.named != "" && c.named[0] != '-' }

// misplaced reports whether an episode's file looks like another episode.
func misplaced(refs []release.Ref, e *Episode) bool {
	return len(refs) > 0 && !slices.Contains(refs, e.ref())
}

// orders looks for linked files that are likely in the wrong place.
func orders(series *release.Series, all []*Season) map[int]*Order {
	out := map[int]*Order{}
	for _, x := range all {
		o := &Order{Wrong: []Mixup{}, Doubt: []Mixup{}}
		for _, e := range x.Episodes {
			if e.Copy == nil || e.link == "" || e.Copy.target == "" || e.Copy.settled() {
				continue
			}
			refs, doubt := series.Look(nameOf(e.Copy.target), e.Copy.Title)
			if misplaced(refs, e) {
				is := release.Label(refs)
				if _, other := episodeOf(all, refs[0]); other != nil && len(refs) == 1 && other.Title != "" {
					is += ", " + other.Title
				}
				o.Wrong = append(o.Wrong, Mixup{e.Number, is})
			} else if doubt {
				o.Doubt = append(o.Doubt, Mixup{Number: e.Number})
			}
		}
		if len(o.Wrong) == 0 && series.Shifted(x.Number) && x.oneRelease() {
			o.Doubt = o.Doubt[:0]
		}
		if len(o.Wrong)+len(o.Doubt) > 0 {
			out[x.Number] = o
		}
	}
	return out
}

// oneRelease reports whether every episode of a season is linked, and from the same release.
func (x *Season) oneRelease() bool {
	return len(x.Episodes) > 1 && !slices.ContainsFunc(x.Episodes, func(e *Episode) bool {
		return e.Copy == nil || e.link == "" || e.Copy.Title != x.Episodes[0].Copy.Title
	})
}

// FixOrder starts putting a season's files with the right episodes.
func (s *Service) FixOrder(ctx context.Context, actor, id string, season int, anyway bool) error {
	all, err := s.episodes(ctx, id)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(all, func(x *Season) bool { return x.Number == season })
	if n < 0 {
		return ErrNotFound
	}
	if playing, _ := s.nowPlaying(ctx); !anyway && slices.ContainsFunc(all[n].Episodes, func(e *Episode) bool { return e.link != "" && all[n].playing(playing, e) }) {
		return errPlaying
	}
	s.seasonNote(ctx, id, season, 0, "Checking the order of its episodes.")
	return s.enqueueShow(ctx, showRequest{ID: id, Season: season, Actor: actor, Order: true, Anyway: anyway}, 20)
}

type movedFile struct {
	c      *candidate
	dir    string
	linked []adapter.File // those in use
	names  []string
	groups map[string][]*Episode
	about  map[string]held
	added  bool
}

// fixOrder is a search's place in the queue used for putting a season in order.
func (h *hunt) fixOrder(ctx context.Context, all []*Season) error {
	note, err := h.reorder(ctx, all)
	if err != nil && errors.Is(ctx.Err(), context.Canceled) { // it goes on at the next start
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	var stop *Stop
	if errors.As(err, &stop) {
		note = stop.Message
	} else if err != nil {
		h.log.Error("could not put a season in order", "error", err)
		note = "Something went wrong while putting the episodes in order. Try again."
	}
	_, err = h.db.ExecContext(ctx, "UPDATE seasons SET working=-1, progress='', note=? WHERE show_id=? AND number=?", note, h.x.ID, h.season.Number)
	h.hub.Publish(ShowTopic)
	return err
}

// reorder puts the files of a season's releases with the episodes they really are. Nothing is added
// to a debrid service for it: the files are there already.
func (h *hunt) reorder(ctx context.Context, all []*Season) (note string, _ error) {
	set, err := h.Settings(ctx)
	if err != nil {
		return "", err
	}
	h.t = &tools{set: set}
	type source struct{ service, hash, title, dir string }
	from := map[source]bool{}
	var order []source
	rows, err := h.db.QueryContext(ctx, "SELECT service_id,service,hash,title,target,size,score,points,added FROM episode_copies WHERE show_id=? AND season=? AND current=1 ORDER BY number", h.x.ID, h.season.Number)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	made := map[source]*movedFile{}
	for rows.Next() {
		var id, service, hash, title, target, points string
		var score int
		var size int64
		var added bool
		if err := rows.Scan(&id, &service, &hash, &title, &target, &size, &score, &points, &added); err != nil {
			return "", err
		}
		k := source{id, hash, title, filepath.Dir(target)}
		if one := (adapter.File{Name: nameOf(target), Size: size}); from[k] {
			if !slices.Contains(made[k].linked, one) {
				made[k].linked = append(made[k].linked, one)
			}
			continue
		}
		from[k], order = true, append(order, k)
		c := &candidate{r: adapter.Release{Title: title, Hash: hash}, service: &integrations.Ready{ID: id, Name: service}, score: score}
		json.Unmarshal([]byte(points), &c.v.Points)
		made[k] = &movedFile{c: c, dir: k.dir, linked: []adapter.File{{Name: nameOf(target), Size: size}}, groups: map[string][]*Episode{}, about: map[string]held{}, added: added}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	rows.Close()
	placed := map[release.Ref]bool{}
	empty := map[release.Ref]*Episode{} // whose file is another episode's, with nothing to take its place
	astray := map[release.Ref]bool{}
	kept := map[string]bool{} // files that a person placed, or that a whole release was needed to place
	for _, x := range all {
		for _, e := range x.Episodes {
			if e.Copy != nil && e.link != "" && e.Copy.target != "" {
				if e.Copy.settled() {
					kept[e.Copy.target] = true
					continue
				}
				refs, _ := h.series.Look(nameOf(e.Copy.target), e.Copy.Title)
				astray[e.ref()] = misplaced(refs, e)
			}
		}
	}
	for _, k := range order {
		m := made[k]
		base := filepath.Base(m.dir)
		var list []adapter.File
		if len(m.linked) > 1 { // the rest of a pack may have what's missing
			if list, err = files.Walk(ctx, m.dir); err != nil {
				return "", &Stop{"The files of a release can't be read right now. Nothing changed."}
			}
			list = slices.DeleteFunc(list, func(f adapter.File) bool { return strings.ContainsRune(f.Name, filepath.Separator) })
			for n := range list {
				list[n].Name = filepath.Join(base, list[n].Name)
			}
		} else {
			list = m.linked
		}
		sorted := h.series.Sort(list, k.title)
		for r, f := range sorted.Files {
			season, e := episodeOf(all, r)
			if e == nil || kept[filepath.Join(filepath.Dir(m.dir), f.Name)] || placed[r] || !(astray[r] || e.Status == "missing") {
				continue
			}
			if !h.q.Anyway && e.link != "" && h.watched(ctx, season, e) {
				return "", errPlaying
			}
			placed[r] = true
			name := filepath.Base(f.Name)
			if m.groups[name] == nil {
				m.names = append(m.names, name)
			}
			m.groups[name], m.about[name] = append(m.groups[name], e), holding(filepath.Dir(m.dir), sorted, r)
		}
	}
	for _, e := range h.season.Episodes {
		if astray[e.ref()] && !placed[e.ref()] {
			if !h.q.Anyway && h.watched(ctx, h.season, e) {
				return "", errPlaying
			}
			empty[e.ref()] = e
		}
	}
	// Every file has to be readable, because each one takes the place of another.
	h.say(ctx, "Checking that the files play.")
	var mu sync.Mutex
	var wg sync.WaitGroup
	var trouble error
	slots := make(chan struct{}, 3)
	for _, m := range made {
		for _, name := range m.names {
			wg.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				if err := proveParts(ctx, filepath.Join(m.dir, name), m.about[name].parts, false); err != nil {
					mu.Lock()
					trouble = err
					mu.Unlock()
				}
			})
		}
	}
	wg.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if trouble != nil {
		return "", &Stop{"Some of the files couldn't be read, so nothing changed. Try again later."}
	}
	h.say(ctx, "Putting the episodes in the right order.")
	here := h.season
	count := 0
	for _, k := range order {
		m := made[k]
		bySeason := map[int][]string{}
		for _, name := range m.names {
			n := m.groups[name][0].Season
			bySeason[n] = append(bySeason[n], name)
			count += len(m.groups[name])
		}
		for n, names := range bySeason { // each season has its own folder
			h.season = all[slices.IndexFunc(all, func(o *Season) bool { return o.Number == n })]
			slices.Sort(names)
			if err := h.place(ctx, m.c, m.dir, names, m.groups, m.about, m.added, "show.reordered"); err != nil {
				return "", err
			}
		}
	}
	h.season = here
	if err := h.dropWrongBackups(ctx, placed, empty); err != nil {
		return "", err
	}
	if len(empty) > 0 {
		t := &titled{kind: "shows", id: h.x.ID, title: h.x.Info.Title, folder: h.x.folder}
		var gone []*namedFile
		for r, e := range empty {
			if err := unlinkEpisode(e.link); err != nil {
				return "", err
			}
			gone = append(gone, &namedFile{link: e.link, refs: []release.Ref{r}})
		}
		if err := h.forgetFiles(context.WithoutCancel(ctx), h.q.Actor, t, gone, false); err != nil {
			return "", err
		}
	}
	switch {
	case count == 0 && len(empty) == 0:
		note = "The episodes are already in the right order, as far as Cachearr can tell."
	case count == 1:
		note = "Put 1 episode in the right place."
	default:
		note = fmt.Sprintf("Put %d episodes in the right place.", count)
	}
	if len(empty) == 1 {
		note += " 1 had another episode's file, so Cachearr is looking for the right one."
	} else if len(empty) > 1 {
		note += fmt.Sprintf(" %d had another episode's file, so Cachearr is looking for the right ones.", len(empty))
	}
	return note, nil
}

func (h *hunt) watched(ctx context.Context, x *Season, e *Episode) bool {
	list, _ := h.nowPlaying(ctx)
	return x.playing(list, e)
}

// dropWrongBackups forgets backups that hold the wrong episode too. The next search for backups finds
// the right files in the same releases.
func (h *hunt) dropWrongBackups(ctx context.Context, moved map[release.Ref]bool, empty map[release.Ref]*Episode) error {
	rows, err := h.db.QueryContext(ctx, "SELECT id,season,number,title,target FROM backups WHERE title_id=? AND sure=0", h.x.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		var r release.Ref
		var title, target string
		if err := rows.Scan(&id, &r.Season, &r.Number, &title, &target); err != nil {
			return err
		}
		if refs, _ := h.series.Look(nameOf(target), title); (moved[r] || empty[r] != nil) && !slices.Contains(refs, r) {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, id := range ids {
		if _, err := h.db.ExecContext(ctx, "DELETE FROM backups WHERE id=?", id); err != nil {
			return err
		}
	}
	return nil
}

func readings(series *release.Series, all []*Season, target string) (out []Reading) {
	for _, x := range series.Readings(target) {
		for _, r := range x.Refs {
			if _, e := episodeOf(all, r); e != nil {
				out = append(out, Reading{append([]string{}, x.From...), x.Titled, r.Season, r.Number, e.Title, e.Overview})
			}
		}
	}
	return out
}
