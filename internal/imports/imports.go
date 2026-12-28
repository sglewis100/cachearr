// Package imports adds titles chosen from Sonarr and Radarr to the library, slowly enough for the
// server and the debrid services. Only the choice of titles is taken over, never files.
package imports

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/library"
	"cachearr/internal/live"
	"cachearr/internal/remote"
)

const (
	Topic    = "imports"
	usual    = 30               // titles an hour
	patience = 30 * time.Minute // for one title's first search, before the next gets its turn
	tries    = 5
)

type Service struct {
	db   *sql.DB
	conn *integrations.Service
	lib  *library.Service
	hub  *live.Hub
	log  *slog.Logger
	Now  func() time.Time

	mu     sync.Mutex
	titles map[string][]adapter.Managed // by source, as last listed
	round  sync.Mutex
	wake   chan struct{}
}

func New(db *sql.DB, conn *integrations.Service, lib *library.Service, hub *live.Hub, log *slog.Logger) *Service {
	return &Service{db: db, conn: conn, lib: lib, hub: hub, log: log, Now: time.Now, titles: map[string][]adapter.Managed{}, wake: make(chan struct{}, 1)}
}

type Settings struct {
	Paused  bool `json:"paused"`
	PerHour int  `json:"perHour"` // or 0 for no limit
}

func (s *Service) settings(ctx context.Context) (Settings, error) {
	x := Settings{PerHour: usual}
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='imports'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return x, nil
	}
	if err != nil {
		return x, err
	}
	return x, json.Unmarshal([]byte(v), &x)
}

func (s *Service) SaveSettings(ctx context.Context, x Settings) error {
	if x.PerHour < 0 || x.PerHour > 1000 {
		return integrations.FieldErrors{"perHour": "Choose how fast to import."}
	}
	b, _ := json.Marshal(x)
	_, err := s.db.ExecContext(ctx, "INSERT INTO settings VALUES('imports',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b))
	s.nudge()
	return err
}

func (s *Service) nudge() {
	s.hub.Publish(Topic)
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

type Source struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Shows bool   `json:"shows"`
}

type Item struct {
	ID        int64  `json:"id"`
	SourceID  string `json:"sourceId"`
	Source    string `json:"source"`
	OutsideID int    `json:"outsideId"`
	Show      bool   `json:"show"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	Status    string `json:"status"`
	Note      string `json:"note"`
	TitleID   string `json:"titleId"`
	EndedAt   int64  `json:"endedAt"`

	tmdb, tvdb        int
	profile, get      string
	monitored, follow bool
	actor             string
	tries             int
	started           int64
}

type State struct {
	Settings
	Sources []Source `json:"sources"`
	Items   []Item   `json:"items"`
	Held    string   `json:"held"`   // why nothing moves, if something has to be put right first
	NextAt  int64    `json:"nextAt"` // when the hourly limit lets the next title go
}

func (s *Service) State(ctx context.Context) (*State, error) {
	x := &State{Sources: []Source{}}
	var err error
	if x.Settings, err = s.settings(ctx); err != nil {
		return nil, err
	}
	ready, err := s.conn.Ready(ctx, adapter.Manager)
	if err != nil {
		return nil, err
	}
	for _, r := range ready {
		if l, ok := r.Service.(adapter.Library); ok {
			x.Sources = append(x.Sources, Source{r.ID, r.Name, r.Type, l.Shows()})
		}
	}
	if x.Items, err = s.items(ctx, "ORDER BY id"); err != nil {
		return nil, err
	}
	if n := slices.IndexFunc(x.Items, func(i Item) bool { return i.Status == "waiting" }); n >= 0 && !x.Paused {
		if x.Held, err = s.held(ctx, x.Items[n].Show); err != nil {
			return nil, err
		}
		x.NextAt, err = s.full(ctx, x.PerHour)
	}
	return x, err
}

// held says what the library still needs before anything can be found.
func (s *Service) held(ctx context.Context, show bool) (string, error) {
	if show {
		return s.lib.MissingShows(ctx)
	}
	return s.lib.Missing(ctx)
}

// full returns when the next title may go if the hour's share is used up, or 0.
func (s *Service) full(ctx context.Context, perHour int) (int64, error) {
	if perHour == 0 {
		return 0, nil
	}
	var at int64
	err := s.db.QueryRowContext(ctx, "SELECT started_at FROM imports WHERE started_at>? AND status IN ('working','done') ORDER BY started_at DESC LIMIT 1 OFFSET ?", s.Now().Add(-time.Hour).Unix(), perHour-1).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return at + 3600, err
}

func (s *Service) items(ctx context.Context, where string, args ...any) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,source_id,source,outside_id,show,title,year,status,note,title_id,ended_at,tmdb_id,tvdb_id,profile,get,monitored,follow,actor,tries,started_at FROM imports "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var i Item
		if err := rows.Scan(&i.ID, &i.SourceID, &i.Source, &i.OutsideID, &i.Show, &i.Title, &i.Year, &i.Status, &i.Note, &i.TitleID, &i.EndedAt, &i.tmdb, &i.tvdb, &i.profile, &i.get, &i.monitored, &i.follow, &i.actor, &i.tries, &i.started); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Service) source(ctx context.Context, id string) (*integrations.Ready, adapter.Library, error) {
	ready, err := s.conn.Ready(ctx, adapter.Manager)
	if err != nil {
		return nil, nil, err
	}
	for n := range ready {
		if l, ok := ready[n].Service.(adapter.Library); ok && ready[n].ID == id {
			return &ready[n], l, nil
		}
	}
	return nil, nil, &library.Stop{Message: "That service was removed or turned off. Check it under Services."}
}

// Title is one that can be imported, or the reason it can't.
type Title struct {
	adapter.Managed
	InLibrary string `json:"inLibrary"` // its ID here
	Unknown   bool   `json:"unknown"`   // it has no number to find it by
}

// Titles lists what another app looks after, as it is now.
func (s *Service) Titles(ctx context.Context, source string) ([]Title, error) {
	_, l, err := s.source(ctx, source)
	if err != nil {
		return nil, err
	}
	list, err := l.Titles(ctx)
	if err != nil {
		var o *remote.Outage
		if errors.As(err, &o) {
			return nil, &library.Stop{Message: o.Message}
		}
		return nil, err
	}
	s.mu.Lock()
	s.titles[source] = list
	s.mu.Unlock()
	return s.mark(ctx, l.Shows(), list)
}

func (s *Service) mark(ctx context.Context, shows bool, list []adapter.Managed) ([]Title, error) {
	tmdb, tvdb, err := s.lib.Numbers(ctx, shows)
	if err != nil {
		return nil, err
	}
	out := make([]Title, 0, len(list))
	for _, m := range list {
		t := Title{Managed: m, InLibrary: tmdb[m.TMDB], Unknown: m.TMDB == 0 && (!shows || m.TVDB == 0)}
		if t.InLibrary == "" && shows {
			t.InLibrary = tvdb[m.TVDB]
		}
		out = append(out, t)
	}
	return out, nil
}

type Choice struct {
	Source  string `json:"source"`
	IDs     []int  `json:"ids"`
	Profile string `json:"profile"`
	Get     string `json:"get"` // for shows: same, all, new, first or latest
}

// Add puts titles in the queue. It returns how many were added: not those in the library or the queue.
func (s *Service) Add(ctx context.Context, actor string, c Choice) (int, error) {
	r, l, err := s.source(ctx, c.Source)
	if err != nil {
		return 0, err
	}
	bad := integrations.FieldErrors{}
	if ok, err := s.lib.HasProfile(ctx, c.Profile); err != nil {
		return 0, err
	} else if !ok {
		bad["profile"] = "Choose a quality."
	}
	if l.Shows() && c.Get != "same" && !library.Gettable(c.Get) {
		bad["get"] = "Choose which episodes to get."
	}
	if len(bad) > 0 {
		return 0, bad
	}
	s.mu.Lock()
	listed := s.titles[c.Source]
	s.mu.Unlock()
	if listed == nil { // restarted since it was listed
		if listed, err = l.Titles(ctx); err != nil {
			return 0, &library.Stop{Message: "Couldn't read the list from " + r.Name + ". Try again."}
		}
	}
	list, err := s.mark(ctx, l.Shows(), listed)
	if err != nil {
		return 0, err
	}
	wanted := map[int]bool{}
	for _, id := range c.IDs {
		wanted[id] = true
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	count := 0
	for _, t := range list {
		if !wanted[t.ID] || t.InLibrary != "" || t.Unknown {
			continue
		}
		// The old row goes first, so a title chosen again joins the end of the queue.
		if _, err := tx.ExecContext(ctx, "DELETE FROM imports WHERE source_id=? AND outside_id=? AND status NOT IN ('waiting','working')", c.Source, t.ID); err != nil {
			return 0, err
		}
		x, err := tx.ExecContext(ctx, `INSERT INTO imports(source_id,source,outside_id,show,tmdb_id,tvdb_id,title,year,profile,get,monitored,follow,actor,created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, c.Source, r.Name, t.ID, l.Shows(), t.TMDB, t.TVDB, t.Title, t.Year, c.Profile, c.Get, t.Monitored, t.Follow, actor, s.Now().Unix())
		if err != nil {
			return 0, err
		}
		n, _ := x.RowsAffected()
		count += int(n)
	}
	if count == 0 {
		return 0, &library.Stop{Message: "Everything you chose is already in Cachearr or waiting to be imported."}
	}
	if err := events.Add(ctx, tx, actor, "import.started", r.Name, counted(count, l.Shows())); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	s.nudge()
	return count, nil
}

func counted(n int, shows bool) string {
	what := "movie"
	if shows {
		what = "show"
	}
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// Remove takes titles out of the queue. What's already in the library stays there.
func (s *Service) Remove(ctx context.Context, ids []int64) error {
	b, _ := json.Marshal(append([]int64{}, ids...))
	_, err := s.db.ExecContext(ctx, "DELETE FROM imports WHERE status<>'working' AND id IN (SELECT value FROM json_each(?))", string(b))
	s.nudge()
	return err
}

// Retry puts titles that failed back in the queue.
func (s *Service) Retry(ctx context.Context, ids []int64) error {
	b, _ := json.Marshal(append([]int64{}, ids...))
	_, err := s.db.ExecContext(ctx, "UPDATE imports SET status='waiting',note='',tries=0,next_at=0,ended_at=0 WHERE status='failed' AND id IN (SELECT value FROM json_each(?))", string(b))
	s.nudge()
	return err
}

// Run works through the queue until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		if err := s.Round(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("could not import", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// Round ends what's finished and starts the next title, one at a time.
func (s *Service) Round(ctx context.Context) error {
	s.round.Lock()
	defer s.round.Unlock()
	now := s.Now()
	active, err := s.items(ctx, "WHERE status='working'")
	if err != nil {
		return err
	}
	for _, i := range active {
		if i.TitleID == "" { // stopped halfway
			if err := s.set(ctx, i.ID, "waiting", "", 0); err != nil {
				return err
			}
			continue
		}
		over, files, err := s.lib.Settled(ctx, i.TitleID)
		if err != nil {
			return err
		}
		if !over && now.Sub(time.Unix(i.started, 0)) < patience {
			return nil
		}
		note := "Nothing to watch yet."
		switch {
		case files > 0 && i.Show:
			note = fmt.Sprintf("%d episodes are ready to watch.", files)
			if files == 1 {
				note = "1 episode is ready to watch."
			}
		case files > 0:
			note = "Ready to watch."
		}
		if err := s.end(ctx, i.ID, "done", note); err != nil {
			return err
		}
	}
	set, err := s.settings(ctx)
	if err != nil || set.Paused {
		return err
	}
	for { // titles that are skipped cost nothing, so the next follows at once
		next, err := s.items(ctx, "WHERE status='waiting' AND next_at<=? ORDER BY next_at>0,id LIMIT 1", now.Unix())
		if err != nil || len(next) == 0 {
			return err
		}
		if held, err := s.held(ctx, next[0].Show); err != nil || held != "" {
			return err
		}
		if at, err := s.full(ctx, set.PerHour); err != nil || at > now.Unix() {
			return err
		}
		if started, err := s.start(ctx, next[0]); err != nil || started {
			return err
		}
	}
}

func (s *Service) set(ctx context.Context, id int64, status, note string, next int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE imports SET status=?,note=?,next_at=? WHERE id=?", status, note, next, id)
	s.hub.Publish(Topic)
	return err
}

// end closes one title's import, and tells about the whole when it was the last.
func (s *Service) end(ctx context.Context, id int64, status, note string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE imports SET status=?,note=?,ended_at=? WHERE id=?", status, note, s.Now().Unix(), id); err != nil {
		return err
	}
	var left, done, skipped, failed int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(status IN ('waiting','working')),0),COALESCE(SUM(told=0 AND status='done'),0),COALESCE(SUM(told=0 AND status='skipped'),0),COALESCE(SUM(told=0 AND status='failed'),0) FROM imports`).Scan(&left, &done, &skipped, &failed); err != nil {
		return err
	}
	if left == 0 {
		text := []string{fmt.Sprintf("%d added", done)}
		if skipped > 0 {
			text = append(text, fmt.Sprintf("%d already in Cachearr", skipped))
		}
		if failed > 0 {
			text = append(text, fmt.Sprintf("%d couldn't be imported", failed))
		}
		if err := events.Add(ctx, tx, events.System, "import.finished", "", strings.Join(text, ", ")+"."); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE imports SET told=1"); err != nil {
			return err
		}
	}
	err = tx.Commit()
	s.hub.Publish(Topic)
	return err
}

// start adds one title to the library. It reports whether that began a search to wait for.
func (s *Service) start(ctx context.Context, i Item) (bool, error) {
	if _, err := s.db.ExecContext(ctx, "UPDATE imports SET status='working',note='',tries=tries+1,started_at=? WHERE id=?", s.Now().Unix(), i.ID); err != nil {
		return false, err
	}
	s.hub.Publish(Topic)
	id, err := s.bring(ctx, i)
	if ctx.Err() != nil {
		return false, ctx.Err() // the next start picks it up again
	}
	var stop *library.Stop
	var out *remote.Outage
	var bad integrations.FieldErrors
	switch {
	case err == nil:
		_, err := s.db.ExecContext(ctx, "UPDATE imports SET title_id=? WHERE id=?", id, i.ID)
		s.hub.Publish(Topic)
		return true, err
	case errors.Is(err, errHave):
		_, err := s.db.ExecContext(ctx, "UPDATE imports SET title_id=? WHERE id=?", id, i.ID)
		return false, errors.Join(err, s.end(ctx, i.ID, "skipped", "It's already in Cachearr."))
	case errors.As(err, &bad):
		return false, s.end(ctx, i.ID, "failed", "Its quality profile was deleted. Choose the title again.")
	case errors.As(err, &out) && i.tries+1 < tries:
		return true, s.set(ctx, i.ID, "waiting", out.Message+" Cachearr will try again.", s.Now().Add(5*time.Minute).Unix())
	case errors.As(err, &out):
		return false, s.end(ctx, i.ID, "failed", out.Message)
	case errors.As(err, &stop):
		return false, s.end(ctx, i.ID, "failed", stop.Message)
	}
	s.log.Error("could not import a title", "title", i.Title, "error", err)
	return false, s.end(ctx, i.ID, "failed", "Something went wrong. See Cachearr's log for details.")
}

var errHave = errors.New("already in the library")

func (s *Service) bring(ctx context.Context, i Item) (string, error) {
	tmdb, tvdb, err := s.lib.Numbers(ctx, i.Show)
	if err != nil {
		return "", err
	}
	if id := tmdb[i.tmdb]; id != "" {
		return id, errHave
	}
	if !i.Show {
		m, err := s.lib.Imported(ctx, i.actor, i.tmdb, i.profile)
		if err != nil {
			return "", err
		}
		return m.ID, nil
	}
	if id := tvdb[i.tvdb]; id != "" {
		return id, errHave
	}
	n := library.NewShow{TMDB: i.tmdb, Profile: i.profile, Get: i.get, Imported: true}
	if n.TMDB == 0 {
		if n.TMDB, err = s.lib.FindShow(ctx, i.tvdb); err != nil {
			return "", err
		}
		if n.TMDB == 0 {
			return "", &library.Stop{Message: "TMDB doesn't list this show under its TheTVDB number. Add it by searching for it under TV Shows."}
		}
		if id := tmdb[n.TMDB]; id != "" {
			return id, errHave
		}
	}
	if i.get == "same" {
		_, l, err := s.source(ctx, i.SourceID)
		if err != nil {
			return "", err
		}
		list, err := l.Episodes(ctx, i.OutsideID)
		if err != nil {
			return "", err
		}
		n.Get, n.Follow, n.Want = "", i.follow, same(list, i.monitored, i.follow)
	}
	x, err := s.lib.AddShow(ctx, i.actor, n)
	if err != nil {
		return "", err
	}
	return x.ID, nil
}

// same wants the episodes that another app monitors or has. It numbers episodes as TheTVDB does and
// Cachearr as TMDB does, so an air date that's the only one of its day counts for more than the number.
func same(list []adapter.ManagedEpisode, monitored, follow bool) func(season, number int, aired string) bool {
	type key struct{ season, number int }
	days, numbers, seasons := map[string][]bool{}, map[key]bool{}, map[int]bool{}
	for _, e := range list {
		on := monitored && e.Monitored || e.HasFile
		if e.Season > 0 && e.Aired != "" {
			days[e.Aired] = append(days[e.Aired], on)
		}
		numbers[key{e.Season, e.Number}] = on
		seasons[e.Season] = seasons[e.Season] || monitored && e.Monitored
	}
	return func(season, number int, aired string) bool {
		if d := days[aired]; season > 0 && len(d) > 0 && !slices.Contains(d, !d[0]) {
			return d[0]
		}
		if on, ok := numbers[key{season, number}]; ok {
			return on
		}
		if on, ok := seasons[season]; ok {
			return on
		}
		return season > 0 && follow
	}
}
