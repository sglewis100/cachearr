// Package lists shows what others watch: charts from MDBList, collections, and the winners of awards.
// Looking is all it's for. Nothing here adds or requests a title.
package lists

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/library"
	"cachearr/internal/live"
	"cachearr/internal/remote"
	"cachearr/internal/requests"
)

const (
	Topic = "lists"
	job   = "lists.refresh"

	turn    = time.Hour           // how often it's checked what has to be read again
	fresh   = 6 * time.Hour       // copies older than this are
	stale   = 24 * time.Hour      // nobody is shown an older one without trying for a new one first
	unused  = 14 * 24 * time.Hour // lists nobody looks at aren't kept up to date
	again   = 2 * time.Minute     // after a failure
	patient = 15 * time.Second    // how long a page waits for details of its titles
)

type Option struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// Toggle is something a list can be switched between, as on its own site. The first option is the usual one.
type Toggle struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Options []Option `json:"options"`
}

// List is one that everybody can have on their Lists page.
type List struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"` // movie or show, or empty for one with both
	Name    string   `json:"name"`
	Toggles []Toggle `json:"toggles"`

	read func(ctx context.Context, src adapter.ListSource, kind string, c Choice) ([]adapter.Listed, error)
}

// Choice is what someone picked for each toggle.
type Choice map[string]string

func official(slug string) func(context.Context, adapter.ListSource, string, Choice) ([]adapter.Listed, error) {
	return func(ctx context.Context, src adapter.ListSource, kind string, _ Choice) ([]adapter.Listed, error) {
		return src.Official(ctx, slug, kind)
	}
}

var all = func() []List {
	var out []List
	for _, kind := range []string{"movie", "show"} {
		for _, l := range []List{
			{ID: "justwatch", Name: "JustWatch Streaming Charts", Toggles: []Toggle{
				{"period", "Period", []Option{{"1", "Daily"}, {"7", "Weekly"}, {"30", "Monthly"}}},
				{"country", "Country", []Option{{"US", "United States"}, {"CA", "Canada"}, {"GB", "United Kingdom"}, {"AU", "Australia"}, {"DE", "Germany"}}},
				{"service", "Service", []Option{{"", "All services"}, {"nfx", "Netflix"}, {"amp", "Prime Video"}, {"dnp", "Disney+"}}},
			}, read: func(ctx context.Context, src adapter.ListSource, kind string, c Choice) ([]adapter.Listed, error) {
				days, _ := strconv.Atoi(c["period"])
				return src.Streaming(ctx, kind, days, c["country"], c["service"])
			}},
			{ID: "popular", Name: "Popular", read: official("popular")},
			{ID: "streaming", Name: "Streaming Charts", read: official("streaming-charts")},
			{ID: "moviemeter", Name: "IMDb MovieMeter", read: official("moviemeter")},
			{ID: "watched", Name: "Most Watched", Toggles: []Toggle{{"period", "Period", []Option{{"week", "Past week"}, {"year", "Past year"}}}},
				read: func(ctx context.Context, src adapter.ListSource, kind string, c Choice) ([]adapter.Listed, error) {
					if c["period"] == "year" {
						return src.Official(ctx, "most-watched", kind)
					}
					return src.Official(ctx, "most-watched-week", kind)
				}},
			{ID: "anticipated", Name: "Most Anticipated", read: official("anticipated")},
			{ID: "trending", Name: "Trending", read: official("trending")},
		} {
			l.ID, l.Kind = kind+"-"+l.ID, kind
			if l.Toggles == nil {
				l.Toggles = []Toggle{}
			}
			out = append(out, l)
		}
	}
	return out
}()

// settle fills in the usual option for whatever wasn't chosen, or can't be.
func (l *List) settle(c Choice) Choice {
	out := Choice{}
	for _, t := range l.Toggles {
		out[t.ID] = t.Options[0].Value
		if v, ok := c[t.ID]; ok && slices.ContainsFunc(t.Options, func(o Option) bool { return o.Value == v }) {
			out[t.ID] = v
		}
	}
	return out
}

func (l *List) key(c Choice) string {
	k := l.ID
	for _, t := range l.Toggles {
		k += "|" + c[t.ID]
	}
	return k
}

type Service struct {
	db   *sql.DB
	conn *integrations.Service
	lib  *library.Service
	req  *requests.Service
	q    *jobs.Queue
	hub  *live.Hub
	log  *slog.Logger
	Now  func() time.Time
	// Own reads a person's lists, if they connected MDBList for themselves. It's nil for anyone else.
	Own func(ctx context.Context, user string) (adapter.ListSource, error)

	mu    sync.Mutex
	locks map[string]*sync.Mutex // so that nothing is asked for twice at once
}

func New(db *sql.DB, conn *integrations.Service, lib *library.Service, req *requests.Service, q *jobs.Queue, hub *live.Hub, log *slog.Logger) *Service {
	s := &Service{db: db, conn: conn, lib: lib, req: req, q: q, hub: hub, log: log, Now: time.Now, locks: map[string]*sync.Mutex{},
		Own: func(context.Context, string) (adapter.ListSource, error) { return nil, nil }}
	q.Handle(job, func(ctx context.Context, p json.RawMessage) error { return s.refresh(ctx, jobs.Now(p)) })
	q.Every(turn, jobs.Job{Type: job, Key: job})
	return s
}

// Soon looks for lists and collections right away, as somewhere to get them from was just connected.
func (s *Service) Soon(ctx context.Context) error {
	return s.q.Add(ctx, jobs.Job{Type: job, Key: job})
}

func (s *Service) lock(key string) func() {
	s.mu.Lock()
	l := s.locks[key]
	if l == nil {
		l = &sync.Mutex{}
		s.locks[key] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

const (
	noSource   = "Charts come from MDBList. An admin can connect it under Services."
	noMetadata = "Add TMDB under Services first."
)

// source is the site that the shared lists come from, or nil.
func (s *Service) source(ctx context.Context) (adapter.ListSource, error) {
	list, err := s.conn.Ready(ctx, adapter.Lists)
	for _, r := range list {
		if x, ok := r.Service.(adapter.ListSource); ok {
			return x, nil
		}
	}
	return nil, err
}

func (s *Service) showcase(ctx context.Context) (adapter.Showcase, error) {
	list, err := s.conn.Ready(ctx, adapter.Metadata)
	for _, r := range list {
		if x, ok := r.Service.(adapter.Showcase); ok {
			return x, nil
		}
	}
	return nil, err
}

// Settings are what the admins chose for everybody.
type Settings struct {
	Off []string `json:"off"` // lists nobody gets
}

func (s *Service) Settings(ctx context.Context) (Settings, error) {
	c := Settings{Off: []string{}}
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='lists'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(v), &c)
	}
	return c, err
}

// Everything is every list there is, for the admins to choose from.
type Everything struct {
	Lists []List   `json:"lists"`
	Off   []string `json:"off"`
	Ready bool     `json:"ready"`
}

func (s *Service) Everything(ctx context.Context) (*Everything, error) {
	c, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	src, err := s.source(ctx)
	return &Everything{all, c.Off, src != nil}, err
}

func known(id string) *List {
	if n := slices.IndexFunc(all, func(l List) bool { return l.ID == id }); n >= 0 {
		return &all[n]
	}
	return nil
}

func (s *Service) SaveSettings(ctx context.Context, actor string, c Settings) error {
	off := []string{}
	for _, id := range c.Off {
		if known(id) != nil && !slices.Contains(off, id) {
			off = append(off, id)
		}
	}
	b, _ := json.Marshal(Settings{off})
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('lists',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b)); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, "settings.lists_changed", "", ""); err != nil {
		return err
	}
	defer s.hub.Publish(Topic)
	return tx.Commit()
}

// taste is what one person made of their Lists page.
type taste struct {
	Order   []Placed          `json:"order"`
	Choices map[string]Choice `json:"choices"`
}

type Placed struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}

func (s *Service) taste(ctx context.Context, user string) (taste, error) {
	t := taste{}
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT lists FROM users WHERE id=?", user).Scan(&v)
	if err == nil && v != "" {
		err = json.Unmarshal([]byte(v), &t)
	}
	if t.Choices == nil {
		t.Choices = map[string]Choice{}
	}
	return t, err
}

func (s *Service) saveTaste(ctx context.Context, user string, t taste) error {
	b, _ := json.Marshal(t)
	_, err := s.db.ExecContext(ctx, "UPDATE users SET lists=? WHERE id=?", string(b), user)
	return err
}

// Mine is a list as one person has it.
type Mine struct {
	List
	On     bool   `json:"on"`
	Choice Choice `json:"choice"`
	Own    bool   `json:"own,omitempty"` // it comes from their own account
	By     string `json:"by,omitempty"`  // whose it is there, if it isn't theirs
}

type Overview struct {
	Lists   []Mine `json:"lists"`
	Ready   bool   `json:"ready"`             // the shared lists have somewhere to come from
	Titles  bool   `json:"titles"`            // there's somewhere to get posters and details from
	Linked  bool   `json:"linked"`            // this person connected an account of their own
	Trouble string `json:"trouble,omitempty"` // with that account
	Rights
}

// Rights say what the button of a title can do for someone.
type Rights struct {
	May     string `json:"may"`     // add, request, or nothing
	Approve bool   `json:"approve"` // other people's requests
	Left    int    `json:"left"`    // how many more they can request this week, or -1 for any number
	Until   int64  `json:"until"`   // when they can request again, if that's none
}

func (s *Service) rights(ctx context.Context, u *auth.User) (r Rights, err error) {
	r.Approve, r.Left = u.Can(auth.ApproveRequests), -1
	switch {
	case u.Can(auth.ManageLibrary):
		r.May = "add"
	case u.Can(auth.CreateRequests):
		r.May = "request"
		r.Left, r.Until, err = s.req.Room(ctx, u)
	}
	return
}

const own = "own-"

// Overview gives someone's lists in their order. What's new comes after what they know, but before their
// own lists, which start turned off.
func (s *Service) Overview(ctx context.Context, u *auth.User) (*Overview, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	t, err := s.taste(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	src, err := s.source(ctx)
	if err != nil {
		return nil, err
	}
	meta, err := s.showcase(ctx)
	if err != nil {
		return nil, err
	}
	o := &Overview{Lists: []Mine{}, Ready: src != nil, Titles: meta != nil}
	if o.Rights, err = s.rights(ctx, u); err != nil {
		return nil, err
	}
	var there []Mine
	if src != nil {
		for _, l := range all {
			if !slices.Contains(set.Off, l.ID) {
				there = append(there, Mine{List: l, On: true, Choice: l.settle(t.Choices[l.ID])})
			}
		}
	}
	mine, linked, trouble, err := s.ownLists(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	o.Linked, o.Trouble = linked, trouble
	for _, l := range mine {
		there = append(there, Mine{List: List{ID: own + strconv.Itoa(l.ID), Name: l.Name, Toggles: []Toggle{}}, Choice: Choice{}, Own: true, By: l.By})
	}
	for _, p := range t.Order {
		if n := slices.IndexFunc(there, func(m Mine) bool { return m.ID == p.ID }); n >= 0 {
			there[n].On = p.On
			o.Lists = append(o.Lists, there[n])
			there = slices.Delete(there, n, n+1)
		}
	}
	o.Lists = append(o.Lists, there...)
	return o, nil
}

// SaveOrder keeps the order someone gave their lists, and which they turned off.
func (s *Service) SaveOrder(ctx context.Context, u *auth.User, order []Placed) error {
	t, err := s.taste(ctx, u.ID)
	if err != nil {
		return err
	}
	t.Order = []Placed{}
	for _, p := range order {
		if len(t.Order) < 500 && len(p.ID) < 40 && !slices.ContainsFunc(t.Order, func(x Placed) bool { return x.ID == p.ID }) {
			t.Order = append(t.Order, p)
		}
	}
	return s.saveTaste(ctx, u.ID, t)
}

// Choose keeps what someone picked for a list, for the next time too.
func (s *Service) Choose(ctx context.Context, u *auth.User, id string, c Choice) error {
	l := known(id)
	if l == nil {
		return library.ErrNotFound
	}
	t, err := s.taste(ctx, u.ID)
	if err != nil {
		return err
	}
	t.Choices[id] = l.settle(c)
	return s.saveTaste(ctx, u.ID, t)
}

// Titles is what's on a list right now.
type Titles struct {
	Items   []*Title `json:"items"`
	At      int64    `json:"at"`                // when the list was read
	Trouble string   `json:"trouble,omitempty"` // why it couldn't be read again
}

func (s *Service) Titles(ctx context.Context, u *auth.User, id string) (*Titles, error) {
	if num, ok := strings.CutPrefix(id, own); ok {
		return s.ownTitles(ctx, u, num)
	}
	l := known(id)
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if l == nil || slices.Contains(set.Off, id) {
		return nil, library.ErrNotFound
	}
	t, err := s.taste(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	src, err := s.source(ctx)
	if err != nil {
		return nil, err
	}
	if src == nil {
		return nil, &library.Stop{Message: noSource}
	}
	c := l.settle(t.Choices[id])
	var items []adapter.Listed
	at, trouble, err := s.copy(ctx, l.key(c), stale, &items, func(ctx context.Context) (any, error) { return l.read(ctx, src, l.Kind, c) })
	if err != nil {
		return nil, err
	}
	return s.show(ctx, u, items, at, trouble)
}

func (s *Service) show(ctx context.Context, u *auth.User, items []adapter.Listed, at int64, trouble string) (*Titles, error) {
	out := &Titles{Items: []*Title{}, At: at, Trouble: trouble}
	for _, x := range items {
		out.Items = append(out.Items, &Title{Listed: x})
	}
	if err := s.dress(ctx, out.Items); err != nil {
		return nil, err
	}
	return out, s.mark(ctx, u, out.Items)
}

// ownLists gives the names of someone's lists on the account they connected.
func (s *Service) ownLists(ctx context.Context, user string) (list []adapter.OwnList, linked bool, trouble string, err error) {
	src, err := s.Own(ctx, user)
	if err != nil || src == nil {
		return nil, false, "", err
	}
	_, trouble, err = s.copy(ctx, own+user, fresh, &list, func(ctx context.Context) (any, error) { return src.Own(ctx) })
	return list, true, trouble, err
}

func (s *Service) ownTitles(ctx context.Context, u *auth.User, num string) (*Titles, error) {
	n, err := strconv.Atoi(num)
	if err != nil {
		return nil, library.ErrNotFound
	}
	src, err := s.Own(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	list, _, _, err := s.ownLists(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if src == nil || !slices.ContainsFunc(list, func(x adapter.OwnList) bool { return x.ID == n }) {
		return nil, library.ErrNotFound
	}
	var items []adapter.Listed
	at, trouble, err := s.copy(ctx, own+u.ID+"|"+num, fresh, &items, func(ctx context.Context) (any, error) { return src.Items(ctx, n) })
	if err != nil {
		return nil, err
	}
	return s.show(ctx, u, items, at, trouble)
}

func explain(err error) string {
	var o *remote.Outage
	if errors.As(err, &o) {
		return o.Message
	}
	return "The list couldn't be read."
}

// copy gives what Cachearr keeps of a list, and reads it first if that's older than it may be.
func (s *Service) copy(ctx context.Context, key string, old time.Duration, out any, load func(context.Context) (any, error)) (at int64, trouble string, err error) {
	now := s.Now()
	read := func() (tried, used int64, err error) {
		var b string
		err = s.db.QueryRowContext(ctx, "SELECT items,at,tried,used,trouble FROM list_copies WHERE key=?", key).Scan(&b, &at, &tried, &used, &trouble)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, 0, nil
		}
		if err == nil {
			err = json.Unmarshal([]byte(b), out)
		}
		return
	}
	good := func(tried int64) bool {
		return at > now.Add(-old).Unix() || trouble != "" && tried > now.Add(-again).Unix()
	}
	tried, used, err := read()
	if err != nil {
		return 0, "", err
	}
	if good(tried) {
		if used < now.Add(-time.Hour).Unix() {
			_, err = s.db.ExecContext(ctx, "UPDATE list_copies SET used=? WHERE key=?", now.Unix(), key)
		}
		return at, trouble, err
	}
	defer s.lock(key)()
	if tried, _, err = read(); err != nil || good(tried) { // someone else got it meanwhile
		return at, trouble, err
	}
	if err := s.load(ctx, key, now, load); err != nil {
		return 0, "", err
	}
	_, _, err = read()
	return at, trouble, err
}

// load reads a list and keeps it. If that fails, the copy from before stays, with what went wrong.
func (s *Service) load(ctx context.Context, key string, now time.Time, read func(context.Context) (any, error)) error {
	x, err := read(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		s.log.Warn("a list couldn't be read", "list", strings.SplitN(key, "|", 2)[0], "error", err)
		_, err = s.db.ExecContext(ctx, "INSERT INTO list_copies(key,tried,used,trouble) VALUES(?1,?2,?2,?3) ON CONFLICT(key) DO UPDATE SET tried=?2,trouble=?3", key, now.Unix(), explain(err))
		return err
	}
	b, err := json.Marshal(x)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO list_copies(key,items,at,tried,used) VALUES(?1,?2,?3,?3,?3) ON CONFLICT(key) DO UPDATE SET items=?2,at=?3,tried=?3,trouble=''", key, string(b), now.Unix())
	return err
}

// refresh reads the shared lists again that people look at, and looks for collections.
func (s *Service) refresh(ctx context.Context, now bool) error {
	src, err := s.source(ctx)
	if err != nil {
		return err
	}
	at := s.Now()
	if _, err := s.db.ExecContext(ctx, "DELETE FROM list_copies WHERE used<?", at.Add(-2*unused).Unix()); err != nil {
		return err
	}
	read, bad := 0, ""
	if src != nil {
		set, err := s.Settings(ctx)
		if err != nil {
			return err
		}
		due := at.Add(-fresh + turn/2)
		if now {
			due = at.Add(-again)
		}
		keys, err := s.keys(ctx, "SELECT key FROM list_copies WHERE at<=? AND used>=?", due.Unix(), at.Add(-unused).Unix())
		if err != nil {
			return err
		}
		for _, l := range all {
			if slices.Contains(set.Off, l.ID) {
				continue
			}
			for c := range l.choices() {
				key := l.key(c)
				if !slices.Contains(keys, key) || bad != "" {
					continue
				}
				unlock := s.lock(key)
				err := s.load(ctx, key, at, func(ctx context.Context) (any, error) {
					x, err := l.read(ctx, src, l.Kind, c)
					if err != nil {
						bad = explain(err)
					}
					return x, err
				})
				unlock()
				if err != nil {
					return err
				}
				if bad == "" {
					read++
				}
			}
		}
	}
	found, err := s.gather(ctx, src)
	if err != nil {
		return err
	}
	if read+found > 0 || bad != "" {
		s.hub.Publish(Topic)
	}
	switch {
	case bad != "":
		jobs.Trouble(ctx, bad, "/settings/services/metadata")
	case read+found == 0:
		if !now {
			jobs.Quiet(ctx)
		} else {
			jobs.Say(ctx, "Nothing was due")
		}
	default:
		jobs.Say(ctx, fmt.Sprintf("%d %s and %d %s read", read, plural(read, "list"), found, plural(found, "collection")))
	}
	return nil
}

func plural(n int, w string) string {
	if n == 1 {
		return w
	}
	return w + "s"
}

// choices goes through every combination of a list's options.
func (l *List) choices() func(func(Choice) bool) {
	return func(yield func(Choice) bool) {
		var walk func(n int, c Choice) bool
		walk = func(n int, c Choice) bool {
			if n == len(l.Toggles) {
				return yield(l.settle(c))
			}
			for _, o := range l.Toggles[n].Options {
				c[l.Toggles[n].ID] = o.Value
				if !walk(n+1, c) {
					return false
				}
			}
			return true
		}
		walk(0, Choice{})
	}
}

func (s *Service) keys(ctx context.Context, q string, args ...any) ([]string, error) {
	var out []string
	err := s.rows(ctx, func(r *sql.Rows) error {
		var k string
		err := r.Scan(&k)
		out = append(out, k)
		return err
	}, q, args...)
	return out, err
}

func (s *Service) rows(ctx context.Context, f func(*sql.Rows) error, q string, args ...any) error {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
