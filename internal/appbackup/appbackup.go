// Package appbackup makes encrypted copies of Cachearr's own data, on a schedule, and restores them.
package appbackup

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"cachearr/internal/adapter"
	"cachearr/internal/db"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/library"
	"cachearr/internal/live"
	"cachearr/internal/remote"
	"cachearr/internal/secret"
)

const (
	Topic     = "appbackup"
	owner     = "app_backup"
	setKey    = "app_backup"
	stateKey  = "app_backup.state"
	retries   = 3
	retryWait = time.Hour
)

type Service struct {
	db      *sql.DB
	box     *secret.Box
	conn    *integrations.Service
	hub     *live.Hub
	log     *slog.Logger
	data    string // Cachearr's data folder
	version string

	Now     func() time.Time
	Restart func() // starts Cachearr again, which puts a restored backup in place

	making    sync.Mutex // held while a backup is made
	restoring sync.Mutex
	saving    sync.Mutex // held while settings or state are changed
	mu        sync.Mutex
	doing     string
}

func New(d *sql.DB, box *secret.Box, conn *integrations.Service, hub *live.Hub, log *slog.Logger, data, version string) *Service {
	return &Service{db: d, box: box, conn: conn, hub: hub, log: log, data: data, version: version, Now: time.Now, Restart: func() {}}
}

// HasSecrets reports whether the database holds a backup key that needs secret.key.
func HasSecrets(ctx context.Context, d *sql.DB) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, "SELECT count(*) FROM settings WHERE key=? AND json_extract(value,'$.key') IS NOT NULL", setKey).Scan(&n)
	return n > 0, err
}

type Settings struct {
	When string `json:"when"` // off, daily or weekly
	Day  int    `json:"day"`  // of the week, Sunday is 0
	Time string `json:"time"` // 24-hour, where the server is
	Keep int    `json:"keep"`
}

var unset = Settings{When: "off", Time: "03:00", Keep: 7}

type saved struct {
	*Settings                     // up to 0.5.6 there was one schedule for every place; see Settle
	Plans     map[string]Settings `json:"plans,omitempty"` // by place
	ID        string              `json:"id"`              // so several Cachearrs can share a place
	Lock      *lock               `json:"lock,omitempty"`
	Key       []byte              `json:"key,omitempty"` // what the password turns into, sealed
}

// Result is how the latest backup to one place went.
type Result struct {
	At    int64  `json:"at"`   // of the latest that worked
	Size  int64  `json:"size"` // of that one
	Error string `json:"error"`
	Tried int64  `json:"tried"`
}

// progress is where one place's schedule is.
type progress struct {
	Result
	Slot  int64 `json:"slot"`  // the scheduled time dealt with last
	Again int64 `json:"again"` // when to try once more, 0 when there's no need
	Tries int   `json:"tries"`
}

type state struct {
	Slot    int64                `json:"slot,omitempty"` // for every place, up to 0.5.6
	Results map[string]*progress `json:"results"`
}

func (st *state) of(id string) *progress {
	if st.Results[id] == nil {
		st.Results[id] = &progress{}
	}
	return st.Results[id]
}

func (x *saved) plan(id string) Settings {
	if p, ok := x.Plans[id]; ok {
		return p
	}
	return unset
}

func (s *Service) read(ctx context.Context, key string, out any) error {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(v), out)
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func keep(ctx context.Context, x execer, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = x.ExecContext(ctx, "INSERT INTO settings VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(b))
	return err
}

func (s *Service) load(ctx context.Context) (*saved, *state, error) {
	x, st := &saved{}, &state{}
	if err := errors.Join(s.read(ctx, setKey, x), s.read(ctx, stateKey, st)); err != nil {
		return nil, nil, err
	}
	if st.Results == nil {
		st.Results = map[string]*progress{}
	}
	if x.Plans == nil {
		x.Plans = map[string]Settings{}
	}
	return x, st, nil
}

// Settle gives each place the one schedule that all of them had up to 0.5.6. It runs at every
// start, because a restored backup can be that old.
func (s *Service) Settle(ctx context.Context) error {
	x, st, err := s.load(ctx)
	if err != nil || x.Settings == nil {
		return err
	}
	places, err := s.conn.List(ctx) // the ones that are switched off as well
	if err != nil {
		return err
	}
	for _, p := range places {
		if _, ok := x.Plans[p.ID]; !ok && p.Kind == adapter.Storage {
			x.Plans[p.ID] = *x.Settings
			st.of(p.ID).Slot = st.Slot
		}
	}
	x.Settings, st.Slot = nil, 0
	return s.commit(ctx, x, st, nil)
}

// commit keeps the settings and the state together, with an event if there's one to tell.
func (s *Service) commit(ctx context.Context, x *saved, st *state, tell func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := errors.Join(keep(ctx, tx, setKey, x), keep(ctx, tx, stateKey, st)); err != nil {
		return err
	}
	if tell != nil {
		if err := tell(tx); err != nil {
			return err
		}
	}
	defer s.hub.Publish(Topic)
	return tx.Commit()
}

// Password sets the password that every backup from now on is made with.
func (s *Service) Password(ctx context.Context, actor, password string) error {
	if utf8.RuneCountInString(password) < 10 {
		return integrations.FieldErrors{"password": "Use at least 10 characters."}
	}
	if len(password) > 256 {
		return integrations.FieldErrors{"password": "Use at most 256 characters."}
	}
	l := newLock(password)
	s.saving.Lock()
	defer s.saving.Unlock()
	x, st, err := s.load(ctx)
	if err != nil {
		return err
	}
	if x.ID == "" {
		x.ID = strings.ToLower(rand.Text()[:6])
	}
	x.Lock, x.Key = l, s.box.Seal(l.key, owner)
	return s.commit(ctx, x, st, func(tx *sql.Tx) error {
		return events.Add(ctx, tx, actor, "app_backup.settings_changed", "", "The password.")
	})
}

// Plan sets when one place gets a backup, and how many it keeps.
func (s *Service) Plan(ctx context.Context, actor, id string, in Settings) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	x, st, err := s.load(ctx)
	if err != nil {
		return err
	}
	places, err := s.conn.Filled(ctx, adapter.Storage)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(places, func(p integrations.Filled) bool { return p.ID == id })
	if n < 0 {
		return library.ErrNotFound
	}
	bad := integrations.FieldErrors{}
	if in.When != "off" && in.When != "daily" && in.When != "weekly" {
		bad["when"] = "Choose when to make backups."
	} else if in.When != "off" {
		if x.Lock == nil {
			bad["when"] = "Choose a backup password first."
		}
		// Two schedules in one folder would delete each other's backups.
		for _, p := range places {
			if p.ID != id && x.plan(p.ID).When != "off" && where(p) == where(places[n]) {
				bad["when"] = fmt.Sprintf("%s keeps its backups in the same folder. Give one of them another folder in Services, so that neither removes the other's.", p.Name)
			}
		}
	}
	if _, err := time.Parse("15:04", in.Time); err != nil {
		bad["time"] = "Enter a time, such as 03:00."
	}
	if in.Day < 0 || in.Day > 6 {
		bad["day"] = "Choose a day."
	}
	if in.Keep < 1 || in.Keep > 365 {
		bad["keep"] = "Keep between 1 and 365 backups."
	}
	if len(bad) > 0 {
		return bad
	}
	if old := x.plan(id); old.When != in.When || old.Day != in.Day || old.Time != in.Time { // the next scheduled time counts, not one that has passed
		y := st.of(id)
		y.Slot, y.Again, y.Tries = s.Now().Unix(), 0, 0
	}
	x.Plans[id] = in
	return s.commit(ctx, x, st, func(tx *sql.Tx) error {
		return events.Add(ctx, tx, actor, "app_backup.settings_changed", places[n].Name, "The schedule.")
	})
}

func where(p integrations.Filled) string {
	v := func(k string) string { return strings.Trim(p.Values[k], "/ ") }
	return strings.Join([]string{p.Type, v("url"), v("bucket"), v("folder")}, "\n")
}

// slot is the latest scheduled time up to now.
func (x Settings) slot(now time.Time) time.Time {
	at, err := time.Parse("15:04", x.Time)
	if x.When == "off" || err != nil {
		return time.Time{}
	}
	for n := 0; ; n++ {
		t := time.Date(now.Year(), now.Month(), now.Day()-n, at.Hour(), at.Minute(), 0, 0, now.Location())
		if !t.After(now) && (x.When == "daily" || int(t.Weekday()) == x.Day) {
			return t
		}
	}
}

func (x Settings) next(now time.Time) int64 {
	at, err := time.Parse("15:04", x.Time)
	if x.When == "off" || err != nil {
		return 0
	}
	for n := 0; ; n++ {
		t := time.Date(now.Year(), now.Month(), now.Day()+n, at.Hour(), at.Minute(), 0, 0, now.Location())
		if t.After(now) && (x.When == "daily" || int(t.Weekday()) == x.Day) {
			return t.Unix()
		}
	}
}

type Place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Next int64  `json:"next"`
	Settings
	Result
}

type State struct {
	Password bool    `json:"password"` // whether there is one
	Zone     string  `json:"zone"`
	Doing    string  `json:"doing"`
	Places   []Place `json:"places"`
}

func (s *Service) zone() string {
	now := s.Now()
	name, _ := now.Zone()
	if l := now.Location().String(); l != "Local" {
		return l
	}
	return name
}

func (s *Service) State(ctx context.Context) (*State, error) {
	x, st, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	places, err := s.conn.Ready(ctx, adapter.Storage)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	out := &State{Password: x.Lock != nil, Zone: s.zone(), Doing: s.doing, Places: []Place{}}
	s.mu.Unlock()
	for _, p := range places {
		y := Place{ID: p.ID, Name: p.Name, Type: p.Type, Settings: x.plan(p.ID)}
		if out.Password {
			y.Next = y.Settings.next(s.Now())
		}
		if r := st.Results[p.ID]; r != nil {
			y.Result = r.Result
		}
		out.Places = append(out.Places, y)
	}
	return out, nil
}

func (s *Service) say(text string) {
	s.mu.Lock()
	s.doing = text
	s.mu.Unlock()
	s.hub.Publish(Topic)
}

// Run makes the scheduled backups until ctx ends.
func (s *Service) Run(ctx context.Context) {
	os.RemoveAll(s.path("backup.tmp"))
	os.RemoveAll(s.path("restore.tmp"))
	os.Remove(s.path("restore.upload"))
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		if err := s.Round(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("the scheduled backup of Cachearr failed", "error", err)
		}
		select {
		case <-ctx.Done():
			s.making.Lock() // let a backup that was started by hand stop first
			s.making.Unlock()
			return
		case <-t.C:
		}
	}
}

func (s *Service) path(name string) string { return filepath.Join(s.data, name) }

// Round makes the backups that are due, if any. Places that are due together get the same one.
func (s *Service) Round(ctx context.Context) error {
	x, st, err := s.load(ctx)
	if err != nil || x.Lock == nil {
		return err
	}
	places, err := s.conn.Ready(ctx, adapter.Storage)
	if err != nil {
		return err
	}
	now := s.Now()
	fresh := map[string]int64{} // the scheduled time, for places that reached a new one
	places = slices.DeleteFunc(places, func(p integrations.Ready) bool {
		plan, y := x.plan(p.ID), st.of(p.ID)
		if slot := plan.slot(now); !slot.IsZero() && slot.Unix() > y.Slot {
			fresh[p.ID] = slot.Unix()
			return false
		}
		return plan.When == "off" || y.Again == 0 || now.Unix() < y.Again
	})
	if len(places) == 0 || !s.making.TryLock() {
		return nil // if one is being made by hand, this waits its turn
	}
	defer s.making.Unlock()
	left, err := s.make(ctx, events.System, places, func(id string) bool { return fresh[id] > 0 })
	if err != nil {
		return err
	}
	s.saving.Lock()
	defer s.saving.Unlock()
	if _, st, err = s.load(ctx); err != nil {
		return err
	}
	for _, p := range places {
		y := st.of(p.ID)
		if slot := fresh[p.ID]; slot > 0 {
			y.Slot, y.Tries = max(slot, y.Slot), 0
		}
		y.Again = 0
		if slices.Contains(left, p.ID) && y.Tries < retries {
			y.Tries, y.Again = y.Tries+1, now.Add(retryWait).Unix()
		}
	}
	return keep(ctx, s.db, stateKey, st)
}

// Make makes a backup because a person asked, for one place or, without an id, for all of them. It goes on after the request has ended.
func (s *Service) Make(ctx context.Context, actor, id string) error {
	x, _, err := s.load(ctx)
	if err != nil {
		return err
	}
	places, err := s.conn.Ready(ctx, adapter.Storage)
	if id != "" {
		places = slices.DeleteFunc(places, func(p integrations.Ready) bool { return p.ID != id })
	}
	switch {
	case err != nil:
		return err
	case x.Lock == nil:
		return &library.Stop{Message: "Choose a backup password first."}
	case len(places) == 0:
		return &library.Stop{Message: "Add a place to keep backups first."}
	case !s.making.TryLock():
		return &library.Stop{Message: "A backup is being made already."}
	}
	s.say("Copying Cachearr's data.")
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer s.making.Unlock()
		if _, err := s.make(ctx, actor, places, func(string) bool { return true }); err != nil {
			s.log.Error("could not back up Cachearr", "error", err)
		}
	}()
	return nil
}

const stamp = "20060102T150405Z"

var names = regexp.MustCompile(`^cachearr-([a-z0-9]{6})-(\d{8}T\d{6}Z)\.cachearr$`)

// make writes one backup and copies it to each place. It returns the places where that failed.
func (s *Service) make(ctx context.Context, actor string, places []integrations.Ready, tell func(id string) bool) (left []string, err error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	defer s.say("")
	s.say("Copying Cachearr's data.")
	x, _, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	now := s.Now().UTC()
	dir, name := s.path("backup.tmp"), "cachearr-"+x.ID+"-"+now.Format(stamp)+".cachearr"
	defer os.RemoveAll(dir)
	size, err := s.build(ctx, x, dir, name, now)
	fault := err
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var made []string
	for _, p := range places {
		note, bad := "", fault
		if bad == nil {
			s.say("Copying the backup to " + p.Name + ".")
			note, bad = s.send(ctx, p.Service.(adapter.Store), x, p.ID, name, filepath.Join(dir, name))
		}
		r := Result{Tried: now.Unix(), Error: note}
		if bad == nil {
			r.At, r.Size, made = now.Unix(), size, append(made, p.Name)
		} else {
			left, r.Error = append(left, p.ID), said(bad)
			s.log.Warn("could not back up Cachearr", "place", p.Name, "error", bad)
			if tell(p.ID) {
				if err := events.Add(ctx, s.db, events.System, "app_backup.failed", p.Name, r.Error); err != nil {
					return nil, err
				}
			}
		}
		if err := s.note(ctx, p.ID, r); err != nil {
			return nil, err
		}
	}
	if len(made) > 0 {
		return left, events.Add(ctx, s.db, actor, "app_backup.made", strings.Join(made, ", "), "")
	}
	return left, nil
}

// note keeps how a backup to one place went. A failure doesn't hide when the last good one was.
func (s *Service) note(ctx context.Context, id string, r Result) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	_, st, err := s.load(ctx)
	if err != nil {
		return err
	}
	y := st.of(id)
	if r.At == 0 {
		r.At, r.Size = y.At, y.Size
	}
	y.Result = r
	return keep(ctx, s.db, stateKey, st)
}

// said words an error for people. Anything unexpected is only in the log.
func said(err error) string {
	var o *remote.Outage
	switch {
	case errors.As(err, &o):
		return o.Message
	case errors.Is(err, context.DeadlineExceeded):
		return "It took too long."
	}
	return "Cachearr couldn't make the backup. Check that its data folder has free space."
}

func (s *Service) build(ctx context.Context, x *saved, dir, name string, now time.Time) (int64, error) {
	key, err := s.box.Open(x.Key, owner)
	if err != nil {
		return 0, &remote.Outage{Message: "Cachearr can't read the saved backup password. Choose it again."}
	}
	x.Lock.key = key
	if err := os.RemoveAll(dir); err != nil {
		return 0, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return 0, err
	}
	copied := filepath.Join(dir, dbFile)
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(copied, "'", "''")+"'"); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	err = write(f, Header{At: now.Unix(), Version: s.version, Layout: db.Latest(), Lock: x.Lock}, map[string]string{dbFile: copied, kyFile: s.path(kyFile)})
	st, serr := f.Stat()
	if err = errors.Join(err, serr, f.Close()); err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// send copies a backup to one place and removes the oldest ones there.
func (s *Service) send(ctx context.Context, to adapter.Store, x *saved, id, name, path string) (note string, _ error) {
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	if err := to.Put(ctx, name, path); err != nil {
		return "", err
	}
	list, err := to.Files(ctx)
	if err == nil {
		var mine []string
		for _, f := range list {
			if m := names.FindStringSubmatch(f.Name); m != nil && m[1] == x.ID {
				mine = append(mine, f.Name)
			}
		}
		slices.Sort(mine) // the names sort by time
		for n := 0; n < len(mine)-x.plan(id).Keep; n++ {
			err = errors.Join(err, to.Delete(ctx, mine[n]))
		}
	}
	if err != nil {
		s.log.Warn("could not remove old backups of Cachearr", "error", err)
		return "The backup was made, but older ones couldn't be removed.", nil
	}
	return "", nil
}

type File struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	At   int64  `json:"at"`
	Mine bool   `json:"mine"` // made by this Cachearr
}

type Shelf struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error string `json:"error"`
	Files []File `json:"files"`
}

// Files lists the backups in every place, newest first.
func (s *Service) Files(ctx context.Context) ([]Shelf, error) {
	x, _, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	places, err := s.conn.Ready(ctx, adapter.Storage)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out := make([]Shelf, len(places))
	var wg sync.WaitGroup
	for n, p := range places {
		wg.Go(func() {
			y := Shelf{ID: p.ID, Name: p.Name, Files: []File{}}
			list, err := p.Service.(adapter.Store).Files(ctx)
			if err != nil {
				y.Error = "Couldn't list the backups here."
				if o := (*remote.Outage)(nil); errors.As(err, &o) {
					y.Error = o.Message
				}
			}
			for _, f := range list {
				if m := names.FindStringSubmatch(f.Name); m != nil {
					if t, err := time.Parse(stamp, m[2]); err == nil {
						y.Files = append(y.Files, File{f.Name, f.Size, t.Unix(), m[1] == x.ID})
					}
				}
			}
			slices.SortFunc(y.Files, func(a, b File) int { return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(a.Name, b.Name)) })
			out[n] = y
		})
	}
	wg.Wait()
	return out, nil
}

func (s *Service) store(ctx context.Context, id string) (adapter.Store, error) {
	places, err := s.conn.Ready(ctx, adapter.Storage)
	if err != nil {
		return nil, err
	}
	for _, p := range places {
		if p.ID == id {
			return p.Service.(adapter.Store), nil
		}
	}
	return nil, &library.Stop{Message: "That place isn't set up any more."}
}

func (s *Service) check(name string) error {
	if !names.MatchString(name) {
		return fmt.Errorf("%w", library.ErrNotFound)
	}
	return nil
}
