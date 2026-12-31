// Package viewing keeps what people watched on the media servers, and passes on what they finish to the
// trackers they chose. The servers are only read, and everyone only ever sees their own.
package viewing

import (
	"cachearr/internal/timing"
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
	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/live"
	"cachearr/internal/remote"
	"cachearr/internal/secret"
)

const (
	Topic = "viewing"
	job   = "viewing.sync"
)

// Failure is something a person can be told.
type Failure struct{ Message string }

func (f *Failure) Error() string { return f.Message }

type Service struct {
	Timing *timing.Timing
	Now    func() time.Time

	db    *sql.DB
	box   *secret.Box
	reg   *adapter.Registry // the trackers
	conn  *integrations.Service
	users *auth.Service
	jobs  *jobs.Queue
	hub   *live.Hub
	log   *slog.Logger

	mu     sync.Mutex // one read or send at a time, so nothing counts twice
	codes  sync.Mutex
	asking map[string]asked // people who are signing in with a code
}

func New(db *sql.DB, box *secret.Box, reg *adapter.Registry, conn *integrations.Service, users *auth.Service, q *jobs.Queue, hub *live.Hub, log *slog.Logger) *Service {
	s := &Service{Now: time.Now, db: db, box: box, reg: reg, conn: conn, users: users, jobs: q, hub: hub, log: log, asking: map[string]asked{}}
	q.Handle(job, func(ctx context.Context, _ json.RawMessage) error { return s.Sync(ctx) })
	q.EverySo(s.every, jobs.Job{Type: job, Key: job})
	q.Handle(backlog, func(ctx context.Context, _ json.RawMessage) error { return s.goOn(ctx) })
	return s
}

// every is how often watch history and trackers are brought up to date.
func (s *Service) every() time.Duration { return s.Timing.For(timing.Viewing) }

func (s *Service) soon(ctx context.Context) error {
	return s.jobs.Add(ctx, jobs.Job{Type: job, Key: job, Priority: 5})
}

type link struct {
	service, account, user, next string
	synced, full                 int64
}

type server struct {
	integrations.Ready
	adapter.Historian
}

func (s *Service) servers(ctx context.Context) ([]server, error) {
	ready, err := s.conn.Ready(ctx, adapter.MediaServer)
	var out []server
	for _, r := range ready {
		if h, ok := r.Service.(adapter.Historian); ok {
			out = append(out, server{r, h})
		}
	}
	return out, err
}

// explain puts an error in words for a page.
func explain(err error, name string) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Message
	}
	var o *remote.Outage
	if errors.As(err, &o) {
		return o.Message
	}
	return name + " couldn't be read."
}

// Sync reads what's new for everyone who wants it, and then tells the trackers.
func (s *Service) Sync(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT v.service_id,v.account,v.user_id,v.next,v.synced_at,v.full_at FROM viewers v JOIN users u ON u.id=v.user_id
		WHERE u.tracking=1 AND u.disabled=0 ORDER BY v.user_id,v.rowid`)
	if err != nil {
		return err
	}
	var links []link
	for rows.Next() {
		var l link
		if err := rows.Scan(&l.service, &l.account, &l.user, &l.next, &l.synced, &l.full); err != nil {
			rows.Close()
			return err
		}
		links = append(links, l)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	servers, err := s.servers(ctx)
	if err != nil {
		return err
	}
	down, found := map[string]string{}, 0 // a server that doesn't answer isn't asked about everyone
	for _, l := range links {
		n := slices.IndexFunc(servers, func(x server) bool { return x.ID == l.service })
		if n < 0 || down[l.service] != "" {
			continue
		}
		added, err := s.read(ctx, servers[n], l)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		found += added
		trouble := ""
		if err != nil {
			var o *remote.Outage
			if !errors.As(err, &o) {
				s.log.Error("could not read what someone watched", "server", servers[n].Name, "error", err)
			}
			trouble = explain(err, servers[n].Name)
			down[l.service] = trouble
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE viewers SET trouble=?1 WHERE service_id=?2 AND (account=?3 OR ?1<>'')", trouble, l.service, l.account); err != nil {
			return err
		}
	}
	sent, waiting, err := s.pass(ctx)
	if err != nil {
		return err
	}
	if len(links) > 0 {
		s.hub.Publish(Topic)
	}
	switch {
	case len(down) > 0:
		var all []string
		for _, x := range servers {
			if down[x.ID] != "" {
				all = append(all, down[x.ID])
			}
		}
		jobs.Trouble(ctx, strings.Join(all, " "), "/settings/services/media-servers")
	case found == 0 && sent == 0 && waiting == 0 && len(links) == 0:
		jobs.Quiet(ctx)
	case found == 0 && sent == 0 && waiting == 0: // or an older result would look like this run's
		jobs.Say(ctx, "Nothing new")
	default:
		text := fmt.Sprintf("%d new, %d sent to trackers", found, sent)
		if waiting > 0 {
			text += fmt.Sprintf(", %d waiting", waiting)
		}
		jobs.Say(ctx, text)
	}
	return nil
}

func (s *Service) read(ctx context.Context, on server, l link) (int, error) {
	now := s.Now().Unix()
	known := -1 // once a day everything is compared, as two changes can cancel each other out
	if now-l.full < int64((24 * time.Hour).Seconds()) {
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM viewer_marks WHERE user_id=? AND service_id=? AND account=? AND watched=1", l.user, l.service, l.account).Scan(&known); err != nil {
			return 0, err
		}
	}
	v, err := on.Viewings(ctx, l.account, l.next, known)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	m := &merge{ctx: ctx, tx: tx, link: l, server: on.Name, now: now}
	m.take(v)
	full := l.full
	if v.All {
		full = now
	}
	m.do("UPDATE viewers SET next=?,synced_at=?,full_at=? WHERE service_id=? AND account=? AND user_id=?", v.Next, now, full, l.service, l.account, l.user)
	if m.err != nil {
		return 0, m.err
	}
	return m.found, tx.Commit()
}

// Account is one person's account on a server, for the page where an admin links them.
type Account struct {
	adapter.Viewer
	User string `json:"user"` // whose it is, or empty
}

type Server struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Type     string    `json:"type"`
	Trouble  string    `json:"trouble"`
	Accounts []Account `json:"accounts"`
}

// Accounts lists the accounts of every media server, and whose they are.
func (s *Service) Accounts(ctx context.Context) ([]Server, error) {
	servers, err := s.servers(ctx)
	if err != nil {
		return nil, err
	}
	type key struct{ service, account string }
	links := map[key]Account{}
	rows, err := s.db.QueryContext(ctx, "SELECT service_id,account,user_id,name,detail FROM viewers ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var order []key
	for rows.Next() {
		var k key
		var a Account
		if err := rows.Scan(&k.service, &k.account, &a.User, &a.Name, &a.Detail); err != nil {
			return nil, err
		}
		a.ID, links[k], order = k.account, a, append(order, k)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Server, len(servers))
	var wg sync.WaitGroup
	for i, x := range servers {
		wg.Go(func() {
			ask, stop := context.WithTimeout(ctx, 15*time.Second)
			defer stop()
			o := Server{ID: x.ID, Name: x.Name, Type: x.Type, Accounts: []Account{}}
			list, err := x.Viewers(ask)
			if err != nil {
				o.Trouble = explain(err, x.Name)
			}
			for _, v := range list {
				o.Accounts = append(o.Accounts, Account{v, links[key{x.ID, v.ID}].User})
			}
			for _, k := range order { // links to accounts that are gone, or that can't be read now
				if k.service == x.ID && !slices.ContainsFunc(list, func(v adapter.Viewer) bool { return v.ID == k.account }) {
					o.Accounts = append(o.Accounts, links[k])
				}
			}
			out[i] = o
		})
	}
	wg.Wait()
	return out, nil
}

// Link says whose an account on a media server is. An empty user means nobody's.
func (s *Service) Link(ctx context.Context, actor, service, account, user string) error {
	servers, err := s.servers(ctx)
	if err != nil {
		return err
	}
	n := slices.IndexFunc(servers, func(x server) bool { return x.ID == service })
	if n < 0 {
		return integrations.ErrNotFound
	}
	on := servers[n]
	who, name, detail := "", "", ""
	if user != "" {
		if err := s.db.QueryRowContext(ctx, "SELECT username FROM users WHERE id=?", user).Scan(&who); errors.Is(err, sql.ErrNoRows) {
			return integrations.ErrNotFound
		} else if err != nil {
			return err
		}
		list, err := on.Viewers(ctx)
		if err != nil {
			return &Failure{explain(err, on.Name)}
		}
		i := slices.IndexFunc(list, func(v adapter.Viewer) bool { return v.ID == account })
		if i < 0 {
			return integrations.ErrNotFound
		}
		name, detail = list[i].Name, list[i].Detail
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var was, called string
	err = tx.QueryRowContext(ctx, "SELECT u.username,v.name FROM viewers v JOIN users u ON u.id=v.user_id WHERE v.service_id=? AND v.account=?", service, account).Scan(&was, &called)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if was == who {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM viewers WHERE service_id=? AND account=?", service, account); err != nil {
		return err
	}
	if was != "" {
		if err := events.Add(ctx, tx, actor, "user.viewer_unlinked", was, called+" on "+on.Name); err != nil {
			return err
		}
	}
	if who != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO viewers(service_id,account,user_id,name,detail) VALUES(?,?,?,?,?)", service, account, user, name, detail); err != nil {
			return err
		}
		if err := events.Add(ctx, tx, actor, "user.viewer_linked", who, name+" on "+on.Name); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(Topic)
	return s.soon(ctx)
}
