// Package integrations stores configured adapters and keeps track of their health.
package integrations

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/jobs"
	"cachearr/internal/live"
	"cachearr/internal/secret"
)

const (
	jobCheck    = "integration.check"
	jobCheckAll = "integration.check_all"
	Topic       = "integrations"
)

var ErrNotFound = errors.New("service not found")

// FieldErrors maps a field to what's wrong with it.
type FieldErrors map[string]string

func (FieldErrors) Error() string { return "Some settings need attention." }

type Integration struct {
	ID         string         `json:"id"`
	Kind       adapter.Kind   `json:"kind"`
	Type       string         `json:"type"`
	Name       string         `json:"name"`
	Enabled    bool           `json:"enabled"`
	Priority   int            `json:"priority"`
	Settings   adapter.Values `json:"settings"`
	SecretsSet []string       `json:"secretsSet"` // which secrets are saved, never their values
	Health     adapter.Health `json:"health"`
	CheckedAt  int64          `json:"checkedAt"`

	revision int64
	secrets  adapter.Values
	broken   error
}

type Input struct {
	Type    string         `json:"type"`
	Name    string         `json:"name"`
	Enabled *bool          `json:"enabled"`
	Values  adapter.Values `json:"values"`
}

type Service struct {
	db   *sql.DB
	box  *secret.Box
	reg  *adapter.Registry
	jobs *jobs.Queue
	hub  *live.Hub

	Timing *timing.Timing
}

func New(db *sql.DB, box *secret.Box, reg *adapter.Registry, q *jobs.Queue, hub *live.Hub) *Service {
	s := &Service{db: db, box: box, reg: reg, jobs: q, hub: hub}
	q.Handle(jobCheck, func(ctx context.Context, p json.RawMessage) error {
		var a struct{ ID string }
		if err := json.Unmarshal(p, &a); err != nil {
			return err
		}
		_, err := s.Check(ctx, a.ID)
		if errors.Is(err, ErrNotFound) {
			return nil // removed since it was queued
		}
		return err
	})
	q.Handle(jobCheckAll, func(ctx context.Context, p json.RawMessage) error { return s.checkAll(ctx, jobs.Now(p)) })
	q.EverySo(s.recheck, jobs.Job{Type: jobCheckAll, Key: jobCheckAll})
	return s
}

// recheck is how often services that don't work are checked, so it soon shows that they do again. The others
// take three times as long.
func (s *Service) recheck() time.Duration { return s.Timing.For(timing.Services) }

func (i *Integration) dueAt(recheck time.Duration) int64 {
	every := recheck
	if i.Health.State == adapter.OK {
		every = 3 * recheck
	}
	return i.CheckedAt + int64((every - time.Minute).Seconds())
}

func (i *Integration) due(now time.Time, recheck time.Duration) bool {
	return i.Enabled && now.Unix() >= i.dueAt(recheck)
}

// checkAll checks the services whose turn it is, or every one, a few at a time.
func (s *Service) checkAll(ctx context.Context, every bool) error {
	list, err := s.List(ctx)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var fail error
	slots, some := make(chan struct{}, 5), false
	for _, i := range list {
		if !i.Enabled || !every && !i.due(time.Now(), s.recheck()) {
			continue
		}
		some = true
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if _, err := s.Check(ctx, i.ID); err != nil && !errors.Is(err, ErrNotFound) {
				mu.Lock()
				fail = errors.Join(fail, err)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if fail != nil {
		return fail
	}
	if !some {
		jobs.Quiet(ctx)
		return nil
	}
	if list, err = s.List(ctx); err != nil {
		return err
	}
	on, names, first := 0, []string{}, (*Integration)(nil)
	for _, i := range list {
		if i.Enabled {
			on++
			if i.Health.State == adapter.Failed {
				names = append(names, i.Name)
				first = cmp.Or(first, i)
			}
		}
	}
	switch {
	case first == nil:
		jobs.Say(ctx, fmt.Sprintf("All %d working", on))
	default:
		text := strings.Join(names, ", ") + "."
		if len(names) == 1 {
			text = first.Name + ": " + first.Health.Message
		}
		page, err := events.ServicePage(ctx, s.db, first.Name)
		if err != nil {
			return err
		}
		jobs.Trouble(ctx, fmt.Sprintf("%d of %d failing. %s", len(names), on, text), page)
	}
	return nil
}

// NextCheck is when the next service is due to be checked, or 0 if there are none.
func (s *Service) NextCheck(ctx context.Context) (int64, error) {
	list, err := s.List(ctx)
	at := int64(0)
	for _, i := range list {
		if i.Enabled && (at == 0 || i.dueAt(s.recheck()) < at) {
			at = i.dueAt(s.recheck())
		}
	}
	return at, err
}

func (s *Service) queueCheck(ctx context.Context, id string, priority int) error {
	return s.jobs.Add(ctx, jobs.Job{Type: jobCheck, Payload: map[string]string{"ID": id}, Key: jobCheck + ":" + id, Priority: priority})
}

const columns = "id,kind,type,name,enabled,priority,settings,secrets,revision,health,checked_at"

func (s *Service) scan(row interface{ Scan(...any) error }) (*Integration, error) {
	i := &Integration{Settings: adapter.Values{}, SecretsSet: []string{}, secrets: adapter.Values{}}
	var settings, health string
	var sealed []byte
	err := row.Scan(&i.ID, &i.Kind, &i.Type, &i.Name, &i.Enabled, &i.Priority, &settings, &sealed, &i.revision, &health, &i.CheckedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(settings), &i.Settings); err != nil {
		return nil, fmt.Errorf("settings of %s: %w", i.Name, err)
	}
	if err := json.Unmarshal([]byte(health), &i.Health); err != nil {
		return nil, fmt.Errorf("health of %s: %w", i.Name, err)
	}
	if len(sealed) > 0 {
		plain, err := s.box.Open(sealed, i.ID)
		if err != nil {
			i.broken = err // the record can still be shown, fixed or removed
		} else if err := json.Unmarshal(plain, &i.secrets); err != nil {
			return nil, err
		}
	}
	if d, ok := s.reg.Get(i.Type); ok {
		for _, f := range d.Fields {
			if f.Type == adapter.Secret && i.secrets[f.Key] != "" {
				i.SecretsSet = append(i.SecretsSet, f.Key)
			}
		}
	}
	return i, nil
}

func (s *Service) List(ctx context.Context) ([]*Integration, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+columns+" FROM integrations ORDER BY kind,priority,created_at,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Integration{}
	for rows.Next() {
		i, err := s.scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

type rower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) get(ctx context.Context, q rower, id string) (*Integration, error) {
	return s.scan(q.QueryRowContext(ctx, "SELECT "+columns+" FROM integrations WHERE id=?", id))
}

func (s *Service) Get(ctx context.Context, id string) (*Integration, error) {
	return s.get(ctx, s.db, id)
}

// merge fills in saved values the form left out. Saved secrets are reused only while every
// address stays the same, so a changed address can't be used to send a secret somewhere new.
func merge(d adapter.Definition, saved *Integration, in adapter.Values) adapter.Values {
	out := adapter.Values{}
	for k, v := range in {
		out[k] = v
	}
	if saved == nil {
		return out
	}
	moved := false
	for _, f := range d.Fields {
		if v, given := in[f.Key]; (f.Type == adapter.URL || f.Address) && given && strings.TrimSpace(v) != cmp.Or(saved.Settings[f.Key], saved.secrets[f.Key]) {
			moved = true
		}
	}
	for _, f := range d.Fields {
		if _, given := in[f.Key]; given {
			continue
		}
		if f.Type != adapter.Secret {
			if v, ok := saved.Settings[f.Key]; ok {
				out[f.Key] = v
			}
		} else if v := saved.secrets[f.Key]; v != "" && !moved {
			out[f.Key] = v
		}
	}
	return out
}

func (s *Service) prepare(saved *Integration, in Input) (adapter.Definition, adapter.Values, error) {
	typ := in.Type
	if saved != nil {
		typ = saved.Type
	}
	d, ok := s.reg.Get(typ)
	if !ok {
		return d, nil, FieldErrors{"type": "Choose a service."}
	}
	v, bad := d.Validate(merge(d, saved, in.Values))
	if len(bad) > 0 {
		return d, nil, FieldErrors(bad)
	}
	return d, v, nil
}

// Test tries settings without saving them. With an id, missing values come from the saved service.
func (s *Service) Test(ctx context.Context, id string, in Input) (adapter.Health, error) {
	var saved *Integration
	if id != "" {
		var err error
		if saved, err = s.Get(ctx, id); err != nil {
			return adapter.Health{}, err
		}
	}
	d, v, err := s.prepare(saved, in)
	if err != nil {
		return adapter.Health{}, err
	}
	svc, err := d.New(v)
	if err != nil {
		return adapter.Health{}, err
	}
	return svc.Check(ctx), nil
}

// Save creates a service when id is empty and changes it otherwise.
func (s *Service) Save(ctx context.Context, actor, id string, in Input) (*Integration, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var saved *Integration
	if id != "" {
		if saved, err = s.get(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	d, v, err := s.prepare(saved, in)
	bad, isBad := err.(FieldErrors)
	if err != nil && !isBad {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = d.Name
		if saved != nil {
			name = saved.Name
		}
	}
	if !isBad {
		bad = FieldErrors{}
	}
	if len([]rune(name)) > 64 {
		bad["name"] = "Use at most 64 characters."
	}
	var taken int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM integrations WHERE name=? COLLATE NOCASE AND id<>?", name, id).Scan(&taken); err != nil {
		return nil, err
	}
	if taken > 0 {
		bad["name"] = "Another service already uses this name."
	}
	if len(bad) > 0 {
		return nil, bad
	}
	enabled := saved == nil || saved.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	action := "integration.changed"
	if saved == nil {
		id, action = rand.Text(), "integration.added"
	}
	open, hidden := adapter.Values{}, adapter.Values{}
	for _, f := range d.Fields {
		if x, ok := v[f.Key]; ok && f.Type == adapter.Secret {
			hidden[f.Key] = x
		} else if ok {
			open[f.Key] = x
		}
	}
	settings, _ := json.Marshal(open)
	plain, _ := json.Marshal(hidden)
	sealed := s.box.Seal(plain, id)
	if saved == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO integrations(id,kind,type,name,enabled,priority,settings,secrets,created_at)
			SELECT ?,?,?,?,?,COALESCE(MAX(priority)+1,0),?,?,? FROM integrations WHERE kind=?`,
			id, string(d.Kind), d.Type, name, enabled, string(settings), sealed, time.Now().Unix(), string(d.Kind))
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE integrations SET name=?,enabled=?,settings=?,secrets=?,revision=revision+1,health='{"state":"unknown"}',checked_at=0 WHERE id=?`,
			name, enabled, string(settings), sealed, id)
	}
	if err != nil {
		return nil, err
	}
	if err := events.Add(ctx, tx, actor, action, name, d.Name); err != nil {
		return nil, err
	}
	out, err := s.get(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.hub.Publish(Topic)
	if enabled {
		err = s.queueCheck(ctx, id, 10)
	}
	return out, err
}

func (s *Service) Delete(ctx context.Context, actor, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	i, err := s.get(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM integrations WHERE id=?", id); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, "integration.removed", i.Name, ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(Topic)
	return nil
}

// Reorder sets the preferred order of one kind. ids must list every service of that kind once.
func (s *Service) Reorder(ctx context.Context, actor string, kind adapter.Kind, ids []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM integrations WHERE kind=?", string(kind)).Scan(&n); err != nil {
		return err
	}
	stale := FieldErrors{"order": "The list has changed. Reload the page and try again."}
	seen := map[string]bool{}
	for p, id := range ids {
		r, err := tx.ExecContext(ctx, "UPDATE integrations SET priority=? WHERE id=? AND kind=?", p, id, string(kind))
		if err != nil {
			return err
		}
		if c, _ := r.RowsAffected(); c != 1 || seen[id] {
			return stale
		}
		seen[id] = true
	}
	if len(ids) != n {
		return stale
	}
	if err := events.Add(ctx, tx, actor, "integration.reordered", string(kind), ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(Topic)
	return nil
}

// Check tests a saved service and stores the result.
func (s *Service) Check(ctx context.Context, id string) (*Integration, error) {
	i, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	h := s.probe(ctx, i)
	if ctx.Err() != nil {
		return nil, ctx.Err() // stopped, which says nothing about the service
	}
	// A service that fails once often works again minutes later. Pages show that at once, but people are
	// only told when the next check fails as well.
	told := cmp.Or(i.Health.Told, i.Health.State)
	news := h.State != told && (h.State != adapter.Failed || i.Health.State == adapter.Failed)
	if h.Told = told; news {
		h.Told = h.State
	}
	b, _ := json.Marshal(h)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Skipped if the settings changed during the check: the result is about the old ones.
	r, err := tx.ExecContext(ctx, "UPDATE integrations SET health=?,checked_at=? WHERE id=? AND revision=?", string(b), time.Now().Unix(), id, i.revision)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 1 && news {
		if err := events.Add(ctx, tx, events.System, "integration.health_"+string(h.State), i.Name, h.Message); err != nil {
			return nil, err
		}
	}
	soon := func(end, at int64) bool { return end > at && end-at < 7*24*3600 }
	if now := time.Now().Unix(); soon(h.ExpiresAt, now) && !(h.ExpiresAt == i.Health.ExpiresAt && soon(h.ExpiresAt, i.CheckedAt)) {
		if err := events.Add(ctx, tx, events.System, "integration.expiring", i.Name, "It ends on "+time.Unix(h.ExpiresAt, 0).Format("January 2, 2006")+". Renew it to avoid losing files."); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.hub.Publish(Topic)
	return s.Get(ctx, id)
}

// Ready is a service that's switched on and can be used now.
type Ready struct {
	ID, Name, Type string
	Service        adapter.Service
}

// Ready returns the usable services of one kind, in the preferred order.
func (s *Service) Ready(ctx context.Context, kind adapter.Kind) ([]Ready, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []Ready{}
	for _, i := range list {
		if i.Kind != kind || !i.Enabled {
			continue
		}
		if svc, _ := s.open(i); svc != nil {
			out = append(out, Ready{i.ID, i.Name, i.Type, svc})
		}
	}
	return out, nil
}

// Filled is a service that's switched on, with all its values, secrets included. It never leaves
// the server.
type Filled struct {
	ID, Name, Type string
	Values         adapter.Values
}

// Filled returns the values of the services of one kind that are switched on, in the preferred order.
func (s *Service) Filled(ctx context.Context, kind adapter.Kind) ([]Filled, error) {
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []Filled{}
	for _, i := range list {
		if i.Kind != kind || !i.Enabled || i.broken != nil {
			continue
		}
		v := adapter.Values{}
		for k, x := range i.Settings {
			v[k] = x
		}
		for k, x := range i.secrets {
			v[k] = x
		}
		out = append(out, Filled{i.ID, i.Name, i.Type, v})
	}
	return out, nil
}

func (s *Service) probe(ctx context.Context, i *Integration) adapter.Health {
	svc, h := s.open(i)
	if svc == nil {
		return h
	}
	return svc.Check(ctx)
}

// open returns the service, or what's stopping it from being used.
func (s *Service) open(i *Integration) (adapter.Service, adapter.Health) {
	bad := func(m, fix string) (adapter.Service, adapter.Health) {
		return nil, adapter.Health{State: adapter.Failed, Message: m, Fix: fix}
	}
	if i.broken != nil {
		return bad("The saved key can't be read.", "Restore secret.key from your backup, or enter the key again.")
	}
	d, ok := s.reg.Get(i.Type)
	if !ok {
		return bad("This version of Cachearr doesn't support this service.", "Update Cachearr or remove the service.")
	}
	v := adapter.Values{}
	for k, x := range i.Settings {
		v[k] = x
	}
	for k, x := range i.secrets {
		v[k] = x
	}
	svc, err := d.New(v)
	if err != nil {
		return bad("These settings don't work.", "Open the service and check its settings.")
	}
	return svc, adapter.Health{}
}

// HasSecrets reports whether any encrypted values are saved.
func HasSecrets(ctx context.Context, d *sql.DB) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM integrations WHERE secrets IS NOT NULL").Scan(&n)
	return n > 0, err
}
