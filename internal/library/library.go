// Package library looks after the user's movies: what they want, what's linked, and why.
package library

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"crypto/rand"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/files"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/live"
	"cachearr/internal/preview"
	"cachearr/internal/release"
	"cachearr/internal/remote"
	"cachearr/internal/sportarr"
	"cachearr/internal/tvmaze"
)

const (
	jobSearch  = "movie.search"
	jobDue     = "movie.due"
	jobRefresh = "movie.refresh"
	Topic      = "movies"
	ShowTopic  = "shows"
)

var ErrNotFound = errors.New("title not found")

// Stop is a problem the person can fix, worded for them.
type Stop struct{ Message string }

func (s *Stop) Error() string { return s.Message }

// DefaultFolder is used until another is chosen, if it's there. The example Docker setup maps it.
const (
	DefaultFolder = "/library/movies"
	DefaultShows  = "/library/shows"
)

type Settings struct {
	Folder    string `json:"folder"`
	Shows     string `json:"shows"` // the folder for TV shows
	Profile   string `json:"profile"`
	Available string `json:"available"` // when to start looking: cinema, digital or physical
	SportsOn  bool   `json:"sportsOn"`
	Sports    string `json:"sports"` // the folder for sports, "" while they're off
}

type Service struct {
	db         *sql.DB
	conn       *integrations.Service
	queue      *jobs.Queue
	hub        *live.Hub
	log        *slog.Logger
	art        string // folder for downloaded pictures
	Now        func() time.Time
	Timing     *timing.Timing
	Usual      string // the default movies folder
	UsualShows string
	Times      func(ctx context.Context, tvdb int, imdb string) ([]tvmaze.Airing, error) // exact air times and TVmaze's numbers, or nil
	Wait       time.Duration                                                             // how long a new item may take to appear in the mount

	mu      sync.Mutex
	busy    map[string]*work
	whole   map[string]bool            // shows being searched from top to bottom
	finds   []*handSearch              // interactive searches
	learned map[string]*release.Series // by show, the order its episodes were found to have
	early   map[string]*ahead          // by show, the next season's search
	looks   map[string]Look            // by title, the latest search for backups that a person started

	switchTo  *SwitchPlan      // what switching the episode order would do, guarded by mu
	related   map[int]lists    // by TMDB number, guarded by mu
	beat      pulse            // the latest round of file checks, guarded by mu
	round     sync.Mutex       // held during one
	services  atomic.Int32     // debrid services that can hold a release
	moving    sync.Mutex       // held while a link moves to another mount
	renaming  sync.Mutex       // one round of renaming at a time
	strays    map[string]stray // releases that aren't in their service's mount, guarded by round
	seek      string           // the title backups are being looked for, guarded by mu
	stills    map[string]still // where each playback was, guarded by mu
	bettering string           // the title something better is being looked for, guarded by mu
	improving sync.Mutex       // held while looking for upgrades
	watch     watching         // what was being played a moment ago, guarded by mu
	Fresh     time.Duration    // how long that counts
	filling   sync.Mutex       // held while looking for backups
	Clips     *preview.Maker
	Probe     func(ctx context.Context, path string) (*preview.Info, error) // reads what a file says about itself
	Pause     time.Duration                                                 // before reading a file again that failed
	scoresAt  time.Time                                                     // when scores may be asked for again after a failure, guarded by mu
	proven    map[string]time.Time                                          // files that Check folder read a moment ago, guarded by mu

	Sportarr    *sportarr.Client // sports schedules
	UsualSports string
	reading     sync.Mutex // held while schedules are read
	sorting     sync.Mutex // held while a league's events are sorted
	catalogued  sync.Mutex // held while the names of all leagues are read
	linking     sync.Mutex // held while an episode number is picked for an event
}

// work is the one thing being done to a movie. Removing the movie cancels it.
type work struct {
	cancel context.CancelFunc
	done   chan struct{}
	idle   bool // it gives way to anything else, guarded by mu
}

func New(db *sql.DB, conn *integrations.Service, q *jobs.Queue, hub *live.Hub, log *slog.Logger, art string) *Service {
	s := &Service{db: db, conn: conn, queue: q, hub: hub, log: log, art: art, Now: time.Now, Usual: DefaultFolder, UsualShows: DefaultShows, UsualSports: DefaultSports, Wait: 2 * time.Minute, Pause: 5 * time.Second, Fresh: 4 * time.Second, Clips: preview.New(filepath.Join(filepath.Dir(art), "preview")), busy: map[string]*work{}, whole: map[string]bool{}, looks: map[string]Look{}, early: map[string]*ahead{}, learned: map[string]*release.Series{}, related: map[int]lists{}, proven: map[string]time.Time{}}
	s.Probe = s.Clips.Look
	q.Handle(jobSearch, func(ctx context.Context, p json.RawMessage) error {
		var a request
		if err := json.Unmarshal(p, &a); err != nil {
			return err
		}
		err := s.search(ctx, a)
		if errors.Is(err, ErrNotFound) {
			return nil // removed since it was queued
		}
		return err
	})
	s.handleShows()
	s.handleSports(q)
	q.Handle(jobDue, func(ctx context.Context, _ json.RawMessage) error { return s.due(ctx) })
	q.Handle(jobRefresh, func(ctx context.Context, _ json.RawMessage) error {
		if err := s.tidyNZBs(ctx); err != nil {
			s.log.Error("could not tidy old NZB files", "error", err)
		}
		return s.refresh(ctx)
	})
	q.Handle(jobHealth, func(ctx context.Context, _ json.RawMessage) error {
		err := s.inspect(ctx)
		s.recounted(ctx, "")
		return err
	})
	q.EverySo(func() time.Duration { return s.Timing.For(timing.Round) }, jobs.Job{Type: jobHealth, Key: jobHealth})
	q.Handle(jobUpgrades, func(ctx context.Context, _ json.RawMessage) error { return s.upgradeRound(ctx) })
	q.Every(round, upgradeJob(0))
	q.Handle(jobLook, func(ctx context.Context, p json.RawMessage) error {
		var a lookRequest
		if err := json.Unmarshal(p, &a); err != nil {
			return err
		}
		return s.lookFor(ctx, a)
	})
	q.Handle(jobBackups, func(ctx context.Context, _ json.RawMessage) error {
		s.recounted(ctx, "")
		return s.fillBackups(ctx)
	})
	q.Every(round, jobs.Job{Type: jobBackups, Key: jobBackups})
	q.Handle(jobRename, func(ctx context.Context, _ json.RawMessage) error { return s.renameWaiting(ctx) })
	q.Every(5*time.Minute, jobs.Job{Type: jobRename, Key: jobRename}) // also goes on after a restart
	q.Handle(jobOrderCheck, func(ctx context.Context, p json.RawMessage) error {
		var order string
		if err := json.Unmarshal(p, &order); err != nil {
			return err
		}
		return s.planSwitch(ctx, order)
	})
	q.Handle(jobMarks, func(ctx context.Context, _ json.RawMessage) error { return s.giveMarks(ctx) })
	q.Every(switchWait, jobs.Job{Type: jobMarks, Key: jobMarks})
	q.Handle(jobGaps, func(ctx context.Context, _ json.RawMessage) error { return s.noteGaps(ctx) })
	q.Every(round, jobs.Job{Type: jobGaps, Key: jobGaps})
	q.Every(time.Minute, jobs.Job{Type: jobDue, Key: jobDue})
	q.Every(6*time.Hour, jobs.Job{Type: jobRefresh, Key: jobRefresh})
	return s
}

// claim waits for its turn on one movie.
func (s *Service) claim(ctx context.Context, id string, interrupt bool) (context.Context, func(), error) {
	for {
		s.mu.Lock()
		w := s.busy[id]
		if w == nil {
			inner, cancel := context.WithCancel(ctx)
			w = &work{cancel: cancel, done: make(chan struct{})}
			s.busy[id] = w
			s.mu.Unlock()
			return inner, func() {
				cancel()
				s.mu.Lock()
				delete(s.busy, id)
				s.mu.Unlock()
				close(w.done)
			}, nil
		}
		give := interrupt || w.idle
		s.mu.Unlock()
		if give {
			w.cancel()
		}
		select {
		case <-w.done:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	c, err := s.savedSettings(ctx)
	if err != nil {
		return c, err
	}
	p, _, err := s.findProfile(ctx, c.Profile) // the first one, if the usual one was deleted
	c.Profile = p.ID
	return c, err
}

func (s *Service) savedSettings(ctx context.Context) (Settings, error) {
	c := Settings{Profile: "best4k", Available: "digital"}
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='library'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		c.Folder = usual(s.Usual)
	} else if err != nil {
		return c, err
	} else if err := json.Unmarshal([]byte(v), &c); err != nil {
		return c, err
	}
	if c.Shows == "" {
		c.Shows = usual(s.UsualShows)
	}
	if c.SportsOn && c.Sports == "" {
		c.Sports = usual(s.UsualSports)
	}
	return c, nil
}

// usual makes a default folder, but only when the library itself is mapped, so nothing lands
// inside the container.
func usual(dir string) string {
	if st, err := os.Stat(filepath.Dir(dir)); err == nil && st.IsDir() {
		os.Mkdir(dir, 0o775)
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

func (s *Service) SaveSettings(ctx context.Context, actor string, c Settings) (Settings, error) {
	bad := integrations.FieldErrors{}
	c.Folder, c.Shows, c.Sports = strings.TrimSpace(c.Folder), strings.TrimSpace(c.Shows), strings.TrimSpace(c.Sports)
	folder := func(key string, dir *string) {
		if !filepath.IsAbs(*dir) || strings.ContainsFunc(*dir, func(r rune) bool { return r < 32 }) {
			bad[key] = "Enter a full path, starting with /."
			return
		}
		*dir = filepath.Clean(*dir)
		if key != "folder" && filepath.Dir(*dir) == filepath.Dir(c.Folder) { // right beside the movies
			usual(*dir)
		}
		if msg := s.usable(ctx, *dir); msg != "" {
			bad[key] = msg
		}
	}
	if c.Folder == "" {
		bad["folder"] = "Enter a folder."
	} else {
		folder("folder", &c.Folder)
	}
	if c.Shows != "" { // only needed once there are shows
		folder("shows", &c.Shows)
		if a, b := c.Folder+"/", c.Shows+"/"; bad["shows"] == "" && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)) {
			bad["shows"] = "Movies and shows need separate folders, neither inside the other."
		}
	}
	if c.SportsOn && c.Sports == "" {
		bad["sports"] = "Enter a folder."
	} else if c.SportsOn {
		folder("sports", &c.Sports)
		for _, other := range []string{c.Folder, c.Shows} {
			if a, b := other+"/", c.Sports+"/"; other != "" && bad["sports"] == "" && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)) {
				bad["sports"] = "Sports need a folder of their own, not inside another one."
			}
		}
		if old, err := s.savedSettings(ctx); err != nil {
			return c, err
		} else if old.Sports != "" && old.Sports != c.Sports && bad["sports"] == "" {
			var n int
			if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM sport_files").Scan(&n); err != nil {
				return c, err
			} else if n > 0 {
				bad["sports"] = "Cachearr already keeps events in " + old.Sports + ". Remove those before choosing another folder."
			}
		}
	}
	if _, ok, err := s.findProfile(ctx, c.Profile); err != nil {
		return c, err
	} else if !ok {
		bad["profile"] = "Choose a quality."
	}
	if c.Available != "cinema" && c.Available != "digital" && c.Available != "physical" {
		bad["available"] = "Choose when to start looking."
	}
	if len(bad) > 0 {
		return c, bad
	}
	b, _ := json.Marshal(c)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('library',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b)); err != nil {
		return c, err
	}
	if err := events.Add(ctx, tx, actor, "settings.library_changed", "", c.Folder); err != nil {
		return c, err
	}
	// A new "when to look" choice applies to movies still waiting.
	if _, err := tx.ExecContext(ctx, "UPDATE movies SET next_at=0 WHERE status IN ('waiting','wanted')"); err != nil {
		return c, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE episodes SET next_at=0 WHERE link=''"); err != nil {
		return c, err
	}
	if err := tx.Commit(); err != nil {
		return c, err
	}
	s.hub.Publish(Topic)
	s.hub.Publish(ShowTopic)
	s.hub.Publish(SportTopic)
	s.hub.Publish(integrations.Topic) // every page that depends on these settings, such as the Sports tab
	return c, errors.Join(s.queue.Add(ctx, jobs.Job{Type: jobDue, Key: jobDue}), s.queue.Add(ctx, jobs.Job{Type: jobShowDue, Key: jobShowDue}))
}

// usable checks that links can really be made in the folder.
func (s *Service) usable(ctx context.Context, dir string) string {
	mounts, err := s.conn.Ready(ctx, adapter.Mount)
	if err != nil {
		return "Cachearr couldn't check this folder. Try again."
	}
	for _, m := range mounts {
		x, ok := m.Service.(adapter.Mounter)
		if !ok {
			continue
		}
		root := x.Root()
		if filepath.Base(root) == "__all__" { // Decypharr shows the same files in other folders beside it
			root = filepath.Dir(root)
		}
		if strings.HasPrefix(dir+"/", root+"/") {
			return "Choose a folder outside the debrid mount."
		}
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return "Cachearr can't see this folder. Create it, and make sure the Cachearr container can reach it."
	}
	probe := filepath.Join(dir, ".cachearr-test-"+rand.Text())
	if err := os.Symlink("/nowhere", probe); err != nil {
		return "Cachearr can't create links here. Check the folder's owner and permissions."
	}
	os.Remove(probe)
	return ""
}

// missing returns what's still missing before movies can be found.
func missing(c Settings, got map[adapter.Kind]int, served bool) string {
	switch {
	case c.Folder == "":
		return "Choose a movies folder in Settings."
	case got[adapter.Metadata] == 0:
		return "Add TMDB under Services."
	case got[adapter.Indexer] == 0:
		return "Add an indexer, such as Prowlarr, under Services."
	case got[adapter.Debrid] == 0:
		return "Add a debrid service under Services."
	case got[adapter.Mount] == 0:
		return "Add a mount, such as Decypharr, under Services."
	case !served:
		return "Open your mount under Services and check that it uses your debrid service."
	}
	return ""
}

// Missing says what an admin still has to set up, or "" when everything is ready.
func (s *Service) Missing(ctx context.Context) (string, error) {
	return s.lacking(ctx, "movies")
}

// MissingShows is the same for TV shows.
func (s *Service) MissingShows(ctx context.Context) (string, error) {
	return s.lacking(ctx, "shows")
}

// MissingSports is the same for sports, which need no TMDB.
func (s *Service) MissingSports(ctx context.Context) (string, error) {
	return s.lacking(ctx, "sports")
}

func (s *Service) lacking(ctx context.Context, what string) (string, error) {
	c, err := s.Settings(ctx)
	if err != nil {
		return "", err
	}
	switch what {
	case "shows":
		if c.Folder = c.Shows; c.Shows == "" {
			return "Choose a shows folder in Settings.", nil
		}
	case "sports":
		if c.Folder = c.Sports; c.Sports == "" {
			return "Choose a sports folder in Settings.", nil
		}
	}
	got, served, off := map[adapter.Kind]int{}, false, false
	var mounts tools
	for _, k := range []adapter.Kind{adapter.Metadata, adapter.Indexer, adapter.Mount, adapter.Debrid} {
		list, err := s.conn.Ready(ctx, k)
		if err != nil {
			return "", err
		}
		got[k] = len(list)
		if k == adapter.Debrid {
			mounts.addOwn(list)
			if mounts.own != nil { // it brings its own mount
				got[adapter.Mount]++
				served = true
			}
		}
		for _, r := range list {
			if m, ok := r.Service.(adapter.Mounter); ok {
				mounts.mounts = append(mounts.mounts, m)
			}
			served = served || k == adapter.Debrid && (mounts.mountFor(r.Type) != nil || mounts.usenetFor(&r) != nil)
			off = off || k == adapter.Debrid && mounts.usenetOn(r.Type) != nil
		}
	}
	if what == "sports" {
		got[adapter.Metadata] = 1
	}
	msg := missing(c, got, served)
	if msg != "" && missing(c, got, true) == "" && off {
		msg = "Turn on Usenet downloads for TorBox under Services, or add a mount for torrents."
	}
	return msg, nil
}

func (s *Service) metadata(ctx context.Context) (adapter.MetadataSource, error) {
	list, err := s.conn.Ready(ctx, adapter.Metadata)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		if m, ok := r.Service.(adapter.MetadataSource); ok {
			return m, nil
		}
	}
	return nil, &Stop{"Add TMDB under Services first."}
}

type Movie struct {
	ID       string        `json:"id"`
	Status   string        `json:"status"`
	Note     string        `json:"note"`
	Profile  string        `json:"profile"`
	Misses   int           `json:"misses"`
	Searched int64         `json:"searchedAt"`
	Next     int64         `json:"nextAt"`
	Created  int64         `json:"createdAt"`
	Info     adapter.Movie `json:"info"`

	folder, link string
}

type Copy struct {
	Service  string          `json:"service"`
	Title    string          `json:"title"`
	Hash     string          `json:"hash"`
	Size     int64           `json:"size"`
	Score    int             `json:"score"`
	Points   []release.Point `json:"points"`
	Manual   bool            `json:"manual"`
	LinkedAt int64           `json:"linkedAt"`
	Health   string          `json:"health"` // empty if fine, or suspect, broken or wrong
	Trouble  string          `json:"trouble"`
	ReadAt   int64           `json:"readAt"`            // when it was last read successfully
	Files    int             `json:"files,omitempty"`   // how many there are, if it's more than one
	Seconds  int             `json:"seconds,omitempty"` // how long it runs, if that's known
	Doubt    string          `json:"doubt,omitempty"`   // why someone should check that it's the right episode
	File     string          `json:"file,omitempty"`    // its name, for one to check
	Readings []Reading       `json:"readings,omitempty"`

	target    string
	parts     []piece
	sure      int
	named     string // the order its name follows, if the show was switched to another since
	serviceID string
}

// Reading is an episode that a file could be, going by its name.
type Reading struct {
	From     []string `json:"from"`   // the sites whose numbers say so
	Titled   bool     `json:"titled"` // its title is in the name
	Season   int      `json:"season"`
	Number   int      `json:"number"`
	Title    string   `json:"title"`
	Overview string   `json:"overview"`
}

type Result struct {
	Hash    string          `json:"hash"`
	Title   string          `json:"title"`
	Indexer string          `json:"indexer"`
	Size    int64           `json:"size"`
	Score   int             `json:"score"`
	Points  []release.Point `json:"points"`
	Service string          `json:"service"`
	Reason  string          `json:"reason"`
	Untried string          `json:"untried,omitempty"` // where it might be cached
}

type Details struct {
	*Movie
	Coming  *Coming        `json:"coming"`
	Copy    *Copy          `json:"copy"`
	Backups []*Backup      `json:"backups"`
	Look    *Look          `json:"look"`   // for backups
	Target  int            `json:"target"` // its profile's
	Better  bool           `json:"better"` // so something better is being looked for
	Results []Result       `json:"results"`
	History []events.Event `json:"history"`
}

const columns = "id,CASE WHEN wanted=0 AND link='' AND status IN ('waiting','wanted') THEN 'skipped' ELSE status END,note,profile,misses,searched_at,next_at,created_at,data,folder,link"

func scan(row interface{ Scan(...any) error }) (*Movie, error) {
	m := &Movie{}
	var data string
	err := row.Scan(&m.ID, &m.Status, &m.Note, &m.Profile, &m.Misses, &m.Searched, &m.Next, &m.Created, &data, &m.folder, &m.link)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return m, json.Unmarshal([]byte(data), &m.Info)
}

func (s *Service) list(ctx context.Context, where string, args ...any) ([]*Movie, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+columns+" FROM movies "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Movie{}
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Listed is a movie with what the overview needs for searching, filtering and sorting.
type Listed struct {
	*Movie
	File  *File  `json:"file"`
	Added string `json:"addedBy"`
}

// File sums up the linked release.
type File struct {
	Service    string `json:"service"`
	Resolution int    `json:"resolution"`
	HDR        bool   `json:"hdr"`
	Size       int64  `json:"size"`
	Score      int    `json:"score"`
	Manual     bool   `json:"manual"`
	Broken     bool   `json:"broken"`
	Better     bool   `json:"better"` // it could be better, by its profile
}

func (s *Service) List(ctx context.Context) ([]Listed, error) {
	movies, err := s.list(ctx, "ORDER BY title COLLATE NOCASE, year")
	if err != nil {
		return nil, err
	}
	all, err := profiles(ctx, s.db)
	if err != nil {
		return nil, err
	}
	wants := map[string]release.Profile{}
	for _, m := range movies {
		wants[m.ID] = all[max(find(all, m.Profile), 0)]
	}
	files := map[string]*File{}
	rows, err := s.db.QueryContext(ctx, "SELECT movie_id,service,title,size,score,manual,health IN ('broken','wrong'),health FROM copies WHERE current=1")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, title, health string
		f := &File{}
		if err := rows.Scan(&id, &f.Service, &title, &f.Size, &f.Score, &f.Manual, &f.Broken, &health); err != nil {
			return nil, err
		}
		f.Better = health == "" && !f.Manual && improvable(f.Score, wants[id], s.gain(1))
		i := release.Parse(title)
		f.Resolution, f.HDR = i.Resolution, i.HDR != ""
		files[id] = f
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	who := map[string]string{}
	added, err := s.db.QueryContext(ctx, "SELECT ref,actor FROM events WHERE ref<>'' AND action IN ('movie.added','movie.imported')")
	if err != nil {
		return nil, err
	}
	defer added.Close()
	for added.Next() {
		var id, name string
		if err := added.Scan(&id, &name); err != nil {
			return nil, err
		}
		who[id] = name
	}
	out := make([]Listed, len(movies))
	for n, m := range movies {
		// The overview doesn't show these, and they'd make a big library slow to load.
		m.Info.Overview, m.Info.Tagline, m.Info.Keywords, m.Info.Producers = "", "", nil, nil
		for i := range m.Info.Cast {
			m.Info.Cast[i] = adapter.Person{Name: m.Info.Cast[i].Name}
		}
		out[n] = Listed{m, files[m.ID], who[m.ID]}
	}
	return out, added.Err()
}

func (s *Service) get(ctx context.Context, id string) (*Movie, error) {
	return scan(s.db.QueryRowContext(ctx, "SELECT "+columns+" FROM movies WHERE id=?", id))
}

func (s *Service) current(ctx context.Context, id string) (*Copy, error) {
	c := &Copy{}
	var points string
	err := s.db.QueryRowContext(ctx, "SELECT service,title,hash,size,score,points,manual,linked_at,target,health,trouble,ok_at FROM copies WHERE movie_id=? AND current=1", id).
		Scan(&c.Service, &c.Title, &c.Hash, &c.Size, &c.Score, &points, &c.Manual, &c.LinkedAt, &c.target, &c.Health, &c.Trouble, &c.ReadAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c, json.Unmarshal([]byte(points), &c.Points)
}

func (s *Service) Details(ctx context.Context, id string) (*Details, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &Details{Movie: m, Results: []Result{}, Backups: []*Backup{}, Look: s.looked(id)}
	if m.link == "" {
		all, err := s.awaited(ctx, id)
		if err != nil {
			return nil, err
		}
		d.Coming = all[aMovie]
	}
	if d.Copy, err = s.current(ctx, id); err != nil {
		return nil, err
	}
	p, _, err := s.findProfile(ctx, m.Profile)
	if err != nil {
		return nil, err
	}
	d.Target, d.Better = p.Target, short(d.Copy, p, s.gain(1))
	if d.Copy != nil {
		list, err := s.backups(ctx, "b.title_id=?", id)
		if err != nil {
			return nil, err
		}
		for _, b := range list {
			b.Same = b.hash == d.Copy.Hash
			d.Backups = append(d.Backups, b)
		}
	}
	rows, err := s.db.QueryContext(ctx, "SELECT hash,title,indexer,size,score,points,service,reason,untried FROM results WHERE movie_id=? ORDER BY place", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Result
		var points string
		if err := rows.Scan(&r.Hash, &r.Title, &r.Indexer, &r.Size, &r.Score, &points, &r.Service, &r.Reason, &r.Untried); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(points), &r.Points); err != nil {
			return nil, err
		}
		if d.Copy != nil && r.Hash != "" && r.Hash == d.Copy.Hash && r.Reason == "" { // its backups count by now
			r.Points, r.Score = d.Copy.Points, d.Copy.Score
		}
		d.Results = append(d.Results, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	d.History, err = events.For(ctx, s.db, id, 50)
	return d, err
}

type Found struct {
	adapter.Movie
	ID string `json:"id,omitempty"` // set if it's already in the library
}

func (s *Service) Lookup(ctx context.Context, query string) ([]Found, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 200 {
		return []Found{}, nil
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	list, err := meta.SearchMovies(ctx, query)
	if err != nil {
		return nil, explain(err)
	}
	return s.have(ctx, list)
}

// have notes which movies are already in the library.
func (s *Service) have(ctx context.Context, list []adapter.Movie) ([]Found, error) {
	out := []Found{}
	for _, m := range list {
		f := Found{Movie: m}
		err := s.db.QueryRowContext(ctx, "SELECT id FROM movies WHERE tmdb_id=?", m.TMDB).Scan(&f.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// Title is the little that has to be known about something before it's in the library.
type Title struct {
	ID     string // set if it's already there
	Title  string
	Year   int
	Poster string
	Info   any // everything known about it, an adapter.Movie or adapter.Show
}

// Describe looks a movie or show up by its TMDB number.
func (s *Service) Describe(ctx context.Context, kind string, tmdb int) (*Title, error) {
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	t := &Title{}
	table := "movies"
	if kind == "show" {
		table = "shows"
		x, _, err := meta.Show(ctx, tmdb)
		if err != nil {
			return nil, explain(err)
		}
		if x != nil {
			t.Title, t.Year, t.Poster, t.Info = x.Title, x.Year, x.Poster, x
		}
	} else {
		x, err := meta.Movie(ctx, tmdb)
		if err != nil {
			return nil, explain(err)
		}
		if x != nil {
			t.Title, t.Year, t.Poster, t.Info = x.Title, x.Year, x.Poster, x
		}
	}
	if t.Title == "" {
		return nil, &Stop{"TMDB doesn't have that title any more."}
	}
	err = s.db.QueryRowContext(ctx, "SELECT id FROM "+table+" WHERE tmdb_id=?", tmdb).Scan(&t.ID)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return t, err
}

type Related struct {
	Collection  string  `json:"collection"` // its name, or empty
	Parts       []Found `json:"parts"`
	Recommended []Found `json:"recommended"`
}

type lists struct {
	parts, recommended []adapter.Movie
	shows              []adapter.Show
	at                 time.Time
}

// Related returns the rest of a movie's collection and what TMDB recommends with it. TMDB's
// answers are kept for half a day, while what's in the library is always current.
func (s *Service) Related(ctx context.Context, id string) (*Related, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	l, ok := s.related[m.Info.TMDB]
	s.mu.Unlock()
	if !ok || s.Now().Sub(l.at) > 12*time.Hour {
		meta, err := s.metadata(ctx)
		if err != nil {
			return nil, err
		}
		l = lists{at: s.Now()}
		if l.recommended, err = meta.Recommended(ctx, m.Info.TMDB); err != nil {
			return nil, explain(err)
		}
		if c := m.Info.Collection; c != nil {
			if l.parts, err = meta.Collection(ctx, c.ID); err != nil {
				return nil, explain(err)
			}
			slices.SortStableFunc(l.parts, func(a, b adapter.Movie) int { // release order, undated last
				return strings.Compare(cmp.Or(a.Cinema, "9999"), cmp.Or(b.Cinema, "9999"))
			})
		}
		s.mu.Lock()
		if len(s.related) >= 500 {
			clear(s.related)
		}
		// Details saved by an older version don't name the collection yet, so don't keep those.
		if m.Info.Stage != "" {
			s.related[m.Info.TMDB] = l
		}
		s.mu.Unlock()
	}
	r := &Related{}
	if r.Parts, err = s.have(ctx, l.parts); err != nil {
		return nil, err
	}
	if len(r.Parts) > 1 && m.Info.Collection != nil {
		r.Collection = m.Info.Collection.Name
	} else {
		r.Parts = []Found{}
	}
	r.Recommended, err = s.have(ctx, l.recommended)
	return r, err
}

// explain passes on a service's trouble as something to show the person.
func explain(err error) error {
	var o *remote.Outage
	if errors.As(err, &o) {
		return &passing{&Stop{o.Message}, err}
	}
	return err
}

// passing is a Stop that may be over by itself, with what caused it.
type passing struct {
	stop  *Stop
	cause error
}

func (p *passing) Error() string   { return p.stop.Message }
func (p *passing) Unwrap() []error { return []error{p.stop, p.cause} }

// Imported adds a movie from another app. It's looked for after anything people ask for here.
func (s *Service) Imported(ctx context.Context, actor string, tmdb int, profile string) (*Movie, error) {
	return s.add(ctx, actor, tmdb, profile, "movie.imported", importPriority, true)
}

func (s *Service) Add(ctx context.Context, actor string, tmdb int, profile string) (*Movie, error) {
	return s.add(ctx, actor, tmdb, profile, "movie.added", 5, true)
}

// AddOnly adds a movie without looking for it. A person picks its release, or asks for it later.
func (s *Service) AddOnly(ctx context.Context, actor string, tmdb int, profile string) (*Movie, error) {
	return s.add(ctx, actor, tmdb, profile, "movie.added", 5, false)
}

const notWanted = "Cachearr isn't looking for this one. Pick a release with Interactive search, or tick “Get this movie”."

// WantMovie says whether to look for a movie that has no file.
func (s *Service) WantMovie(ctx context.Context, actor, id string, want bool) (*Movie, error) {
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.link != "" {
		return nil, &Stop{"It has a file already."}
	}
	if m.Status == "working" {
		return nil, &Stop{"A search is running. Try again when it's done."}
	}
	if want == (m.Status != "skipped") {
		return m, nil
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	status, note, next := s.plan(&m.Info, set)
	event := "movie.wanted"
	if !want {
		note, event = notWanted, "movie.unwanted"
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE movies SET wanted=?,status=?,note=?,misses=0,next_at=? WHERE id=?", want, status, note, next, id); err != nil {
		return nil, err
	}
	if err := events.AddFor(ctx, s.db, id, actor, event, m.Info.Title, ""); err != nil {
		return nil, err
	}
	s.hub.Publish(Topic)
	if want && status == "wanted" {
		if err := s.enqueue(ctx, request{ID: id}, 10); err != nil {
			return nil, err
		}
	}
	return s.get(ctx, id)
}

func (s *Service) add(ctx context.Context, actor string, tmdb int, profile, event string, priority int, want bool) (*Movie, error) {
	if _, ok, err := s.findProfile(ctx, profile); err != nil {
		return nil, err
	} else if !ok {
		return nil, integrations.FieldErrors{"profile": "Choose a quality."}
	}
	meta, err := s.metadata(ctx)
	if err != nil {
		return nil, err
	}
	info, err := meta.Movie(ctx, tmdb)
	if err != nil {
		return nil, explain(err)
	}
	if info == nil || info.Title == "" {
		return nil, &Stop{"TMDB doesn't have that movie any more."}
	}
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	id := rand.Text()
	data, _ := json.Marshal(info)
	status, note, next := s.plan(info, set)
	if !want {
		note = notWanted
	}
	now := s.Now().Unix()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := tx.ExecContext(ctx, "INSERT INTO movies(id,tmdb_id,title,year,data,profile,status,note,next_at,refreshed_at,created_at,wanted) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING",
		id, info.TMDB, info.Title, info.Year, string(data), profile, status, note, next, now, now, want)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return nil, &Stop{info.Title + " is already in your library."}
	}
	if err := events.AddFor(ctx, tx, id, actor, event, info.Title, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.hub.Publish(Topic)
	if want && status == "wanted" {
		if err := s.enqueue(ctx, request{ID: id}, priority); err != nil {
			return nil, err
		}
	}
	return s.get(ctx, id)
}

const day = "2006-01-02"

// ready returns the first day worth searching, or "" if no date is known.
func ready(m *adapter.Movie, available string) string {
	home := m.Digital
	if home == "" || m.Physical != "" && m.Physical < home {
		home = m.Physical
	}
	switch {
	case available == "cinema" && m.Cinema != "" && (home == "" || m.Cinema < home):
		return m.Cinema
	case available == "physical" && m.Physical != "":
		return m.Physical
	case home != "":
		return home
	}
	// No home release listed. After a few months one has almost certainly happened.
	if t, err := time.Parse(day, m.Cinema); err == nil {
		return t.AddDate(0, 4, 0).Format(day)
	}
	return ""
}

func (s *Service) plan(m *adapter.Movie, set Settings) (status, note string, next int64) {
	on := ready(m, set.Available)
	t, err := time.Parse(day, on)
	switch {
	case err != nil:
		return "waiting", "No release date is known yet. Cachearr will keep checking.", s.Now().Add(24 * time.Hour).Unix()
	case t.After(s.Now()):
		return "waiting", "Not released yet. Cachearr will start looking on " + t.Format("January 2, 2006") + ".", t.Unix()
	}
	return "wanted", "Waiting to search.", s.Now().Unix()
}

func (s *Service) SetProfile(ctx context.Context, actor, id, profile string) (*Movie, error) {
	p, ok, err := s.findProfile(ctx, profile)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, integrations.FieldErrors{"profile": "Choose a quality."}
	}
	m, err := s.get(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.Profile != profile {
		if _, err := s.db.ExecContext(ctx, "UPDATE movies SET profile=? WHERE id=?", profile, id); err != nil {
			return nil, err
		}
		if err := events.AddFor(ctx, s.db, id, actor, "movie.profile_changed", m.Info.Title, p.Name); err != nil {
			return nil, err
		}
		s.hub.Publish(Topic)
		if m.Status != "waiting" && m.Status != "skipped" { // see whether the new choice changes the pick
			if err := s.enqueue(ctx, request{ID: id, Manual: true}, 10); err != nil {
				return nil, err
			}
		}
	}
	return s.get(ctx, id)
}

type request struct {
	ID      string
	Hash    string // a release the person picked, or empty to choose the best
	Anyway  bool   // to switch to it even while the current file is being played
	Actor   string
	Manual  bool   // asked for by a person, so release dates don't hold it back
	Repair  bool   // to replace a broken file
	Upgrade bool   // nobody asked, so a file that works stays unless something clearly better is found
	Fix     string // what a person said is wrong: check (it won't play) or wrong
}

func (s *Service) enqueue(ctx context.Context, r request, priority int) error {
	key := jobSearch + ":" + r.ID + ":" + r.Hash
	if r.Manual { // never merged into a waiting automatic search, which may decide not to run
		key += ":manual"
	}
	if r.Anyway {
		key += ":anyway"
	}
	if r.Repair || r.Fix != "" {
		key += ":repair" + r.Fix
	}
	return s.queue.Add(ctx, jobs.Job{Type: jobSearch, Payload: r, Key: key, Priority: priority, MaxAttempts: 2})
}

// Search looks again now, and then for missing backups. With a hash, it switches to that release from the latest results,
// and anyway means even if the current file is being played.
func (s *Service) Search(ctx context.Context, actor, id, hash string, anyway bool) error {
	m, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if hash != "" {
		var reason string
		err := s.db.QueryRowContext(ctx, "SELECT reason FROM results WHERE movie_id=? AND hash=? AND (service<>'' OR untried<>'')", id, hash).Scan(&reason)
		if errors.Is(err, sql.ErrNoRows) {
			return &Stop{"That release isn't in the latest results. Search again first."}
		}
		if err != nil {
			return err
		}
		if c, err := s.current(ctx, id); err != nil {
			return err
		} else if !anyway && c != nil && !c.bad() && s.holdMovie(ctx, m, request{}) {
			return errPlaying
		}
	}
	if m.Status == "skipped" && hash == "" { // looking for it is wanting it
		if _, err := s.db.ExecContext(ctx, "UPDATE movies SET wanted=1 WHERE id=?", id); err != nil {
			return err
		}
	}
	// Shown at once, so the page reacts even if other searches are ahead in line.
	s.note(ctx, id, "Starting the search.")
	if err := s.enqueue(ctx, request{ID: id, Hash: hash, Anyway: anyway, Actor: actor, Manual: true}, 20); err != nil {
		s.db.ExecContext(context.WithoutCancel(ctx), "UPDATE movies SET status=?, note=? WHERE id=?", m.Status, m.Note, id)
		s.hub.Publish(Topic)
		return err
	}
	return nil
}

// Remove takes a movie out of the library, deleting only the link and files Cachearr made.
// Nothing is removed from any debrid account.
func (s *Service) Remove(ctx context.Context, actor, id string) error {
	ctx, release, err := s.claim(ctx, id, true)
	if err != nil {
		return err
	}
	defer release()
	m, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if m.link != "" {
		if err := files.Unlink(m.link); err != nil {
			s.log.Error("could not remove a link", "path", m.link, "error", err)
			return &Stop{"Cachearr couldn't remove this movie's link. Check that its folder can still be reached."}
		}
	}
	s.dropSubtitles(ctx, m.link)
	if m.folder != "" {
		for _, n := range extras {
			os.Remove(filepath.Join(m.folder, n))
		}
		os.Remove(m.folder) // only succeeds if it's empty
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM coming WHERE title_id=?", id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM movies WHERE id=?", id); err != nil {
		return err
	}
	if err := events.AddFor(ctx, tx, id, actor, "movie.removed", m.Info.Title, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(Topic)
	if m.link != "" {
		s.tell(ctx, id, m.folder)
	}
	return nil
}

// due queues movies whose next search has come.
func (s *Service) due(ctx context.Context) error {
	now := s.Now().Unix()
	list, err := s.list(ctx, "WHERE wanted=1 AND status IN ('waiting','wanted') AND next_at<=? ORDER BY next_at LIMIT 20", now)
	if err != nil {
		return err
	}
	for _, m := range list {
		if err := s.enqueue(ctx, request{ID: m.ID}, 0); err != nil {
			return err
		}
	}
	jobs.Say(ctx, searching(len(list), "movie"))
	// Put right anything a crash left marked as being worked on.
	s.mu.Lock()
	defer s.mu.Unlock()
	stuck, err := s.list(ctx, "WHERE status='working'")
	if err != nil {
		return err
	}
	for _, m := range stuck {
		if s.busy[m.ID] == nil {
			if _, err := s.db.ExecContext(ctx, "UPDATE movies SET status=CASE WHEN link<>'' THEN 'available' ELSE 'wanted' END, note='', next_at=? WHERE id=? AND status='working'", now, m.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
