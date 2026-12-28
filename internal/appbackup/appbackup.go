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
	Keep int    `json:"keep"` // in each place
}

type saved struct {
	Settings
	ID   string `json:"id"` // so several Cachearrs can share a place
	Lock *lock  `json:"lock,omitempty"`
	Key  []byte `json:"key,omitempty"` // what the password turns into, sealed
}

// Result is how the latest backup to one place went.
type Result struct {
	At    int64  `json:"at"`   // of the latest that worked
	Size  int64  `json:"size"` // of that one
	Error string `json:"error"`
	Tried int64  `json:"tried"`
}

type state struct {
	Slot    int64              `json:"slot"` // the scheduled time dealt with last
	Tries   int                `json:"tries"`
	Next    int64              `json:"next"` // when to try the places in Left again
	Left    []string           `json:"left"`
	Results map[string]*Result `json:"results"`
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
	x, st := &saved{Settings: Settings{When: "off", Time: "03:00", Keep: 7}}, &state{}
	if err := errors.Join(s.read(ctx, setKey, x), s.read(ctx, stateKey, st)); err != nil {
		return nil, nil, err
	}
	if st.Results == nil {
		st.Results = map[string]*Result{}
	}
	return x, st, nil
}

type Input struct {
	Settings
	Password string `json:"password"` // empty to keep the one there is
}

func (s *Service) Save(ctx context.Context, actor string, in Input) error {
	x, st, err := s.load(ctx)
	if err != nil {
		return err
	}
	bad := integrations.FieldErrors{}
	if in.When != "off" && in.When != "daily" && in.When != "weekly" {
		bad["when"] = "Choose when to make backups."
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
	if n := utf8.RuneCountInString(in.Password); in.Password != "" && n < 10 {
		bad["password"] = "Use at least 10 characters."
	} else if len(in.Password) > 256 {
		bad["password"] = "Use at most 256 characters."
	} else if in.Password == "" && x.Lock == nil && in.When != "off" {
		bad["password"] = "Choose a backup password first."
	}
	if len(bad) > 0 {
		return bad
	}
	old := x.Settings
	x.Settings = in.Settings
	if x.ID == "" {
		x.ID = strings.ToLower(rand.Text()[:6])
	}
	said := "The schedule."
	if in.Password != "" {
		x.Lock = newLock(in.Password)
		x.Key, said = s.box.Seal(x.Lock.key, owner), "The password."
		if old != x.Settings {
			said = "The password and schedule."
		}
	}
	if old != x.Settings { // the next scheduled time counts, not one that has passed
		st.Slot, st.Tries, st.Left = s.Now().Unix(), 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := errors.Join(keep(ctx, tx, setKey, x), keep(ctx, tx, stateKey, st), events.Add(ctx, tx, actor, "app_backup.settings_changed", "", said)); err != nil {
		return err
	}
	defer s.hub.Publish(Topic)
	return tx.Commit()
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
	Result
}

type State struct {
	Settings
	Password bool    `json:"password"` // whether there is one
	Next     int64   `json:"next"`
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
	out := &State{Settings: x.Settings, Password: x.Lock != nil, Zone: s.zone(), Doing: s.doing, Places: []Place{}}
	s.mu.Unlock()
	if out.Password && len(places) > 0 {
		out.Next = x.next(s.Now())
	}
	for _, p := range places {
		y := Place{ID: p.ID, Name: p.Name, Type: p.Type}
		if r := st.Results[p.ID]; r != nil {
			y.Result = *r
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

// Round makes the backup that's due, if any.
func (s *Service) Round(ctx context.Context) error {
	x, st, err := s.load(ctx)
	if err != nil || x.Lock == nil {
		return err
	}
	now := s.Now()
	slot := x.slot(now)
	fresh := !slot.IsZero() && slot.Unix() > st.Slot
	if !fresh && (len(st.Left) == 0 || st.Tries > retries || now.Unix() < st.Next) {
		return nil
	}
	places, err := s.conn.Ready(ctx, adapter.Storage)
	if err != nil {
		return err
	}
	if !fresh {
		places = slices.DeleteFunc(places, func(p integrations.Ready) bool { return !slices.Contains(st.Left, p.ID) })
	}
	if !s.making.TryLock() {
		return nil // one is being made by hand, so this waits its turn
	}
	defer s.making.Unlock()
	var left []string
	if len(places) > 0 {
		if left, err = s.make(ctx, events.System, places, fresh); err != nil {
			return err
		}
	}
	if x, st, err = s.load(ctx); err != nil {
		return err
	}
	if fresh {
		st.Slot, st.Tries = slot.Unix(), 0
	}
	st.Left, st.Tries, st.Next = left, st.Tries+1, now.Add(retryWait).Unix()
	return keep(ctx, s.db, stateKey, st)
}

// Now makes a backup because a person asked. It goes on after the request has ended.
func (s *Service) Make(ctx context.Context, actor string) error {
	x, _, err := s.load(ctx)
	if err != nil {
		return err
	}
	places, err := s.conn.Ready(ctx, adapter.Storage)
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
		if _, err := s.make(ctx, actor, places, true); err != nil {
			s.log.Error("could not back up Cachearr", "error", err)
		}
	}()
	return nil
}

const stamp = "20060102T150405Z"

var names = regexp.MustCompile(`^cachearr-([a-z0-9]{6})-(\d{8}T\d{6}Z)\.cachearr$`)

// make writes one backup and copies it to each place. It returns the places where that failed.
func (s *Service) make(ctx context.Context, actor string, places []integrations.Ready, tell bool) (left []string, err error) {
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
			note, bad = s.send(ctx, p.Service.(adapter.Store), x, name, filepath.Join(dir, name))
		}
		_, st, err := s.load(ctx)
		if err != nil {
			return nil, err
		}
		r := st.Results[p.ID]
		if r == nil {
			r = &Result{}
			st.Results[p.ID] = r
		}
		r.Tried, r.Error = now.Unix(), note
		if bad == nil {
			r.At, r.Size, made = now.Unix(), size, append(made, p.Name)
		} else {
			left, r.Error = append(left, p.ID), said(bad)
			s.log.Warn("could not back up Cachearr", "place", p.Name, "error", bad)
			if tell {
				if err := events.Add(ctx, s.db, events.System, "app_backup.failed", p.Name, r.Error); err != nil {
					return nil, err
				}
			}
		}
		if err := keep(ctx, s.db, stateKey, st); err != nil {
			return nil, err
		}
	}
	if len(made) > 0 {
		return left, events.Add(ctx, s.db, actor, "app_backup.made", strings.Join(made, ", "), "")
	}
	return left, nil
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
func (s *Service) send(ctx context.Context, to adapter.Store, x *saved, name, path string) (note string, _ error) {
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
		for n := 0; n < len(mine)-x.Keep; n++ {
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
