package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/integrations"
	"cachearr/internal/naming"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

// An interactive search shows everything the indexers have, whatever Cachearr thinks of it. A person
// picks a release and says which of its files is which episode. Nothing changes until they do.

const (
	findKeep = 2 * time.Hour
	findMost = 30
)

// Find is one interactive search as the page sees it.
type Find struct {
	ID       string       `json:"id"`
	Words    string       `json:"words"`
	Working  string       `json:"working"` // search, open or use, or empty
	Progress string       `json:"progress"`
	Error    string       `json:"error"`
	Results  []FindResult `json:"results"`
	Opened   *Opened      `json:"opened"`
	Done     *Used        `json:"done"`
}

// FindResult is one release that an indexer offers.
type FindResult struct {
	Key int `json:"key"`
	Result
	Covers  string `json:"covers"`
	State   string `json:"state"`   // cached, untried, own (Usenet), unchecked or uncached
	Usenet  bool   `json:"usenet"`  //
	Seeders int    `json:"seeders"` //
	Posted  int64  `json:"posted"`  // 0 if the indexer didn't say
	Current bool   `json:"current"` // it's in use for this title
	Extent  string `json:"extent"`  // series, season or episodes, or empty if its name doesn't say
	Seasons []int  `json:"seasons"` // those it has whole
	Checked bool   `json:"checked"` // its files were seen, or it's in use
	Tried   *Tried `json:"tried"`   // a post that didn't work, while that's remembered
}

// Tried is how a post from Usenet failed.
type Tried struct {
	At    int64  `json:"triedAt"` // 0 if that isn't known
	Why   string `json:"why"`
	Until int64  `json:"until"` // Cachearr itself leaves it alone until then, or for good if it's 0
}

// Opened is a release whose files are known, with Cachearr's guess of what they are.
type Opened struct {
	Key   int        `json:"key"`
	Title string     `json:"title"`
	Where string     `json:"where"`
	Added bool       `json:"added"` // it had to be added to find out
	Files []OpenFile `json:"files"`
	Plain []OpenFile `json:"byNumber,omitempty"` // by the library's own numbers, where releases go by others
	// How long the files run. Reading that needs the release in the account.
	Times   string         `json:"times"`           // reading while that's going on, ready if the rest can be read, or ask if it has to be added first
	Minutes map[string]int `json:"minutes"`         // how long each episode should run, by season/number, or the movie by an empty name
	Usual   map[int]int    `json:"usual,omitempty"` // seasons whose files run this percentage of what's listed
}

type OpenFile struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Season   int    `json:"season"`
	Episodes []int  `json:"episodes"`       // empty when Cachearr isn't sure
	Part     int    `json:"part,omitempty"` // of an episode in several files
	Movie    bool   `json:"movie"`
	Seconds  int    `json:"seconds,omitempty"` // how long it runs, once that's read
	Unread   bool   `json:"unread,omitempty"`  // it couldn't be read
}

// Used is how linking went.
type Used struct {
	Linked int         `json:"linked"`
	Failed []NotLinked `json:"failed"`
	Wrong  []int64     `json:"wrong"` // backups that likely hold what the new files replaced
}

type NotLinked struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type handSearch struct {
	mu       sync.Mutex
	view     Find
	kind, id string
	t        *tools
	list     []*candidate
	open     *candidate
	files    []adapter.File
	dir      string            // where they are, once the release is in the account
	placed   map[string]string // what the files are called there, if that differs
	at       time.Time
	cancel   context.CancelFunc
	quiet    context.CancelFunc // ends the reading of running times
}

func (f *handSearch) set(change func(*Find)) { f.mu.Lock(); defer f.mu.Unlock(); change(&f.view) }

func (f *handSearch) see() *Find {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.view
	v.Results = slices.Clone(v.Results)
	return &v
}

// StartFind asks every indexer for the words. The page follows along with SeeFind.
func (s *Service) StartFind(ctx context.Context, kind, id, words string) (*Find, error) {
	words = strings.Join(strings.Fields(words), " ")
	if words == "" || len(words) > 200 {
		return nil, integrations.FieldErrors{"words": "Enter something to search for."}
	}
	if _, err := s.titled(ctx, kind, id); err != nil {
		return nil, err
	}
	f := &handSearch{view: Find{ID: rand.Text(), Words: words, Results: []FindResult{}}, kind: kind, id: id, at: s.Now()}
	s.mu.Lock()
	for n := 0; n < len(s.finds); { // the oldest go first
		if old := s.finds[n]; len(s.finds) >= findMost || s.Now().Sub(old.at) > findKeep {
			old.stop()
			s.finds = slices.Delete(s.finds, n, n+1)
			continue
		}
		n++
	}
	s.finds = append(s.finds, f)
	s.mu.Unlock()
	s.runFind(ctx, f, "search", "Asking the indexers.", func(ctx context.Context) error { return s.findAll(ctx, f) })
	return f.see(), nil
}

func (f *handSearch) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hush()
	if f.cancel != nil && f.view.Working != "use" { // what's being linked is finished
		f.cancel()
	}
}

func (s *Service) searchByID(kind, id, find string) (*handSearch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.finds {
		if f.view.ID == find && f.kind == kind && f.id == id {
			return f, nil
		}
	}
	return nil, &Stop{"This search is no longer remembered. Search again."}
}

func (s *Service) SeeFind(kind, id, find string) (*Find, error) {
	f, err := s.searchByID(kind, id, find)
	if err != nil {
		return nil, err
	}
	return f.see(), nil
}

// EndFind stops a search nobody looks at any more.
func (s *Service) EndFind(kind, id, find string) {
	f, err := s.searchByID(kind, id, find)
	if err != nil {
		return
	}
	f.stop()
	if f.see().Working != "use" {
		s.mu.Lock()
		s.finds = slices.DeleteFunc(s.finds, func(o *handSearch) bool { return o == f })
		s.mu.Unlock()
	}
}

// runFind does one step in the background, because indexers and services can take minutes.
func (s *Service) runFind(ctx context.Context, f *handSearch, step, progress string, do func(context.Context) error) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 7*time.Minute)
	f.mu.Lock()
	if f.view.Working != "" {
		f.mu.Unlock()
		cancel()
		return false
	}
	f.cancel = cancel
	f.view.Working, f.view.Progress, f.view.Error, f.view.Done = step, progress, "", nil
	f.mu.Unlock()
	go func() {
		defer cancel()
		err := do(ctx)
		text := ""
		var stop *Stop
		var out *remote.Outage
		var no *adapter.Refused
		switch {
		case err == nil:
		case errors.As(err, &stop):
			text = stop.Message
		case errors.As(err, &out) && out.Late:
			text = out.Message + " Try it again in a few minutes."
		case errors.As(err, &out):
			text = out.Message
		case errors.As(err, &no):
			text = no.Message
		case ctx.Err() != nil:
			text = "It took too long. Try again."
		default:
			s.log.Error("interactive search failed", "error", err)
			text = "Something went wrong. Try again."
		}
		f.set(func(v *Find) { v.Working, v.Progress, v.Error = "", "", text })
	}()
	return true
}

func (s *Service) findAll(ctx context.Context, f *handSearch) error {
	missing := s.Missing
	if f.kind == naming.Shows {
		missing = s.MissingShows
	}
	t, err := s.toolsFor(ctx, missing)
	if err != nil {
		return err
	}
	judge, learn, err := s.judgeFor(ctx, f.kind, f.id)
	if err != nil {
		return err
	}
	list, err := s.gather(ctx, t, func(x adapter.IndexerService) ([]adapter.Release, error) {
		return x.Search(ctx, f.view.Words, f.kind == naming.Movies, t.usenet())
	}, judge)
	if err != nil {
		return err
	}
	learn(list)
	f.set(func(v *Find) { v.Progress = "Checking what's cached." })
	t.grabbed = nzbTries // looking costs none of the day's NZB files
	if err := s.checkCache(ctx, t, list, func(c *candidate, _ []adapter.File) string { return "" }); err != nil {
		return err
	}
	used, err := s.usedHashes(ctx, f.id)
	if err != nil {
		return err
	}
	sortCandidates(list)
	rows := make([]FindResult, len(list))
	for n, c := range list {
		rows[n] = s.findRow(t, n, c)
		rows[n].Current = c.r.Hash != "" && used[c.r.Hash]
		rows[n].Checked = rows[n].Current
		if rows[n].Tried, err = s.tried(ctx, f.id, &rows[n]); err != nil {
			return err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t, f.list, f.view.Results = t, list, rows
	return nil
}

func (s *Service) findRow(t *tools, n int, c *candidate) FindResult {
	r := FindResult{Key: n, Usenet: c.r.Usenet, Seeders: c.r.Seeders, Posted: c.r.Posted, Covers: release.Label(c.refs), Extent: c.extent, Seasons: append([]int{}, c.seasons...),
		Result: Result{Hash: c.r.Hash, Title: c.r.Title, Indexer: c.r.Indexer, Size: cmp.Or(c.r.Size, c.size), Score: c.score, Points: append([]release.Point{}, c.v.Points...), Reason: c.v.Rejected, Untried: names(c.untried)}}
	switch {
	case c.service != nil && c.service != t.own:
		r.State, r.Service = "cached", c.service.Name
	case c.r.Usenet && t.own != nil:
		r.State, r.Service = "own", t.own.Name
	case len(c.untried) > 0:
		r.State = "untried"
	case c.r.Usenet || c.r.Hash == "":
		r.State = "unchecked"
	default:
		r.State = "uncached"
	}
	return r
}

// tried tells how a post failed on the person's own Usenet provider, or nil if it didn't lately.
func (s *Service) tried(ctx context.Context, id string, r *FindResult) (*Tried, error) {
	if r.State != "own" || r.Hash == "" || r.Current {
		return nil, nil
	}
	x := &Tried{}
	err := s.db.QueryRowContext(ctx, "SELECT reason,until FROM avoid WHERE service='usenet' AND hash=? AND (until=0 OR until>?)", r.Hash, s.Now().Unix()).Scan(&x.Why, &x.Until)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	start := r.Title + ": "
	return x, s.db.QueryRowContext(ctx, "SELECT coalesce(max(at),0) FROM events WHERE ref=? AND action='movie.release_failed' AND substr(detail,1,length(?2))=?2", id, start).Scan(&x.At)
}

// judgeFor says what Cachearr itself thinks of a release. With learn, it takes in what a list of them
// shows about the order of the episodes, and judges them again if that matters.
func (s *Service) judgeFor(ctx context.Context, kind, id string) (judge func(adapter.Release) *candidate, learn func([]*candidate), _ error) {
	if kind == naming.Movies {
		m, err := s.get(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		p, _, err := s.findProfile(ctx, m.Profile)
		return func(r adapter.Release) *candidate {
			return &candidate{r: r, v: release.Judge(r, &m.Info, p, []string{"en"})}
		}, func([]*candidate) {}, err
	}
	x, err := s.show(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	all, err := s.episodes(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	p, _, err := s.findProfile(ctx, x.Profile)
	series := s.series(ctx, x, all)
	judge = func(r adapter.Release) *candidate {
		v, refs := series.Judge(r, p, []string{"en"})
		c := &candidate{r: r, v: v, refs: refs}
		c.extent, c.seasons = series.Extent(r.Title)
		return c
	}
	return judge, func(list []*candidate) {
		var titles []string
		for _, c := range list {
			titles = append(titles, c.r.Title)
		}
		if s.learn(ctx, id, series, titles) { // now that more is known about the order
			for _, c := range list {
				x := judge(c.r)
				if x.v.Rejected == "" && c.r.Hash == "" && !c.r.Usenet {
					x.v.Rejected = c.v.Rejected
				}
				c.v, c.refs = x.v, x.refs
			}
		}
	}, err
}

func (s *Service) usedHashes(ctx context.Context, id string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT hash FROM copies WHERE movie_id=?1 AND current=1 UNION SELECT hash FROM episode_copies WHERE show_id=?1 AND current=1", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		out[h] = true
	}
	return out, rows.Err()
}

// OpenFind gets the files of one result. Where they aren't known yet, that means adding it.
// The running times are read for the season it was for first.
func (s *Service) OpenFind(ctx context.Context, kind, id, find string, key, season int) (*Find, error) {
	f, err := s.searchByID(kind, id, find)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	ok := key >= 0 && key < len(f.list)
	f.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	if !s.runFind(ctx, f, "open", "Looking at its files.", func(ctx context.Context) error {
		f.mu.Lock()
		f.hush()
		f.dir, f.placed, f.view.Opened = "", nil, nil
		f.mu.Unlock()
		c := f.list[key]
		dir, files, added, err := s.openUp(ctx, f, c)
		if row := s.findRow(f.t, key, c); err == nil || c.r.Hash != "" { // what was found out about it
			f.mu.Lock()
			old := f.view.Results[key]
			f.mu.Unlock()
			row.Current, row.Checked = old.Current, err == nil || old.Checked
			if !row.Checked {
				if row.Tried, _ = s.tried(ctx, f.id, &row); row.Tried == nil {
					row.Tried = old.Tried
				}
			}
			f.set(func(v *Find) {
				if row.Reason = old.Reason; row.Checked && old.Tried != nil && old.Reason == old.Tried.Why {
					row.Reason = "" // it works after all
				}
				var no *adapter.Refused
				if errors.As(err, &no) && !no.Limit {
					row.Reason = no.Message
				}
				v.Results[key] = row
			})
		}
		if err != nil {
			return err
		}
		o := &Opened{Key: key, Title: c.r.Title, Where: c.service.Name, Added: added, Times: "ask"}
		if o.Files, o.Plain, err = s.suggest(ctx, f, c, files); err != nil {
			return err
		}
		if len(o.Files) == 0 {
			return &Stop{"It has no video files."}
		}
		if o.Minutes, o.Usual, err = s.shouldRun(ctx, f); err != nil {
			return err
		}
		f.mu.Lock()
		f.open, f.files, f.dir, f.view.Opened = c, files, dir, o
		f.mu.Unlock()
		if dir != "" {
			s.readTimes(f, season, false)
		}
		return nil
	}) {
		return nil, &Stop{"Cachearr is still busy with this search."}
	}
	return f.see(), nil
}

// openUp finds a release's files. TorBox tells them from its cache, so nothing is added for that.
func (s *Service) openUp(ctx context.Context, f *handSearch, c *candidate) (dir string, files []adapter.File, added bool, _ error) {
	t := f.t
	t.grabbed, t.chosen = 0, true
	c.v.Rejected, c.v.Blocked = "", false // the person knows better
	if c.r.Usenet && c.service == nil && t.own != nil && !slices.ContainsFunc(t.debrids, func(d integrations.Ready) bool { return t.usenetFor(&d) != nil }) {
		c.service = t.own
	}
	if c.service == nil && len(c.untried) == 0 {
		f.set(func(v *Find) { v.Progress = "Checking whether it's cached." })
		if c.r.Hash == "" && !c.r.Usenet {
			if err := c.from.Resolve(ctx, &c.r); err != nil || c.r.Hash == "" {
				return "", nil, false, &Stop{"The indexer didn't provide its details, so it can't be used."}
			}
		}
		c.v.Points = slices.DeleteFunc(c.v.Points, func(p release.Point) bool { return p.Label == availability })
		if err := s.checkCache(ctx, t, []*candidate{c}, func(*candidate, []adapter.File) string { return "" }); err != nil {
			return "", nil, false, err
		}
		if c.service == nil && len(c.untried) == 0 {
			if c.nofile != "" {
				return "", nil, false, &Stop{c.nofile}
			}
			return "", nil, false, &Stop{cmp.Or(c.v.Rejected, "It isn't cached, so it can't be used.")}
		}
		c.v.Rejected = ""
	}
	if c.service != nil && len(c.files) > 0 {
		return "", c.files, false, nil
	}
	return s.obtainChosen(ctx, f, c)
}

// obtainChosen adds a release, wherever it turns out to be cached, and lists what's in it.
func (s *Service) obtainChosen(ctx context.Context, f *handSearch, c *candidate) (dir string, files []adapter.File, added bool, err error) {
	var without, said []string // where it isn't cached, and what other services said
	if c.service == nil && f.t.failure == nil && !c.r.Usenet {
		for _, d := range f.t.debrids { // these were asked before
			without = append(without, d.Name)
		}
	}
	for {
		guess := c.guess()
		if c.service == nil {
			text := "It isn't cached"
			if len(without) > 0 {
				text += " on " + either(without)
			}
			if len(said) == 0 {
				text += ", so it can't be used"
			} else if len(without) == 0 {
				text = ""
			}
			return "", nil, false, &adapter.Refused{Message: strings.TrimSpace(strings.TrimPrefix(text+". ", ". ") + strings.Join(said, " "))}
		}
		switch {
		case c.service == f.t.own:
			f.set(func(v *Find) {
				v.Progress = "Decypharr is checking the post at your Usenet provider. This can take a minute."
			})
		case guess:
			f.set(func(v *Find) {
				v.Progress = "Trying it on " + c.service.Name + "."
				if len(c.untried) > 1 {
					v.Progress += " If it isn't there, " + names(c.untried[1:]) + " will be next."
				}
			})
		default:
			f.set(func(v *Find) { v.Progress = "Getting it ready on " + c.service.Name + "." })
		}
		if dir, files, added, err = s.obtain(ctx, f.t, c); err == nil {
			return
		}
		var no *adapter.Refused
		d := c.service
		if guess && errors.As(err, &no) && no.Uncached {
			if _, err := s.guessed(ctx, c, err, nil); err != nil {
				return "", nil, false, err
			}
			without = append(without, d.Name)
			continue
		}
		refused := errors.As(err, &no) && c.service != nil
		if refused && c.r.Hash != "" { // so that searches leave it alone as well
			why := c.v.Rejected
			if err := s.failed(ctx, c, err, f.id, c.r.Title); err != nil {
				return "", nil, false, err
			}
			c.v.Rejected = why
		}
		if refused && guess && len(c.untried) > 0 { // another service may still have it
			said = append(said, no.Message)
			c.service, c.untried = nil, c.untried[1:]
			continue
		}
		if guess { // it can be tried again
			c.service = nil
		}
		return
	}
}

func either(list []string) string {
	if len(list) < 3 {
		return strings.Join(list, " or ")
	}
	return strings.Join(list[:len(list)-1], ", ") + " or " + list[len(list)-1]
}

// suggest lists the videos in a release, with what each most likely is.
func (s *Service) suggest(ctx context.Context, f *handSearch, c *candidate, files []adapter.File) (list, plain []OpenFile, _ error) {
	refs, numbers, parts := map[string][]release.Ref{}, map[string][]release.Ref{}, map[string]int{}
	if f.kind == naming.Movies {
		m, err := s.get(ctx, f.id)
		if err != nil {
			return nil, nil, err
		}
		if v, why := s.movieFile(ctx, m, files, c.r.Title); why == "" {
			refs[v.Name] = []release.Ref{{}}
		}
	} else {
		x, err := s.show(ctx, f.id)
		if err != nil {
			return nil, nil, err
		}
		all, err := s.episodes(ctx, f.id)
		if err != nil {
			return nil, nil, err
		}
		series := s.series(ctx, x, all)
		series.Picked = true
		used := map[release.Ref]bool{}
		sorted := series.Sort(files, c.r.Title)
		for r, v := range sorted.Files {
			used[r] = true
			if len(sorted.Parts[r]) == 0 {
				refs[v.Name] = append(refs[v.Name], r)
			}
			for n, v := range sorted.Parts[r] {
				refs[v.Name], parts[v.Name] = []release.Ref{r}, n+1
			}
		}
		for _, v := range files { // the person sees these before anything is linked
			if r, ok := series.Mentions(v.Name); ok && len(refs[v.Name]) == 0 && !used[r] && release.IsVideo(v.Name) {
				refs[v.Name], used[r] = []release.Ref{r}, true
			}
		}
		for r, v := range series.ByNumber(files, c.r.Title) {
			numbers[v.Name] = append(numbers[v.Name], r)
		}
	}
	list = f.listed(files, refs, parts)
	if len(numbers) > 0 {
		plain = f.listed(files, numbers, nil)
		if slices.EqualFunc(list, plain, func(a, b OpenFile) bool {
			return a.Season == b.Season && a.Part == b.Part && slices.Equal(a.Episodes, b.Episodes)
		}) {
			plain = nil
		}
	}
	return list, plain, nil
}

func (f *handSearch) listed(files []adapter.File, refs map[string][]release.Ref, parts map[string]int) []OpenFile {
	out := []OpenFile{}
	for _, v := range files {
		if !release.IsVideo(v.Name) {
			continue
		}
		o := OpenFile{Name: v.Name, Size: v.Size, Episodes: []int{}, Part: parts[v.Name]}
		list := refs[v.Name]
		slices.SortFunc(list, release.Ref.Compare)
		for _, r := range list {
			if f.kind == naming.Movies {
				o.Movie = true
			} else {
				o.Season, o.Episodes = r.Season, append(o.Episodes, r.Number)
			}
		}
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b OpenFile) int { return naturally(a.Name, b.Name) })
	return out
}

// naturally sorts "Episode 2" before "Episode 10".
func naturally(a, b string) int {
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	for a, b := strings.ToLower(a), strings.ToLower(b); a != "" && b != ""; {
		if digit(a[0]) && digit(b[0]) {
			n, m := 0, 0
			for n < len(a) && digit(a[n]) {
				n++
			}
			for m < len(b) && digit(b[m]) {
				m++
			}
			x, y := strings.TrimLeft(a[:n], "0"), strings.TrimLeft(b[:m], "0")
			if d := cmp.Or(len(x)-len(y), strings.Compare(x, y)); d != 0 {
				return d
			}
			a, b = a[n:], b[m:]
			continue
		}
		if a[0] != b[0] {
			return int(a[0]) - int(b[0])
		}
		a, b = a[1:], b[1:]
	}
	return cmp.Or(len(a)-len(b), strings.Compare(a, b))
}

// UseFind is what a person decided about the opened release.
type UseFind struct {
	Key    int        `json:"key"`
	Files  []OpenFile `json:"files"`
	Anyway bool       `json:"anyway"` // even for files being played
}

// UseFind links the files as the person matched them.
func (s *Service) UseFind(ctx context.Context, actor, kind, id, find string, u UseFind) (*Find, error) {
	f, err := s.searchByID(kind, id, find)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	c, files := f.open, f.files
	ok := c != nil && f.view.Opened != nil && f.view.Opened.Key == u.Key && f.view.Working == ""
	f.mu.Unlock()
	if !ok {
		return nil, &Stop{"Choose the release again first."}
	}
	want, order := map[release.Ref][]adapter.File{}, map[release.Ref][]int{}
	for _, o := range u.Files {
		n := slices.IndexFunc(files, func(v adapter.File) bool { return v.Name == o.Name })
		if n < 0 || !release.IsVideo(o.Name) {
			return nil, ErrNotFound
		}
		refs := []release.Ref{}
		if o.Movie && kind == naming.Movies {
			refs = append(refs, release.Ref{})
		}
		for _, e := range o.Episodes {
			if kind == naming.Shows {
				refs = append(refs, release.Ref{Season: o.Season, Number: e})
			}
		}
		for _, r := range refs {
			if len(refs) > 1 && o.Part > 0 {
				return nil, integrations.FieldErrors{"files": "A file that is a part can only be of one episode."}
			}
			want[r], order[r] = append(want[r], files[n]), append(order[r], o.Part)
		}
	}
	for r, list := range want {
		if len(list) == 1 {
			continue
		}
		sorted := make([]adapter.File, len(list))
		for n, p := range order[r] {
			if p < 1 || p > len(list) || sorted[p-1].Name != "" {
				return nil, integrations.FieldErrors{"files": "Two files are set to the same thing. Leave one of them out, or number them as parts of the episode."}
			}
			sorted[p-1] = list[n]
		}
		want[r] = sorted
	}
	if len(want) == 0 {
		return nil, integrations.FieldErrors{"files": "Choose what at least one file is."}
	}
	if kind == naming.Movies {
		m, err := s.get(ctx, id)
		if err != nil {
			return nil, err
		}
		if now, err := s.current(ctx, id); err != nil {
			return nil, err
		} else if !u.Anyway && now != nil && !now.bad() && s.holdMovie(ctx, m, request{}) {
			return nil, errPlaying
		}
	} else {
		all, err := s.episodes(ctx, id)
		if err != nil {
			return nil, err
		}
		playing, _ := s.nowPlaying(ctx)
		for r := range want {
			x, e := episodeOf(all, r)
			if e == nil {
				return nil, ErrNotFound
			}
			if !u.Anyway && e.link != "" && !e.Copy.bad() && x.playing(playing, e) {
				return nil, errPlaying
			}
		}
	}
	if !s.runFind(ctx, f, "use", "Getting it ready.", func(ctx context.Context) error {
		f.mu.Lock()
		f.hush() // the files are read for real now
		f.mu.Unlock()
		done, err := s.useChosen(ctx, f, c, actor, want, u.Anyway)
		if err == nil {
			f.set(func(v *Find) { v.Done, v.Opened = done, nil })
		}
		return err
	}) {
		return nil, &Stop{"Cachearr is still busy with this search."}
	}
	return f.see(), nil
}

func episodeOf(all []*Season, r release.Ref) (*Season, *Episode) {
	for _, x := range all {
		for _, e := range x.Episodes {
			if e.ref() == r {
				return x, e
			}
		}
	}
	return nil, nil
}

func (s *Service) useChosen(ctx context.Context, f *handSearch, c *candidate, actor string, want map[release.Ref][]adapter.File, anyway bool) (*Used, error) {
	f.set(func(v *Find) { v.Progress = "Waiting for another search of this title to finish." })
	outer := ctx
	ctx, leave, err := s.claim(ctx, f.id, false)
	if err != nil {
		return nil, err
	}
	free := sync.OnceFunc(leave)
	defer free()
	dir, list, added, err := s.obtainChosen(ctx, f, c)
	if err != nil {
		return nil, err
	}
	f.set(func(v *Find) { v.Progress = "Checking that the files play." })
	// The mount may name its folders differently than the service did.
	type found struct {
		file adapter.File
		held
		refs []release.Ref
		err  error
	}
	byName := map[string]*found{}
	done := &Used{Failed: []NotLinked{}, Wrong: []int64{}}
	var missed []string
	for r, parts := range want {
		var here []adapter.File
		size := int64(0)
		for _, v := range parts {
			m, ok := release.Locate(list, v)
			if !ok {
				if !slices.Contains(missed, v.Name) {
					missed = append(missed, v.Name)
					done.Failed = append(done.Failed, NotLinked{v.Name, "It isn't in the mount."})
				}
				continue
			}
			here, size = append(here, m), size+m.Size
		}
		if len(here) < len(parts) {
			continue
		}
		m := here[0]
		if byName[m.Name] == nil {
			byName[m.Name] = &found{file: m, held: held{size: size}}
			if len(here) > 1 {
				byName[m.Name].parts = piecesOf(dir, here)
			}
		}
		byName[m.Name].refs = append(byName[m.Name].refs, r)
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	for _, x := range byName {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			x.err = proveParts(ctx, filepath.Join(dir, x.file.Name), x.parts, c.usenet())
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var names []string
	for name, x := range byName {
		if x.err != nil {
			done.Failed = append(done.Failed, NotLinked{name, x.err.Error()})
			continue
		}
		names = append(names, name)
		done.Linked += len(x.refs)
	}
	slices.SortFunc(names, naturally)
	slices.SortFunc(done.Failed, func(a, b NotLinked) int { return naturally(a.Name, b.Name) })
	if len(names) == 0 {
		return nil, &Stop{"None of the chosen files could be read, so nothing changed."}
	}
	f.set(func(v *Find) { v.Progress = "Linking." })
	if err := s.remember(ctx, f.id, c.r.Title, want); err != nil {
		return nil, err
	}
	look := lookRequest{ID: f.id, Season: anySeason}
	if f.kind == naming.Movies {
		m, err := s.get(ctx, f.id)
		if err != nil {
			return nil, err
		}
		if err := errors.Join(forget(ctx, s.db, m.ID, release.Ref{}), s.place(ctx, f.t, m, c, filepath.Join(dir, names[0]), byName[names[0]].file.Size, added, request{ID: m.ID, Hash: c.r.Hash, Actor: actor, Anyway: anyway, Manual: true}, "movie.linked")); err != nil {
			return nil, err
		}
	} else {
		x, err := s.show(ctx, f.id)
		if err != nil {
			return nil, err
		}
		all, err := s.episodes(ctx, f.id)
		if err != nil {
			return nil, err
		}
		h := &hunt{Service: s, q: showRequest{ID: f.id, Hash: c.r.Hash, Actor: actor, Anyway: anyway}, x: x, t: f.t, left: map[release.Ref]*Episode{}}
		// One season at a time, since each has its own folder.
		bySeason := map[int][]string{}
		groups, about, was := map[string][]*Episode{}, map[string]held{}, map[release.Ref]string{}
		for _, name := range names {
			for _, r := range byName[name].refs {
				season, e := episodeOf(all, r)
				if e == nil {
					return nil, ErrNotFound
				}
				h.season = season
				groups[name] = append(groups[name], e)
				if e.Copy != nil {
					was[r] = e.Copy.target
				}
				if err := forget(ctx, s.db, x.ID, r); err != nil {
					return nil, err
				}
			}
			about[name] = byName[name].held
			n := groups[name][0].Season
			bySeason[n] = append(bySeason[n], name)
		}
		for n, names := range bySeason {
			h.season = all[slices.IndexFunc(all, func(o *Season) bool { return o.Number == n })]
			if err := h.place(ctx, c, dir, names, groups, about, added, "show.linked"); err != nil {
				return nil, err
			}
			note := fmt.Sprintf("Linked %d episodes from the release you matched.", countOf(names, groups))
			if countOf(names, groups) == 1 {
				note = "Linked 1 episode from the release you matched."
			}
			if _, err := s.db.ExecContext(ctx, "UPDATE seasons SET note=? WHERE show_id=? AND number=?", note, x.ID, n); err != nil {
				return nil, err
			}
		}
		if len(bySeason) == 1 {
			look.Season = h.season.Number
		}
		if done.Wrong, err = s.wrongBackups(ctx, f.id, was); err != nil {
			return nil, err
		}
	}
	free()
	return done, s.alsoBackups(outer, look, true)
}

func countOf(names []string, groups map[string][]*Episode) (n int) {
	for _, name := range names {
		n += len(groups[name])
	}
	return
}

// remember keeps what a person said about a release's files, for its other copies and for repairs.
func (s *Service) remember(ctx context.Context, id, title string, want map[release.Ref][]adapter.File) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for r, list := range want {
		for _, f := range list {
			if _, err := tx.ExecContext(ctx, "DELETE FROM matched WHERE title_id=? AND release=? AND file=?", id, title, f.Name); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM matched WHERE title_id=? AND release=? AND season=? AND number=?", id, title, r.Season, r.Number); err != nil {
			return err
		}
	}
	for r, list := range want {
		for n, f := range list {
			if _, err := tx.ExecContext(ctx, "INSERT INTO matched(title_id,release,file,size,season,number,part) VALUES(?,?,?,?,?,?,?)", id, title, f.Name, f.Size, r.Season, r.Number, n+1); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// choices are what people said before about releases of a title.
func (s *Service) choices(ctx context.Context, id string) map[string]map[release.Ref][]adapter.File {
	out := map[string]map[release.Ref][]adapter.File{}
	rows, err := s.db.QueryContext(ctx, "SELECT release,file,size,season,number FROM matched WHERE title_id=? ORDER BY part", id)
	if err != nil {
		s.log.Error("could not read matched files", "error", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var title string
		var f adapter.File
		var r release.Ref
		if err := rows.Scan(&title, &f.Name, &f.Size, &r.Season, &r.Number); err != nil {
			s.log.Error("could not read matched files", "error", err)
			return out
		}
		if out[title] == nil {
			out[title] = map[release.Ref][]adapter.File{}
		}
		out[title][r] = append(out[title][r], f)
	}
	return out
}

// movieFile picks the movie from a release's files, going by what a person said if they did.
func (s *Service) movieFile(ctx context.Context, m *Movie, list []adapter.File, title string) (adapter.File, string) {
	if f, ok := release.Chosen(list, s.choices(ctx, m.ID)[title])[release.Ref{}]; ok {
		return f[0], ""
	}
	return release.MainVideo(list, &m.Info)
}
