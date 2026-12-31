package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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

// ownStorage is where a file is that didn't come from a debrid service.
const ownStorage = "your own storage"

// FolderCheck compares a title's folder with what's on record. Making one changes nothing.
type FolderCheck struct {
	Folder  string       `json:"folder"`
	Trouble string       `json:"trouble"` // why it couldn't be compared
	Known   int          `json:"known"`   // files that are where they should be
	Found   []*FoundFile `json:"found"`
	Gone    []*GoneFile  `json:"gone"`
}

// FoundFile is a video nobody told Cachearr about.
type FoundFile struct {
	Path     string  `json:"path"` // in the title's folder
	New      string  `json:"new"`  // the name Cachearr would give it, or empty if it isn't known what it is
	Size     int64   `json:"size"`
	Link     bool    `json:"link"`
	Part     int     `json:"part,omitempty"` // of an episode in several files
	State    string  `json:"state"`          // plays, broken, or empty if there was no time to look
	Season   int     `json:"season"`
	Episodes []int   `json:"episodes"` // empty if that isn't clear
	Quality  string  `json:"quality"`
	Score    int     `json:"score"`
	Service  string  `json:"service"`
	Has      *HasNow `json:"has"` // what's there already for the same episode or movie
}

type HasNow struct {
	Path    string `json:"path"`
	Same    bool   `json:"same"` // both lead to the same file
	Quality string `json:"quality"`
	Score   int    `json:"score"`
}

// GoneFile is a link on record that isn't in the folder any more.
type GoneFile struct {
	Path     string `json:"path"`
	Season   int    `json:"season"`
	Episodes []int  `json:"episodes"`
	Title    string `json:"title"`
	Real     bool   `json:"real"` // it was a file, not a link, so it can't be put back
}

func quality(i release.Info) string {
	out := []string{}
	if i.Resolution > 0 {
		out = append(out, map[int]string{2160: "4K"}[i.Resolution])
		if out[0] == "" {
			out[0] = naming.Resolution(i)
		}
	}
	for _, s := range []string{i.Source, i.HDR} {
		if s != "" {
			out = append(out, s)
		}
	}
	return cmp.Or(strings.Join(out, " "), "Unknown quality")
}

// outsider is a video in a title's folder, and where it leads.
type outsider struct {
	path, target    string // target is the same for a real file
	link            bool
	size            int64
	release         string // the name that says the most about it
	hash, serviceID string
	service         string
	split           bool // it's the first of several files
}

// videosIn lists the videos in a title's folder, links included, up to three folders deep.
func videosIn(folder string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(folder, p)
		if d.IsDir() {
			if strings.Count(rel, "/") >= 3 {
				return fs.SkipDir
			}
			return nil
		}
		if release.IsVideo(p) && (d.Type().IsRegular() || d.Type()&fs.ModeSymlink != 0) {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// outsider finds out where a video leads. Lookups in mounts are kept in seen, by folder.
func (s *Service) outsider(ctx context.Context, path string, seen map[string][3]string) *outsider {
	o := &outsider{path: path, target: path, release: stem(path), service: ownStorage}
	if t, err := os.Readlink(path); err == nil {
		if !filepath.IsAbs(t) {
			t = filepath.Join(filepath.Dir(path), t)
		}
		o.link, o.target = true, filepath.Clean(t)
	}
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
	if !o.link { // it may be in a mount itself
		o.link = slices.ContainsFunc(mounts, func(m integrations.Ready) bool {
			x, ok := m.Service.(adapter.Mounter)
			return ok && within(path, x.Root())
		})
	}
	if !o.link {
		if st, err := os.Lstat(path); err == nil {
			o.size = st.Size()
		}
		return o
	}
	o.size = files.Size(ctx, o.target)
	if err != nil {
		return o
	}
	for _, m := range mounts {
		x, ok := m.Service.(adapter.Identifier)
		if !ok || !within(o.target, x.Root()) {
			continue
		}
		item, _, _ := strings.Cut(strings.TrimPrefix(o.target, x.Root()+"/"), "/")
		if release.Parse(item).Resolution > 0 || release.Parse(o.release).Resolution == 0 {
			o.release = item
		}
		found, ok := seen[item]
		if !ok {
			if hash, typ, err := x.Identify(ctx, item); err == nil && hash != "" {
				all, _ := s.conn.Ready(ctx, adapter.Debrid)
				if n := slices.IndexFunc(all, func(d integrations.Ready) bool { return d.Type == typ }); n >= 0 {
					found = [3]string{hash, all[n].ID, all[n].Name}
				}
			}
			seen[item] = found
		}
		if found[0] == "" { // Cachearr may know it from another file of the same release
			dir := filepath.Join(x.Root(), item) + "/"
			s.db.QueryRowContext(ctx, `SELECT hash,service_id,service FROM (SELECT hash,service_id,service,target FROM copies UNION ALL SELECT hash,service_id,service,target FROM episode_copies UNION ALL SELECT hash,service_id,service,target FROM backups)
				WHERE service_id<>'' AND substr(target,1,length(?1))=?1 LIMIT 1`, dir).Scan(&found[0], &found[1], &found[2])
			seen[item] = found
		}
		o.service = m.Name
		if found[0] != "" {
			o.hash, o.serviceID, o.service = found[0], found[1], found[2]
		}
	}
	return o
}

func (o *outsider) facts() *fileFacts { return &fileFacts{o.release, o.target, o.service, o.split} }

// inFolder checks a path that came from a page. It has to be a video inside the folder.
func inFolder(folder, rel string) (string, bool) {
	p := filepath.Join(folder, rel)
	return p, folder != "" && filepath.IsLocal(rel) && within(p, folder) && release.IsVideo(p)
}

var errFolder = &Stop{"The folder can't be reached. Check that your library is mounted."}

// reachable tells a title's folder that was deleted from a library that isn't there.
func reachable(folder string) error {
	list, err := os.ReadDir(filepath.Dir(folder))
	if err != nil || len(list) == 0 {
		return errFolder
	}
	return nil
}

// CheckFolder looks in the title's own folder, or at what a folder in a mount holds of it.
func (s *Service) CheckFolder(ctx context.Context, kind, id, from string) (*FolderCheck, error) {
	t, err := s.titled(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	out := &FolderCheck{Folder: t.folder, Found: []*FoundFile{}, Gone: []*GoneFile{}}
	look, mine := t.folder, t.files
	if from != "" {
		look, mine, out.Folder = from, nil, from
		err := s.mounted(ctx, from)
		if err == nil {
			err = s.home(ctx, t)
		}
		var stop *Stop
		if errors.As(err, &stop) {
			out.Trouble = stop.Message
			return out, nil
		} else if err != nil {
			return nil, err
		}
	} else if t.folder == "" {
		out.Trouble = "It has no folder yet. Cachearr makes one with the first file."
		return out, nil
	} else if err := reachable(t.folder); err != nil {
		out.Trouble = err.Error()
		return out, nil
	}
	on := map[string]*namedFile{}
	for _, f := range mine {
		on[f.link] = f
		_, parts, err := s.copyOf(ctx, t, f)
		if err != nil {
			return nil, err
		}
		for n := 1; n < len(parts); n++ {
			on[partLink(f.link, n+1, parts[n].Target)] = f
		}
		if allThere(f.link, parts) {
			out.Known++
			continue
		}
		g := &GoneFile{Path: under(t.folder, f.link), Season: f.facts.Season, Episodes: append([]int{}, f.facts.Episodes...), Title: f.facts.EpisodeTitle}
		if real, err := s.isReal(ctx, t, f); err != nil {
			return nil, err
		} else {
			g.Real = real
		}
		out.Gone = append(out.Gone, g)
	}
	list, err := videosIn(look)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, errFolder
	}
	m, err := s.matcher(ctx, t)
	if err != nil {
		return nil, err
	}
	seen := map[string][3]string{}
	var ways []string
	var usenet []bool
	for _, p := range list {
		if on[p] != nil {
			continue
		}
		o := s.outsider(ctx, p, seen)
		f := &FoundFile{Path: under(look, p), Size: o.size, Link: o.link, Service: o.service, Episodes: []int{}}
		info, _, score := m.rate(o)
		f.Quality, f.Score = quality(info), score
		if r, n := m.part(f.Path, o); n > 0 {
			f.Season, f.Episodes, f.Part, o.split = r.Season, []int{r.Number}, n, true
		} else if refs := m.refs(f.Path, o); len(refs) > 0 {
			f.Season = refs[0].Season
			for _, r := range refs {
				f.Episodes = append(f.Episodes, r.Number)
			}
		}
		if kind == naming.Movies || len(f.Episodes) > 0 {
			f.New = under(t.folder, partLink(m.path(t, o, f.Season, f.Episodes), f.Part, o.path))
			if h := m.has(t, f.Season, f.Episodes); h != nil && there(h.link) {
				i, _, score := m.rate(&outsider{release: h.facts.Release})
				to, _ := os.Readlink(h.link)
				f.Has = &HasNow{under(t.folder, h.link), o.link && to == o.target, quality(i), cmp.Or(m.scores[h.key], score)}
			}
		}
		out.Found, ways, usenet = append(out.Found, f), append(ways, p), append(usenet, release.IsNZB(o.hash))
	}
	// Reading takes a moment for each, so a long list is only read in part.
	short, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	turns := make(chan struct{}, 6)
	var wait sync.WaitGroup
	for n, f := range out.Found {
		wait.Go(func() {
			select {
			case turns <- struct{}{}:
				defer func() { <-turns }()
			case <-short.Done():
				return
			}
			how := files.Prove
			if usenet[n] {
				how = files.ProveWell
			}
			if err := how(short, ways[n]); err == nil {
				f.State = "plays"
				s.mu.Lock()
				s.proven[ways[n]] = time.Now()
				s.mu.Unlock()
			} else if short.Err() == nil {
				f.State = "broken"
			}
		})
	}
	wait.Wait()
	return out, ctx.Err()
}

func under(folder, path string) string { return strings.TrimPrefix(path, folder+"/") }

// isReal reports whether a file on record was put there by someone, and isn't a link to anything.
func (s *Service) isReal(ctx context.Context, t *titled, f *namedFile) (real bool, _ error) {
	target, err := s.targetOf(ctx, t, f)
	return target == "" || within(target, t.folder), err
}

func (s *Service) targetOf(ctx context.Context, t *titled, f *namedFile) (string, error) {
	target, _, err := s.copyOf(ctx, t, f)
	return target, err
}

// copyOf is where a file on record leads, with the parts if there are several.
func (s *Service) copyOf(ctx context.Context, t *titled, f *namedFile) (target string, _ []piece, _ error) {
	if t.kind == naming.Movies {
		c, err := s.current(ctx, t.id)
		if c != nil {
			target = c.target
		}
		return target, nil, err
	}
	parts := ""
	err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(target),''),COALESCE(MAX(parts),'') FROM episode_copies WHERE show_id=? AND season=? AND number=? AND current=1", t.id, f.refs[0].Season, f.refs[0].Number).Scan(&target, &parts)
	return target, unpacked(parts), err
}

// matcher tells which episodes a file holds, and how good it is.
type matcher struct {
	kind     string
	profile  release.Profile
	style    naming.Profile
	runtime  int
	series   *release.Series
	show     *Show
	seasons  []*Season
	scores   map[string]int
	settings Settings
}

func (s *Service) matcher(ctx context.Context, t *titled) (*matcher, error) {
	m := &matcher{kind: t.kind, scores: map[string]int{}}
	var err error
	if m.style, err = s.naming(ctx, t.kind); err != nil {
		return nil, err
	}
	id := ""
	if t.kind == naming.Movies {
		x, err := s.get(ctx, t.id)
		if err != nil {
			return nil, err
		}
		c, err := s.current(ctx, t.id)
		if err != nil {
			return nil, err
		}
		if c != nil {
			m.scores["movie"] = c.fair()
		}
		m.runtime, id = x.Info.Runtime, x.Profile
	} else {
		if m.show, err = s.show(ctx, t.id); err != nil {
			return nil, err
		}
		if m.seasons, err = s.episodes(ctx, t.id); err != nil {
			return nil, err
		}
		m.series = s.series(ctx, m.show, m.seasons)
		m.series.Picked = true
		m.runtime, id = m.show.Info.Runtime, m.show.Profile
		for _, x := range m.seasons {
			for _, e := range x.Episodes {
				if e.Copy != nil {
					m.scores[naming.Code(e.Season, []int{e.Number})] = e.Copy.fair()
				}
			}
		}
	}
	m.profile, _, err = s.findProfile(ctx, id)
	return m, err
}

// fair is a score without the points for being cached, which a file in a folder can't earn.
func (c *Copy) fair() int {
	n := c.Score
	for _, p := range c.Points {
		if p.Label == availability {
			n -= p.Got
		}
	}
	return n
}

func (m *matcher) rate(o *outsider) (release.Info, []release.Point, int) {
	return release.Rate(o.release, o.size, m.runtime, m.profile, m.kind == naming.Shows)
}

var ptEnd = regexp.MustCompile(`(?i) - pt(\d)\.[^.]+$`)

// part finds out whether a file is one of several that make up an episode.
func (m *matcher) part(rel string, o *outsider) (release.Ref, int) {
	if m.kind == naming.Movies {
		return release.Ref{}, 0
	}
	if x := ptEnd.FindStringSubmatch(rel); x != nil {
		if refs := m.refs(ptEnd.ReplaceAllString(rel, "")+filepath.Ext(rel), o); len(refs) == 1 {
			n, _ := strconv.Atoi(x[1])
			return refs[0], n
		}
	}
	for _, name := range []string{rel, o.target} {
		if r, n, ok := m.series.PartOf(name); ok {
			return r, n
		}
	}
	return release.Ref{}, 0
}

// refs reads the episodes from the file's own name first, then from its release's.
func (m *matcher) refs(rel string, o *outsider) []release.Ref {
	if m.kind == naming.Movies {
		return nil
	}
	for _, name := range []string{rel, filepath.Base(o.target)} {
		var out []release.Ref
		for r := range m.series.Files([]adapter.File{{Name: name, Size: o.size}}, o.release) {
			out = append(out, r)
		}
		if len(out) > 0 {
			slices.SortFunc(out, release.Ref.Compare)
			return out
		}
	}
	return nil
}

func (m *matcher) episodes(season int, numbers []int) (out []*Episode) {
	for _, x := range m.seasons {
		for _, e := range x.Episodes {
			if e.Season == season && slices.Contains(numbers, e.Number) {
				out = append(out, e)
			}
		}
	}
	return
}

func (m *matcher) facts(t *titled, o *outsider, season int, numbers []int) naming.Facts {
	if m.kind == naming.Movies {
		return o.facts().into(t.facts)
	}
	es := m.episodes(season, numbers)
	if len(es) == 0 {
		return o.facts().into(t.facts)
	}
	return o.facts().into(episodeFacts(&m.show.Info, es, earlier(m.seasons, season)))
}

// path is where Cachearr would put a file.
func (m *matcher) path(t *titled, o *outsider, season int, numbers []int) string {
	f, dir := m.facts(t, o, season, numbers), t.folder
	if m.kind == naming.Shows {
		dir = filepath.Join(dir, m.style.SeasonName(f))
		for _, x := range t.files {
			if x.facts.Season == season {
				dir = filepath.Dir(x.link)
			}
		}
	}
	return filepath.Join(dir, m.style.FileName(f)+strings.ToLower(filepath.Ext(o.path)))
}

func (m *matcher) has(t *titled, season int, numbers []int) *namedFile {
	for _, f := range t.files {
		if m.kind == naming.Movies || slices.ContainsFunc(f.refs, func(r release.Ref) bool { return r.Season == season && slices.Contains(numbers, r.Number) }) {
			return f
		}
	}
	return nil
}

// AddFile is one file someone wants Cachearr to know about.
type AddFile struct {
	Path     string   `json:"path"`
	More     []string `json:"more"` // the other parts of the same episode, in order
	Season   int      `json:"season"`
	Episodes []int    `json:"episodes"`
	Rename   bool     `json:"rename"`
	Replace  bool     `json:"replace"` // even though there's a file already
	Last     bool     `json:"last"`    // of several, so media servers are told once
}

// Applied is how settling several files went.
type Applied struct {
	Done  int         `json:"done"`
	Bad   []NotLinked `json:"bad"`
	Wrong []int64     `json:"wrong"` // backups that likely hold what the new files replaced
}

// ApplyFolder settles several files of one title at once, so what's shared is read and written once.
type ApplyFolder struct {
	Add  []AddFile `json:"add"`
	Gone []Gone    `json:"gone"`
	Last bool      `json:"last"`
	From string    `json:"from"` // a folder in a mount, if that's where the files are
}

const applyMost = 100

func (s *Service) ApplyFolder(ctx context.Context, actor, kind, id string, a ApplyFolder) (*Applied, error) {
	out := &Applied{Bad: []NotLinked{}, Wrong: []int64{}}
	if len(a.Add)+len(a.Gone) > applyMost {
		return nil, integrations.FieldErrors{"files": "That's too many files at once."}
	}
	ctx, done, err := s.claim(ctx, id, slices.ContainsFunc(a.Gone, func(g Gone) bool { return g.Do == "stop" }))
	if err != nil {
		return nil, err
	}
	defer done()
	say := func(err error) (string, error) {
		var stop *Stop
		var fields integrations.FieldErrors
		var trouble *remote.Outage
		switch {
		case errors.As(err, &stop):
			return stop.Message, nil
		case errors.As(err, &fields):
			for _, text := range fields {
				return text, nil
			}
		case errors.As(err, &trouble):
			return trouble.Message, nil
		case errors.Is(err, errPlaying):
			return "Someone is watching the file that's there now. Try again later.", nil
		}
		return "", err
	}
	// Those with the same answer in the same season go together.
	together := map[string]*Gone{}
	var order []string
	for _, g := range a.Gone {
		key := g.Do + strconv.Itoa(g.Season)
		if together[key] == nil {
			together[key], order = &Gone{Season: g.Season, Do: g.Do}, append(order, key)
		}
		together[key].Episodes = append(together[key].Episodes, g.Episodes...)
	}
	for _, key := range order {
		g := together[key]
		if err := s.settleGone(ctx, actor, kind, id, *g); err == nil {
			for _, o := range a.Gone {
				if o.Do+strconv.Itoa(o.Season) == key {
					out.Done++
				}
			}
			continue
		}
		for _, o := range a.Gone { // one at a time, to tell which one is the trouble
			if o.Do+strconv.Itoa(o.Season) != key {
				continue
			}
			if err := s.settleGone(ctx, actor, kind, id, o); err != nil {
				text, err := say(err)
				if err != nil {
					return nil, err
				}
				name := "The movie"
				if kind == naming.Shows {
					name = naming.Code(o.Season, o.Episodes)
				}
				out.Bad = append(out.Bad, NotLinked{name, text})
				continue
			}
			out.Done++
		}
	}
	if len(a.Add) == 0 {
		if a.Last {
			if t, err := s.titled(ctx, kind, id); err == nil && t.folder != "" {
				s.tell(ctx, id, t.folder)
			}
		}
		return out, nil
	}
	errs, wrong, err := s.addFound(ctx, actor, kind, id, a.From, a.Add, a.Last)
	if err != nil {
		return nil, err
	}
	out.Wrong = wrong
	for n, err := range errs {
		if err == nil {
			out.Done++
			continue
		}
		text, err := say(err)
		if err != nil {
			return nil, err
		}
		out.Bad = append(out.Bad, NotLinked{a.Add[n].Path, text})
	}
	return out, nil
}

// AddFound takes a file from the title's folder into the library. It counts as a person's choice.
func (s *Service) AddFound(ctx context.Context, actor, kind, id string, a AddFile) error {
	ctx, done, err := s.claim(ctx, id, false)
	if err != nil {
		return err
	}
	defer done()
	errs, _, err := s.addFound(ctx, actor, kind, id, "", []AddFile{a}, a.Last)
	if err != nil {
		return err
	}
	return errs[0]
}

// ofFolder is a file that's about to be recorded.
type ofFolder struct {
	o      *outsider
	path   string
	es     []*Episode
	points []release.Point
	score  int
	parts  []piece
	old    []string // links that were there for the same episodes
}

// addFound does that for several files, and says what went wrong with each.
func (s *Service) addFound(ctx context.Context, actor, kind, id, from string, list []AddFile, last bool) (errs []error, wrong []int64, _ error) {
	errs, wrong = make([]error, len(list)), []int64{}
	t, err := s.titled(ctx, kind, id)
	if err != nil {
		return nil, nil, err
	}
	m, err := s.matcher(ctx, t)
	if err != nil {
		return nil, nil, err
	}
	if from != "" {
		brought, waiting, err := s.bring(ctx, t, from, list)
		if waiting != "" {
			defer os.RemoveAll(waiting) // only links of ours, if a file wasn't added
		}
		if err != nil {
			return nil, nil, err
		}
		list = brought
		if m.show != nil {
			m.show.folder = t.folder // it may have none until now
		}
	}
	// Reading them is the slow part, and it needs nothing else to wait.
	var wait sync.WaitGroup
	turns := make(chan struct{}, 4)
	for n, a := range list {
		for _, p := range append([]string{a.Path}, a.More...) {
			path, ok := inFolder(t.folder, p)
			if !ok || !there(path) {
				errs[n] = &Stop{"That file isn't in the folder any more. Check the folder again."}
				break
			}
		}
		if errs[n] != nil {
			continue
		}
		wait.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()
			for _, p := range append([]string{a.Path}, a.More...) {
				if errs[n] = s.proveOnce(ctx, filepath.Join(t.folder, p)); errs[n] != nil {
					return
				}
			}
		})
	}
	wait.Wait()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	playing, _ := s.nowPlaying(ctx)
	seen, was := map[string][3]string{}, map[release.Ref]string{}
	// From here on, finish even if the page is closed.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer stop()
	var ready []*ofFolder
	for n, a := range list {
		if errs[n] != nil {
			continue
		}
		x, err := s.settleFound(ctx, t, m, a, playing, seen)
		if errs[n] = err; err != nil || x == nil {
			continue
		}
		ready = append(ready, x)
		for _, e := range x.es {
			if e.Copy != nil && e.Copy.target != "" {
				was[e.ref()] = e.Copy.target
			}
			e.link = x.path // so the next file knows what's there
		}
		t.files = slices.DeleteFunc(t.files, func(f *namedFile) bool { return slices.Contains(x.old, f.link) && kind == naming.Movies })
		f := &namedFile{key: "movie", link: x.path, facts: m.facts(t, x.o, a.Season, a.Episodes)}
		for _, e := range x.es {
			f.key = naming.Code(x.es[0].Season, []int{x.es[0].Number})
			f.refs = append(f.refs, e.ref())
		}
		for _, o := range t.files { // a file that held one of these episodes doesn't any more
			o.refs = slices.DeleteFunc(o.refs, func(r release.Ref) bool { return slices.Contains(f.refs, r) })
		}
		t.files = append(t.files, f)
	}
	if len(ready) == 0 {
		return errs, wrong, nil
	}
	if err := s.keepFound(ctx, actor, t, ready); err != nil {
		return nil, nil, err
	}
	for _, x := range ready {
		if err := s.dropUnused(ctx, t, x.path, x.old); err != nil {
			return nil, nil, err
		}
		if kind == naming.Shows {
			if err := files.Write(details(x.path), episodeNFO(x.es)); err != nil {
				s.log.Warn("could not write episode details", "error", err)
			}
		}
	}
	if last {
		if kind == naming.Shows {
			s.dressShow(ctx, m.show)
		} else if x, err := s.get(ctx, id); err == nil {
			s.dress(ctx, x)
		}
	}
	s.recounted(ctx, id)
	s.hub.Publish(topicOf(kind))
	s.hub.Publish(HealthTopic)
	if last {
		s.tell(ctx, id, t.folder)
	}
	if kind == naming.Shows {
		if wrong, err = s.wrongBackups(ctx, id, was); err != nil {
			return nil, nil, err
		}
	}
	return errs, wrong, nil
}

// proveOnce reads a file, unless the results page did that a moment ago.
func (s *Service) proveOnce(ctx context.Context, path string) error {
	s.mu.Lock()
	for p, at := range s.proven {
		if time.Since(at) > 20*time.Minute {
			delete(s.proven, p)
		}
	}
	to, _ := os.Readlink(path)
	_, ok := s.proven[path]
	_, same := s.proven[to]
	s.mu.Unlock()
	if ok || same {
		return nil
	}
	err := prove(ctx, path, false)
	var no *adapter.Refused
	if errors.As(err, &no) {
		return &Stop{"It can't be played, so it wasn't added."}
	}
	return err
}

// settleFound gives one file its name. It returns nil if there's nothing to do.
func (s *Service) settleFound(ctx context.Context, t *titled, m *matcher, a AddFile, playing []adapter.Playing, seen map[string][3]string) (*ofFolder, error) {
	path := filepath.Join(t.folder, a.Path)
	if slices.ContainsFunc(t.files, func(f *namedFile) bool {
		return f.link == path && len(f.refs) > 0 || f.link == path && t.kind == naming.Movies
	}) {
		return nil, nil // done already
	}
	slices.Sort(a.Episodes)
	es := m.episodes(a.Season, a.Episodes)
	if t.kind == naming.Shows && (len(es) == 0 || len(es) != len(a.Episodes)) {
		return nil, integrations.FieldErrors{"episodes": "Choose the episode this is."}
	}
	if len(a.More) > 0 && len(es) != 1 {
		return nil, integrations.FieldErrors{"episodes": "Several files can only be parts of one episode."}
	}
	x := &ofFolder{es: es}
	var old *namedFile
	for _, f := range t.files {
		if t.kind == naming.Movies || slices.ContainsFunc(f.refs, func(r release.Ref) bool { return r.Season == a.Season && slices.Contains(a.Episodes, r.Number) }) {
			x.old = append(x.old, f.link)
			if there(f.link) && !a.Replace {
				return nil, &Stop{"There's a file for this already."}
			}
			if s.isPlaying(ctx, &titled{kind: t.kind, id: t.id, title: t.title, files: []*namedFile{f}}, playing) {
				return nil, errPlaying
			}
			old = f
		}
	}
	x.o = s.outsider(ctx, path, seen)
	x.o.split = len(a.More) > 0
	if x.o.hash == "" { // never the same as another's, so nothing that happens to one file touches others
		x.o.hash = "own-" + rand.Text()
	}
	paths := []string{path}
	outs := []*outsider{x.o}
	for _, p := range a.More {
		paths = append(paths, filepath.Join(t.folder, p))
		outs = append(outs, s.outsider(ctx, paths[len(paths)-1], seen))
	}
	if to := m.path(t, x.o, a.Season, a.Episodes); (a.Rename || x.o.split) && to != path {
		for n, from := range paths {
			end := partLink(to, n+1, from)
			if end == from {
				continue
			}
			if there(end) {
				if old == nil || !slices.Contains(x.old, old.link) || end != old.link && !slices.Contains(slices.Collect(maps.Values(otherParts(old.link))), end) || files.Unlink(end) != nil {
					return nil, &Stop{"There's already a file called " + filepath.Base(end) + "."}
				}
			}
			if err := os.MkdirAll(filepath.Dir(end), 0o775); err != nil {
				return nil, &Stop{"The folder couldn't be created: " + reason(err)}
			}
			if err := os.Rename(from, end); err != nil {
				return nil, &Stop{"The file couldn't be renamed: " + reason(err)}
			}
			follow(from, end)
			if dir := filepath.Dir(from); dir != t.folder {
				os.Remove(dir) // only succeeds if it's empty
			}
			if !outs[n].link {
				outs[n].target = end
			}
		}
		path = to
	}
	x.path = path
	if x.o.split {
		total := int64(0)
		for _, o := range outs {
			x.parts, total = append(x.parts, piece{o.target, o.size}), total+o.size
		}
		x.o.size = total
	}
	_, x.points, x.score = m.rate(x.o)
	return x, nil
}

func topicOf(kind string) string {
	if kind == naming.Shows {
		return ShowTopic
	}
	return Topic
}

func (s *Service) keepFound(ctx context.Context, actor string, t *titled, list []*ofFolder) error {
	keep := s.keepsBackups(ctx)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, x := range list {
		if err := s.keepOne(ctx, tx, actor, t, x, keep); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Service) keepOne(ctx context.Context, tx execer, actor string, t *titled, x *ofFolder, keep bool) error {
	b, _ := json.Marshal(append([]release.Point{}, x.points...))
	now, o := s.Now().Unix(), x.o
	const cols = "service_id,service,hash,title,target,size,score,points,manual,added,linked_at,ok_at,looked_at,check_at"
	vals := []any{o.serviceID, o.service, o.hash, o.release, o.target, o.size, x.score, string(b), true, false, now, now, now, now + 24*3600}
	if t.kind == naming.Movies {
		if err := s.demote(ctx, tx, "copies", "movie_id", t.id, release.Ref{}, o.serviceID, keep, false); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO copies(movie_id,"+cols+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", append([]any{t.id}, vals...)...); err != nil {
			return err
		}
		if err := arrive(ctx, tx, now, false, t.id, release.Ref{}, false, 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE movies SET wanted=1,status='available',note='',misses=0,next_at=0,link=? WHERE id=?", x.path, t.id); err != nil {
			return err
		}
		return events.AddFor(ctx, tx, t.id, actor, "movie.found", t.title, filepath.Base(x.path))
	}
	var refs []release.Ref
	for _, e := range x.es {
		r := e.ref()
		refs = append(refs, r)
		if err := s.demote(ctx, tx, "episode_copies", "show_id", t.id, r, o.serviceID, keep, false); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO episode_copies(show_id,season,number,"+cols+",parts) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", append(append([]any{t.id, r.Season, r.Number}, vals...), packed(x.parts))...); err != nil {
			return err
		}
		if err := arrive(ctx, tx, now, true, t.id, r, false, 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE episodes SET link=?,note='',misses=0,next_at=0 WHERE show_id=? AND season=? AND number=?", x.path, t.id, r.Season, r.Number); err != nil {
			return err
		}
	}
	return events.AddAbout(ctx, tx, t.id, part(refs...), actor, "show.found", t.title, release.Label(refs)+": "+filepath.Base(x.path)+partsNote(len(x.parts)))
}

// dropUnused removes the links that a new file replaced. Real files are left alone.
func (s *Service) dropUnused(ctx context.Context, t *titled, path string, old []string) error {
	for _, link := range old {
		if link == path || link == "" {
			continue
		}
		var used bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM episodes WHERE show_id=? AND link=?)", t.id, link).Scan(&used); err != nil {
			return err
		}
		if used || unlinkAll(link) != nil {
			continue
		}
		if t.kind == naming.Shows {
			os.Remove(details(link))
		}
		s.dropSubtitles(ctx, link)
	}
	return nil
}

// wrongBackups finds backups that hold the same thing as files a person just replaced, while the new
// files say they're something else. Those were most likely the wrong episode too.
func (s *Service) wrongBackups(ctx context.Context, id string, was map[release.Ref]string) ([]int64, error) {
	out := []int64{}
	if len(was) == 0 {
		return out, nil
	}
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, err
	}
	all, err := s.episodes(ctx, id)
	if err != nil {
		return nil, err
	}
	series := s.series(ctx, x, all)
	series.Matched, series.Picked = nil, true // only what the names say
	list, err := s.backups(ctx, "b.title_id=?", id)
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		old, ok := was[b.ref]
		_, e := episodeOf(all, b.ref)
		if !ok || e == nil || e.Copy == nil || b.sure || e.Copy.target == old {
			continue
		}
		before, now, theirs := series.Says(old), series.Says(e.Copy.target), series.Says(b.target)
		if theirs != "" && theirs == before && now != "" && now != before {
			out = append(out, b.row)
		}
	}
	for _, row := range out { // the show's page asks about them until someone answers
		if _, err := s.db.ExecContext(ctx, "UPDATE backups SET suspect=1 WHERE id=?", row); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Suspect is a backup that likely holds the wrong episode.
type Suspect struct {
	ID      int64  `json:"id"`
	Season  int    `json:"season"`
	Number  int    `json:"number"`
	Service string `json:"service"`
	File    string `json:"file"`
}

func (s *Service) suspects(ctx context.Context, id string) ([]Suspect, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,season,number,service,target FROM backups WHERE title_id=? AND suspect=1 AND sure<2 ORDER BY season,number,id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Suspect{}
	for rows.Next() {
		var x Suspect
		if err := rows.Scan(&x.ID, &x.Season, &x.Number, &x.Service, &x.File); err != nil {
			return nil, err
		}
		x.File = filepath.Base(x.File)
		out = append(out, x)
	}
	return out, rows.Err()
}

// KeepBackups is a person saying that the backups are right after all.
func (s *Service) KeepBackups(ctx context.Context, id string, rows []int64) error {
	for _, row := range rows {
		if _, err := s.db.ExecContext(ctx, "UPDATE backups SET suspect=0 WHERE id=? AND title_id=?", row, id); err != nil {
			return err
		}
	}
	s.hub.Publish(ShowTopic)
	return nil
}

// ForgetBackups drops backups a person agreed are wrong. The files stay in the debrid accounts, and
// Cachearr looks for new backups.
func (s *Service) ForgetBackups(ctx context.Context, actor, id string, rows []int64) (int, error) {
	x, err := s.show(ctx, id)
	if err != nil {
		return 0, err
	}
	list, err := s.backups(ctx, "b.title_id=?", id)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var refs []release.Ref
	n := 0
	for _, b := range list {
		if !slices.Contains(rows, b.row) {
			continue
		}
		if err := errors.Join(denounce(ctx, tx, &linked{show: true, id: id, refs: []release.Ref{b.ref}, hash: b.hash, title: b.Title}, actor, s.Now()), s.drop(ctx, tx, b.row, id, b.ref.Season)); err != nil {
			return 0, err
		}
		if n++; !slices.Contains(refs, b.ref) {
			refs = append(refs, b.ref)
		}
	}
	if n == 0 {
		return 0, nil
	}
	if err := events.AddAbout(ctx, tx, id, part(refs...), actor, "show.backups_forgotten", x.Info.Title, fmt.Sprint(n)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.recounted(ctx, id)
	s.hub.Publish(ShowTopic)
	s.hub.Publish(HealthTopic)
	return n, nil
}

// Gone says what to do about files that aren't in the folder any more, or shouldn't be.
type Gone struct {
	Season   int    `json:"season"`
	Episodes []int  `json:"episodes"`
	Do       string `json:"do"` // restore, search or stop
	Last     bool   `json:"last"`
}

// SettleGone puts a link back, looks for another release, or stops wanting the episodes. The last
// one also takes away a file that is there, without looking for another.
func (s *Service) SettleGone(ctx context.Context, actor, kind, id string, g Gone) error {
	ctx, done, err := s.claim(ctx, id, g.Do == "stop")
	if err != nil {
		return err
	}
	defer done()
	return s.settleGone(ctx, actor, kind, id, g)
}

func (s *Service) settleGone(ctx context.Context, actor, kind, id string, g Gone) error {
	t, err := s.titled(ctx, kind, id)
	if err != nil {
		return err
	}
	if t.folder == "" {
		return &Stop{"It has no file."}
	}
	if err := reachable(t.folder); err != nil {
		return err
	}
	var list []*namedFile
	for _, f := range t.files {
		if kind == naming.Movies || f.facts.Season == g.Season && slices.ContainsFunc(f.refs, func(r release.Ref) bool { return slices.Contains(g.Episodes, r.Number) }) {
			list = append(list, f)
		}
	}
	if len(list) == 0 {
		return &Stop{"It has no file."}
	}
	switch g.Do {
	case "restore":
		for _, f := range list {
			target, parts, err := s.copyOf(ctx, t, f)
			if err != nil {
				return err
			}
			if allThere(f.link, parts) {
				continue
			}
			if real, _ := s.isReal(ctx, t, f); real {
				return &Stop{"This was a file of your own, not a link, so Cachearr can't put it back."}
			}
			if err := proveParts(ctx, target, parts, false); err != nil {
				return &Stop{"The file it led to can't be read right now. Look for another release instead."}
			}
			if err := os.MkdirAll(filepath.Dir(f.link), 0o775); err != nil {
				return &Stop{"The folder couldn't be created: " + reason(err)}
			}
			if err := linkAll(target, f.link, parts); err != nil {
				return &Stop{"The link couldn't be put back: " + reason(err)}
			}
		}
	case "search", "stop":
		if g.Do == "stop" && kind == naming.Movies {
			return &Stop{"Remove the movie instead."}
		}
		if on, _ := s.nowPlaying(ctx); s.isPlaying(ctx, &titled{kind: kind, id: id, title: t.title, files: list}, on) {
			return errPlaying
		}
		for _, f := range list {
			if err := unlinkAll(f.link); err != nil {
				return &Stop{"This is a file of your own, not a link. Cachearr never deletes those, so remove it yourself and check the folder again."}
			}
		}
		if err := s.forgetFiles(context.WithoutCancel(ctx), actor, t, list, g.Do == "stop"); err != nil {
			return err
		}
	default:
		return integrations.FieldErrors{"do": "Choose what to do."}
	}
	s.hub.Publish(topicOf(kind))
	s.hub.Publish(HealthTopic)
	if g.Last {
		s.tell(ctx, id, t.folder)
	}
	return nil
}

// forgetFiles clears what's on record, so the file checks don't put a link back that someone removed.
func (s *Service) forgetFiles(ctx context.Context, actor string, t *titled, list []*namedFile, stop bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var refs []release.Ref
	next := []jobs.Job{{Type: jobDue, Key: jobDue}}
	if t.kind == naming.Movies {
		_, err1 := tx.ExecContext(ctx, "UPDATE copies SET current=0 WHERE movie_id=?", t.id)
		_, err2 := tx.ExecContext(ctx, "UPDATE movies SET wanted=1,link='',status='wanted',note='',misses=0,next_at=0 WHERE id=?", t.id)
		_, err3 := tx.ExecContext(ctx, "DELETE FROM backups WHERE title_id=?", t.id)
		if err := errors.Join(err1, err2, err3, events.AddFor(ctx, tx, t.id, actor, "movie.dropped", t.title, "")); err != nil {
			return err
		}
	} else {
		next = []jobs.Job{{Type: jobShowDue, Key: jobShowDue}}
		for _, f := range list {
			for _, r := range f.refs {
				refs = append(refs, r)
				args := []any{t.id, r.Season, r.Number}
				_, err1 := tx.ExecContext(ctx, "UPDATE episode_copies SET current=0 WHERE show_id=? AND season=? AND number=?", args...)
				_, err2 := tx.ExecContext(ctx, "DELETE FROM backups WHERE title_id=? AND season=? AND number=?", args...)
				_, err3 := tx.ExecContext(ctx, "UPDATE episodes SET link='',note='',misses=0,next_at=0,wanted=?,pinned=pinned AND ? WHERE show_id=? AND season=? AND number=?", append([]any{!stop, !stop}, args...)...)
				if err := errors.Join(err1, err2, err3); err != nil {
					return err
				}
			}
		}
		action := "show.dropped"
		if stop {
			action = "show.taken_out"
		}
		if err := events.AddAbout(ctx, tx, t.id, part(refs...), actor, action, t.title, release.Label(refs)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, f := range list {
		if t.kind == naming.Shows {
			os.Remove(details(f.link))
		}
		s.dropSubtitles(ctx, f.link)
		if dir := filepath.Dir(f.link); dir != t.folder {
			os.Remove(dir) // only succeeds if it's empty
		}
	}
	if stop {
		return nil
	}
	return s.queue.Add(ctx, next[0])
}
