// Package requests lets people ask for titles that someone else then approves.
package requests

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/library"
	"cachearr/internal/live"
)

const (
	Topic = "requests"
	week  = 7 * 24 * time.Hour
)

type Service struct {
	db  *sql.DB
	lib *library.Service
	hub *live.Hub
	Now func() time.Time
}

func New(db *sql.DB, lib *library.Service, hub *live.Hub) *Service {
	return &Service{db, lib, hub, time.Now}
}

type Request struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	TMDB      int    `json:"tmdbId"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	Poster    string `json:"poster"`
	Get       string `json:"get"`
	Status    string `json:"status"`
	State     string `json:"state"` // how an approved one is getting on: ready, looking, waiting or removed
	Reason    string `json:"reason"`
	TitleID   string `json:"titleId"`
	CreatedAt int64  `json:"createdAt"`
	DecidedAt int64  `json:"decidedAt"`
	DecidedBy string `json:"decidedBy"`
	// For showing and linking to whoever decided, and whoever asked. Empty for someone who's gone.
	DecidedName string `json:"decidedName,omitempty"`
	DecidedID   string `json:"decidedId,omitempty"`
	UserID      string `json:"userId,omitempty"`
	Username    string `json:"username"`
	Name        string `json:"name"`
	Mine        bool   `json:"mine"`
}

type Settings struct {
	Limit int  `json:"limit"` // a week for each person, 0 for any number
	Auto  bool `json:"auto"`  // approve everything at once
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	var c Settings
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='requests'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(v), &c)
	}
	return c, err
}

func (s *Service) SaveSettings(ctx context.Context, actor string, c Settings) (Settings, error) {
	if c.Limit < 0 || c.Limit > 1000 {
		return c, integrations.FieldErrors{"limit": "Enter a number from 0 to 1000."}
	}
	b, _ := json.Marshal(c)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('requests',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b)); err != nil {
		return c, err
	}
	if err := events.Add(ctx, tx, actor, "settings.requests_changed", "", ""); err != nil {
		return c, err
	}
	s.hub.Publish(Topic)
	return c, tx.Commit()
}

type Page struct {
	List  []Request `json:"list"`
	Limit int       `json:"limit"` // for this person, 0 for any number
	Used  int       `json:"used"`  // in the last week
	Auto  bool      `json:"auto"`  // theirs are approved at once
}

// List returns everyone's requests to those who may approve them. Others get their own, and what else was
// approved, without who asked for it or who decided.
func (s *Service) List(ctx context.Context, u *auth.User) (*Page, error) {
	p := &Page{List: []Request{}}
	var err error
	if p.Limit, p.Used, p.Auto, err = s.allowance(ctx, u); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.kind,r.tmdb_id,r.title,r.year,r.poster,r.get,r.status,r.reason,r.title_id,r.created_at,r.decided_at,r.decided_by,COALESCE(d.name,''),COALESCE(d.id,''),COALESCE(u.id,''),COALESCE(u.username,r.username),COALESCE(u.name,r.name),r.user_id=?1,
		CASE WHEN r.status<>'approved' THEN ''
		WHEN r.kind='movie' THEN COALESCE((SELECT CASE WHEN m.link<>'' THEN 'ready' WHEN m.wanted=0 THEN 'later' WHEN m.status='waiting' THEN 'waiting' ELSE 'looking' END FROM movies m WHERE m.id=r.title_id),'removed')
		WHEN NOT EXISTS(SELECT 1 FROM shows h WHERE h.id=r.title_id) THEN 'removed'
		WHEN EXISTS(SELECT 1 FROM episodes e WHERE e.show_id=r.title_id AND e.link<>'') THEN 'ready' WHEN NOT EXISTS(SELECT 1 FROM episodes e WHERE e.show_id=r.title_id AND e.wanted=1) THEN 'later' ELSE 'looking' END
		FROM requests r LEFT JOIN users u ON u.id=r.user_id LEFT JOIN users d ON d.username=r.decided_by AND d.created_at<=r.decided_at WHERE ?2 OR r.user_id=?1 OR r.status='approved'
		ORDER BY NOT ?2 AND r.user_id IS NOT ?1, r.status<>'pending', CASE WHEN r.status='pending' THEN r.created_at ELSE -r.decided_at END, r.rowid LIMIT 500`, u.ID, u.Can(auth.ApproveRequests))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Request
		if err := rows.Scan(&r.ID, &r.Kind, &r.TMDB, &r.Title, &r.Year, &r.Poster, &r.Get, &r.Status, &r.Reason, &r.TitleID, &r.CreatedAt, &r.DecidedAt, &r.DecidedBy, &r.DecidedName, &r.DecidedID, &r.UserID, &r.Username, &r.Name, &r.Mine, &r.State); err != nil {
			return nil, err
		}
		p.List = append(p.List, r)
	}
	if !u.Can(auth.ApproveRequests) {
		p.List = theirs(p.List)
	}
	return p, rows.Err()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// theirs is a list of requests for someone who can't approve them: each title that others got just once,
// and not if they asked for it themselves.
func theirs(list []Request) []Request {
	type title struct {
		kind string
		tmdb int
	}
	seen, out := map[title]bool{}, []Request{} // their own come first here
	for _, r := range list {
		at := title{r.Kind, r.TMDB}
		if !r.Mine {
			if seen[at] {
				continue
			}
			r = Request{ID: r.ID, Kind: r.Kind, TMDB: r.TMDB, Title: r.Title, Year: r.Year, Poster: r.Poster, Get: r.Get, Status: r.Status, State: r.State, TitleID: r.TitleID, DecidedAt: r.DecidedAt}
		}
		seen[at] = true
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b Request) int { // as approvers see them
		if a.Status == "pending" || b.Status == "pending" {
			return cmp.Compare(b2i(a.Status != "pending"), b2i(b.Status != "pending"))
		}
		return cmp.Compare(b.DecidedAt, a.DecidedAt)
	})
	return out
}

// About returns what's known about a requested title, for the person who asked and those who may approve it.
func (s *Service) About(ctx context.Context, u *auth.User, id string) (any, error) {
	var kind string
	var tmdb int
	err := s.db.QueryRowContext(ctx, "SELECT kind,tmdb_id FROM requests WHERE id=? AND (? OR user_id=? OR status='approved')", id, u.Can(auth.ApproveRequests), u.ID).Scan(&kind, &tmdb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, library.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	t, err := s.lib.Describe(ctx, kind, tmdb)
	if err != nil {
		return nil, err
	}
	return t.Info, nil
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// allowance says how many requests someone may make in a week, and how many they've made.
func (s *Service) allowance(ctx context.Context, u *auth.User) (limit, used int, auto bool, err error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return
	}
	limit, auto = set.Limit, set.Auto || u.AutoApprove || u.Can(auth.AutoApprove)
	if u.RequestLimit >= 0 {
		limit = u.RequestLimit
	}
	if u.Can(auth.AutoApprove) {
		limit = 0
	}
	used, err = s.used(ctx, s.db, u.ID)
	return
}

func (s *Service) used(ctx context.Context, q queryer, id string) (n int, err error) {
	err = q.QueryRowContext(ctx, "SELECT COUNT(*) FROM requests WHERE user_id=? AND status<>'declined' AND created_at>?", id, s.Now().Add(-week).Unix()).Scan(&n)
	return
}

type Input struct {
	Kind string `json:"kind"`
	TMDB int    `json:"tmdbId"`
	Get  string `json:"get"`
}

// Create files a request, and approves it at once if the person or the settings allow that.
func (s *Service) Create(ctx context.Context, u *auth.User, n Input) (*Request, error) {
	switch {
	case n.Kind == "movie":
		n.Get = ""
	case n.Kind != "show":
		return nil, integrations.FieldErrors{"kind": "Choose a movie or a show."}
	case !library.Gettable(n.Get) || n.Get == "none":
		return nil, integrations.FieldErrors{"get": "Choose which episodes to get."}
	}
	t, err := s.lib.Describe(ctx, n.Kind, n.TMDB)
	if err != nil {
		return nil, err
	}
	if t.ID != "" {
		return nil, &library.Stop{Message: t.Title + " is already in the library."}
	}
	limit, _, auto, err := s.allowance(ctx, u)
	if err != nil {
		return nil, err
	}
	r := &Request{ID: rand.Text(), Kind: n.Kind, TMDB: n.TMDB, Title: t.Title, Year: t.Year, Poster: t.Poster, Get: n.Get, Status: "pending", CreatedAt: s.Now().Unix(), Username: u.Username, Name: u.Name, Mine: true}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if used, err := s.used(ctx, tx, u.ID); err != nil {
		return nil, err
	} else if limit > 0 && used >= limit {
		return nil, &library.Stop{Message: fmt.Sprintf("You've used all %d of your requests for this week.", limit)}
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO requests(id,user_id,kind,tmdb_id,title,year,poster,get,status,created_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING",
		r.ID, u.ID, r.Kind, r.TMDB, r.Title, r.Year, r.Poster, r.Get, r.Status, r.CreatedAt)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, &library.Stop{Message: "You've already requested " + r.Title + "."}
	}
	detail := ""
	if auto {
		detail = "auto"
	}
	if err := events.AddFor(ctx, tx, r.ID, u.Username, "request.created", r.Title, detail); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.hub.Publish(Topic)
	if auto {
		set, err := s.lib.Settings(ctx)
		if err == nil {
			err = s.approve(ctx, events.System, r, Choices{Profile: set.Profile, Get: r.Get})
		}
		var stop *library.Stop
		var bad integrations.FieldErrors
		if err != nil && !errors.As(err, &stop) && !errors.As(err, &bad) {
			return nil, err
		}
		// Anything else stays pending, for a person to look at.
	}
	return s.get(ctx, r.ID)
}

func (s *Service) get(ctx context.Context, id string) (*Request, error) {
	r := &Request{}
	err := s.db.QueryRowContext(ctx, "SELECT r.id,r.kind,r.tmdb_id,r.title,r.year,r.poster,r.get,r.status,r.reason,r.title_id,r.created_at,r.decided_at,r.decided_by,COALESCE(u.username,r.username),COALESCE(u.name,r.name) FROM requests r LEFT JOIN users u ON u.id=r.user_id WHERE r.id=?", id).
		Scan(&r.ID, &r.Kind, &r.TMDB, &r.Title, &r.Year, &r.Poster, &r.Get, &r.Status, &r.Reason, &r.TitleID, &r.CreatedAt, &r.DecidedAt, &r.DecidedBy, &r.Username, &r.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, library.ErrNotFound
	}
	return r, err
}

// Choices are what the person approving decides.
type Choices struct {
	Profile string `json:"profile"`
	Get     string `json:"get"`
	Later   bool   `json:"later"` // for a movie: only add it
}

var errDecided = &library.Stop{Message: "Someone has already dealt with this request."}

func (s *Service) Approve(ctx context.Context, actor, id string, c Choices) error {
	r, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if r.Status != "pending" {
		return errDecided
	}
	return s.approve(ctx, actor, r, c)
}

func (s *Service) approve(ctx context.Context, actor string, r *Request, c Choices) error {
	t, err := s.lib.Describe(ctx, r.Kind, r.TMDB)
	if err != nil {
		return err
	}
	if t.ID == "" {
		if r.Kind == "movie" {
			add := s.lib.Add
			if c.Later {
				add = s.lib.AddOnly
			}
			m, err := add(ctx, actor, r.TMDB, c.Profile)
			if err != nil {
				return err
			}
			t.ID = m.ID
		} else {
			x, err := s.lib.AddShow(ctx, actor, library.NewShow{TMDB: r.TMDB, Profile: c.Profile, Get: c.Get})
			if err != nil {
				return err
			}
			t.ID = x.ID
		}
	}
	return s.Fulfil(ctx, actor, t.ID)
}

// Fulfil approves everyone's requests for a title that's now in the library, however it got there.
func (s *Service) Fulfil(ctx context.Context, actor, titleID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `UPDATE requests SET status='approved',title_id=?1,decided_at=?2,decided_by=?3 WHERE status='pending'
		AND (kind='movie' AND tmdb_id=(SELECT tmdb_id FROM movies WHERE id=?1) OR kind='show' AND tmdb_id=(SELECT tmdb_id FROM shows WHERE id=?1)) RETURNING id,title`, titleID, s.Now().Unix(), actor)
	if err != nil {
		return err
	}
	var done [][2]string
	for rows.Next() {
		var x [2]string
		if err := rows.Scan(&x[0], &x[1]); err != nil {
			rows.Close()
			return err
		}
		done = append(done, x)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, x := range done {
		if err := events.AddFor(ctx, tx, x[0], actor, "request.approved", x[1], ""); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(done) > 0 {
		s.hub.Publish(Topic)
	}
	return nil
}

func (s *Service) Decline(ctx context.Context, actor, id, reason string) error {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 500 || strings.ContainsFunc(reason, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) {
		return integrations.FieldErrors{"reason": "Use up to 500 ordinary characters."}
	}
	return s.close(ctx, actor, id, "request.declined", reason, "UPDATE requests SET status='declined',reason=?,decided_at=?,decided_by=? WHERE id=? AND status='pending' RETURNING title", reason, s.Now().Unix(), actor, id)
}

// Withdraw takes back the person's own request, as long as nobody has dealt with it.
func (s *Service) Withdraw(ctx context.Context, u *auth.User, id string) error {
	return s.close(ctx, u.Username, id, "request.withdrawn", "", "DELETE FROM requests WHERE id=? AND user_id=? AND status='pending' RETURNING title", id, u.ID)
}

func (s *Service) close(ctx context.Context, actor, id, action, detail, query string, args ...any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var title string
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&title); errors.Is(err, sql.ErrNoRows) {
		return errDecided
	} else if err != nil {
		return err
	}
	if err := events.AddFor(ctx, tx, id, actor, action, title, detail); err != nil {
		return err
	}
	defer s.hub.Publish(Topic)
	return tx.Commit()
}

// Room says how many more titles someone can request this week, or -1 for any number. If that's none, it
// also says when they can again.
func (s *Service) Room(ctx context.Context, u *auth.User) (left int, at int64, err error) {
	limit, used, _, err := s.allowance(ctx, u)
	if err != nil || limit == 0 {
		return -1, 0, err
	}
	if used < limit {
		return limit - used, 0, nil
	}
	// Room comes as soon as enough of them are a week old.
	err = s.db.QueryRowContext(ctx, "SELECT created_at FROM requests WHERE user_id=? AND status<>'declined' AND created_at>? ORDER BY created_at LIMIT 1 OFFSET ?", u.ID, s.Now().Add(-week).Unix(), used-limit).Scan(&at)
	return 0, at + int64(week.Seconds()), err
}
