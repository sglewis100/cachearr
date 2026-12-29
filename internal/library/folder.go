package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
	State    string  `json:"state"` // plays, broken, or empty if there was no time to look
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
	if !o.link {
		if st, err := os.Lstat(path); err == nil {
			o.size = st.Size()
		}
		return o
	}
	o.size = files.Size(ctx, o.target)
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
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

func (o *outsider) facts() *fileFacts { return &fileFacts{o.release, o.target, o.service} }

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

func (s *Service) CheckFolder(ctx context.Context, kind, id string) (*FolderCheck, error) {
	t, err := s.titled(ctx, kind, id)
	if err != nil {
		return nil, err
	}
	out := &FolderCheck{Folder: t.folder, Found: []*FoundFile{}, Gone: []*GoneFile{}}
	if t.folder == "" {
		out.Trouble = "It has no folder yet. Cachearr makes one with the first file."
		return out, nil
	}
	if err := reachable(t.folder); err != nil {
		out.Trouble = err.Error()
		return out, nil
	}
	on := map[string]*namedFile{}
	for _, f := range t.files {
		on[f.link] = f
		if there(f.link) {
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
	list, err := videosIn(t.folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, errFolder
	}
	m, err := s.matcher(ctx, t)
	if err != nil {
		return nil, err
	}
	seen := map[string][3]string{}
	var ways []string
	for _, p := range list {
		if on[p] != nil {
			continue
		}
		o := s.outsider(ctx, p, seen)
		f := &FoundFile{Path: under(t.folder, p), Size: o.size, Link: o.link, Service: o.service, Episodes: []int{}}
		info, _, score := m.rate(o)
		f.Quality, f.Score = quality(info), score
		if refs := m.refs(f.Path, o); len(refs) > 0 {
			f.Season = refs[0].Season
			for _, r := range refs {
				f.Episodes = append(f.Episodes, r.Number)
			}
		}
		if kind == naming.Movies || len(f.Episodes) > 0 {
			f.New = under(t.folder, m.path(t, o, f.Season, f.Episodes))
			if h := m.has(t, f.Season, f.Episodes); h != nil && there(h.link) {
				i, _, score := m.rate(&outsider{release: h.facts.Release})
				to, _ := os.Readlink(h.link)
				f.Has = &HasNow{under(t.folder, h.link), o.link && to == o.target, quality(i), cmp.Or(m.scores[h.key], score)}
			}
		}
		out.Found, ways = append(out.Found, f), append(ways, p)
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
			if err := files.Prove(short, ways[n]); err == nil {
				f.State = "plays"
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

func (s *Service) targetOf(ctx context.Context, t *titled, f *namedFile) (target string, _ error) {
	if t.kind == naming.Movies {
		c, err := s.current(ctx, t.id)
		if c != nil {
			target = c.target
		}
		return target, err
	}
	return target, s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(target),'') FROM episode_copies WHERE show_id=? AND season=? AND number=? AND current=1", t.id, f.refs[0].Season, f.refs[0].Number).Scan(&target)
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
	Path     string `json:"path"`
	Season   int    `json:"season"`
	Episodes []int  `json:"episodes"`
	Rename   bool   `json:"rename"`
	Replace  bool   `json:"replace"` // even though there's a file already
	Last     bool   `json:"last"`    // of several, so media servers are told once
}

// AddFound takes a file from the title's folder into the library. It counts as a person's choice.
func (s *Service) AddFound(ctx context.Context, actor, kind, id string, a AddFile) error {
	ctx, done, err := s.claim(ctx, id, false)
	if err != nil {
		return err
	}
	defer done()
	t, err := s.titled(ctx, kind, id)
	if err != nil {
		return err
	}
	path, ok := inFolder(t.folder, a.Path)
	if !ok || !there(path) {
		return &Stop{"That file isn't in the folder any more. Check the folder again."}
	}
	if slices.ContainsFunc(t.files, func(f *namedFile) bool { return f.link == path }) {
		return nil // done already
	}
	m, err := s.matcher(ctx, t)
	if err != nil {
		return err
	}
	slices.Sort(a.Episodes)
	es := m.episodes(a.Season, a.Episodes)
	if kind == naming.Shows && (len(es) == 0 || len(es) != len(a.Episodes)) {
		return integrations.FieldErrors{"episodes": "Choose the episode this is."}
	}
	if err := prove(ctx, path); err != nil {
		var no *adapter.Refused
		if errors.As(err, &no) {
			return &Stop{"It can't be played, so it wasn't added."}
		}
		return err
	}
	old := m.has(t, a.Season, a.Episodes)
	if old != nil && !a.Replace && there(old.link) {
		return &Stop{"There's a file for this already."}
	}
	if old != nil {
		if on, _ := s.nowPlaying(ctx); s.isPlaying(ctx, &titled{kind: kind, id: id, title: t.title, files: []*namedFile{old}}, on) {
			return errPlaying
		}
	}
	o := s.outsider(ctx, path, map[string][3]string{})
	if o.hash == "" { // never the same as another's, so nothing that happens to one file touches others
		o.hash = "own-" + rand.Text()
	}
	// From here on, finish even if the page is closed.
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer stop()
	if to := m.path(t, o, a.Season, a.Episodes); a.Rename && to != path {
		if there(to) {
			if old == nil || old.link != to || files.Unlink(to) != nil {
				return &Stop{"There's already a file called " + filepath.Base(to) + "."}
			}
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o775); err != nil {
			return &Stop{"The folder couldn't be created: " + reason(err)}
		}
		if err := os.Rename(path, to); err != nil {
			return &Stop{"The file couldn't be renamed: " + reason(err)}
		}
		follow(path, to)
		if dir := filepath.Dir(path); dir != t.folder {
			os.Remove(dir) // only succeeds if it's empty
		}
		if !o.link {
			o.target = to
		}
		path = to
	}
	_, points, score := m.rate(o)
	if err := s.keepFound(ctx, actor, t, o, path, es, points, score); err != nil {
		return err
	}
	if err := s.dropUnused(ctx, t, path, es); err != nil {
		return err
	}
	if kind == naming.Shows {
		if err := files.Write(details(path), episodeNFO(es)); err != nil {
			s.log.Warn("could not write episode details", "error", err)
		}
		s.dressShow(ctx, m.show)
	} else if x, err := s.get(ctx, id); err == nil {
		s.dress(ctx, x)
	}
	s.recounted(ctx, id)
	s.hub.Publish(topicOf(kind))
	s.hub.Publish(HealthTopic)
	if a.Last {
		s.tell(ctx, id, t.folder)
	}
	return nil
}

func topicOf(kind string) string {
	if kind == naming.Shows {
		return ShowTopic
	}
	return Topic
}

func (s *Service) keepFound(ctx context.Context, actor string, t *titled, o *outsider, path string, es []*Episode, points []release.Point, score int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, _ := json.Marshal(append([]release.Point{}, points...))
	keep, now := s.keepsBackups(ctx), s.Now().Unix()
	const cols = "service_id,service,hash,title,target,size,score,points,manual,added,linked_at,ok_at,looked_at,check_at"
	vals := []any{o.serviceID, o.service, o.hash, o.release, o.target, o.size, score, string(b), true, false, now, now, now, now + 24*3600}
	if t.kind == naming.Movies {
		if err := s.demote(ctx, tx, "copies", "movie_id", t.id, release.Ref{}, o.serviceID, keep); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO copies(movie_id,"+cols+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", append([]any{t.id}, vals...)...); err != nil {
			return err
		}
		if err := arrive(ctx, tx, now, false, t.id, release.Ref{}, false, 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE movies SET status='available',note='',misses=0,next_at=0,link=? WHERE id=?", path, t.id); err != nil {
			return err
		}
		if err := events.AddFor(ctx, tx, t.id, actor, "movie.found", t.title, filepath.Base(path)); err != nil {
			return err
		}
		return tx.Commit()
	}
	var refs []release.Ref
	for _, e := range es {
		r := e.ref()
		refs = append(refs, r)
		if err := s.demote(ctx, tx, "episode_copies", "show_id", t.id, r, o.serviceID, keep); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO episode_copies(show_id,season,number,"+cols+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", append([]any{t.id, r.Season, r.Number}, vals...)...); err != nil {
			return err
		}
		if err := arrive(ctx, tx, now, true, t.id, r, false, 0); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE episodes SET link=?,note='',misses=0,next_at=0 WHERE show_id=? AND season=? AND number=?", path, t.id, r.Season, r.Number); err != nil {
			return err
		}
	}
	if err := events.AddAbout(ctx, tx, t.id, part(refs...), actor, "show.found", t.title, release.Label(refs)+": "+filepath.Base(path)); err != nil {
		return err
	}
	return tx.Commit()
}

// dropUnused removes the links that a new file replaced. Real files are left alone.
func (s *Service) dropUnused(ctx context.Context, t *titled, path string, es []*Episode) error {
	gone := map[string]bool{}
	if t.kind == naming.Movies {
		for _, f := range t.files {
			gone[f.link] = true
		}
	}
	for _, e := range es {
		gone[e.link] = true
	}
	delete(gone, path)
	delete(gone, "")
	for link := range gone {
		var used bool
		if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM episodes WHERE show_id=? AND link=?)", t.id, link).Scan(&used); err != nil {
			return err
		}
		if used || files.Unlink(link) != nil {
			continue
		}
		if t.kind == naming.Shows {
			os.Remove(details(link))
		}
		s.dropSubtitles(ctx, link)
	}
	return nil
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
			target, err := s.targetOf(ctx, t, f)
			if err != nil {
				return err
			}
			if there(f.link) {
				continue
			}
			if real, _ := s.isReal(ctx, t, f); real {
				return &Stop{"This was a file of your own, not a link, so Cachearr can't put it back."}
			}
			if err := prove(ctx, target); err != nil {
				return &Stop{"The file it led to can't be read right now. Look for another release instead."}
			}
			if err := os.MkdirAll(filepath.Dir(f.link), 0o775); err != nil {
				return &Stop{"The folder couldn't be created: " + reason(err)}
			}
			if err := files.Link(target, f.link); err != nil {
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
			if err := files.Unlink(f.link); err != nil {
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
		_, err2 := tx.ExecContext(ctx, "UPDATE movies SET link='',status='wanted',note='',misses=0,next_at=0 WHERE id=?", t.id)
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
