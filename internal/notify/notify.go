// Package notify tells people what happened. It reads the history, so nothing else has to know
// about it, and groups what happens close together into one message.
package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
	"cachearr/internal/live"
	"cachearr/internal/remote"
	"cachearr/internal/secret"
)

const (
	gather = 2 * time.Minute // how long the first piece of news waits for others
	stale  = 24 * time.Hour  // older events are history, not news
	lines  = 15              // at most, in one message
)

type Service struct {
	db    *sql.DB
	box   *secret.Box
	reg   *adapter.Registry
	conn  *integrations.Service
	users *auth.Service
	hub   *live.Hub
	log   *slog.Logger
	Now   func() time.Time

	mu     sync.Mutex
	tested map[string]time.Time // when each person last sent themselves a test, each way
}

func New(db *sql.DB, box *secret.Box, reg *adapter.Registry, conn *integrations.Service, users *auth.Service, hub *live.Hub, log *slog.Logger) *Service {
	return &Service{db: db, box: box, reg: reg, conn: conn, users: users, hub: hub, log: log, Now: time.Now, tested: map[string]time.Time{}}
}

// Options say what one channel or person gets, and when. Times are HH:MM in the server's time zone.
type Options struct {
	Events []string `json:"events"`
	Quiet  bool     `json:"quiet"`
	From   string   `json:"from"`
	To     string   `json:"to"`
	Digest bool     `json:"digest"` // everything once a day
	At     string   `json:"at"`
}

func usual(kinds []Kind) Options {
	o := Options{Events: []string{}, From: "22:00", To: "07:00", At: "09:00"}
	for _, k := range kinds {
		if k.Usual {
			o.Events = append(o.Events, k.ID)
		}
	}
	return o
}

func load(saved string, kinds []Kind) Options {
	o := usual(kinds)
	if saved != "" {
		var x Options
		if json.Unmarshal([]byte(saved), &x) == nil {
			return x
		}
	}
	return o
}

func (o *Options) check(kinds []Kind) error {
	bad := integrations.FieldErrors{}
	for _, t := range []struct{ key, v string }{{"from", o.From}, {"to", o.To}, {"at", o.At}} {
		if _, err := time.Parse("15:04", t.v); err != nil || len(t.v) != 5 {
			bad[t.key] = "Enter a time."
		}
	}
	if o.Quiet && bad["from"] == "" && bad["to"] == "" && o.From == o.To {
		bad["to"] = "Quiet hours need to end at another time than they start."
	}
	if len(bad) > 0 {
		return bad
	}
	keep := []string{}
	for _, k := range kinds {
		if slices.Contains(o.Events, k.ID) {
			keep = append(keep, k.ID)
		}
	}
	o.Events = keep
	return nil
}

// next returns the first moment at or after t with that clock time.
func next(t time.Time, clock string) time.Time {
	c, err := time.Parse("15:04", clock)
	if err != nil {
		return t
	}
	at := time.Date(t.Year(), t.Month(), t.Day(), c.Hour(), c.Minute(), 0, 0, t.Location())
	if at.Before(t) {
		at = time.Date(t.Year(), t.Month(), t.Day()+1, c.Hour(), c.Minute(), 0, 0, t.Location())
	}
	return at
}

// allowed moves t to the end of quiet hours if it's within them.
func (o *Options) allowed(t time.Time) time.Time {
	if !o.Quiet || o.Digest {
		return t
	}
	now, in := t.Format("15:04"), false
	if o.From < o.To {
		in = now >= o.From && now < o.To
	} else {
		in = now >= o.From || now < o.To
	}
	if in {
		return next(t, o.To)
	}
	return t
}

func (o *Options) due(now time.Time) time.Time {
	if o.Digest {
		return next(now.Add(time.Second), o.At) // what misses today's goes in tomorrow's
	}
	return o.allowed(now.Add(gather))
}

// Run looks for news until the app stops.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		if err := s.Round(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("notifications", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Round reads what's new and sends what's due.
func (s *Service) Round(ctx context.Context) error {
	for {
		more, err := s.collect(ctx)
		if err != nil {
			return err
		}
		if !more {
			return s.deliver(ctx)
		}
	}
}

type target struct {
	service, user, way string // way is empty for a channel
	opts               Options
	kinds              []string // those the person may know about
}

// targets lists every channel and person that wants news.
func (s *Service) targets(ctx context.Context) ([]target, error) {
	ready, err := s.conn.Ready(ctx, adapter.Notifier)
	if err != nil {
		return nil, err
	}
	var out []target
	mailer := ""
	for _, r := range ready {
		m, ok := r.Service.(adapter.Mailer)
		if ok && mailer == "" {
			mailer = r.ID
		}
		if ok && !m.Shared() {
			continue
		}
		o, err := s.options(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, target{service: r.ID, opts: o, kinds: ids(shared)})
	}
	people, err := s.people(ctx)
	if err != nil {
		return nil, err
	}
	ways, err := s.ways(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		if p.Disabled {
			continue
		}
		k := kindsFor(&p.User)
		t := target{user: p.ID, opts: load(p.notices, k), kinds: ids(k)}
		if w := find(ways[p.ID], email); mailer != "" && p.Email != "" && (w == nil || w.Enabled) {
			t.service, t.way = mailer, email
			out = append(out, t)
		}
		for _, w := range ways[p.ID] {
			if w.Type != email && w.Enabled {
				t.service, t.way = "", w.Type
				out = append(out, t)
			}
		}
	}
	return out, nil
}

func ids(kinds []Kind) []string {
	out := make([]string, len(kinds))
	for n, k := range kinds {
		out[n] = k.ID
	}
	return out
}

func kindsFor(u *auth.User) []Kind {
	out := []Kind{}
	for _, k := range slices.Concat(personal, shared) {
		if u.Can(k.need) {
			// The library's news would fill an inbox, so people choose that themselves.
			k.Usual = k.Usual && (strings.HasPrefix(k.ID, mine) || k.ID == "requested")
			out = append(out, k)
		}
	}
	return out
}

type human struct {
	auth.User
	notices string
}

func (s *Service) people(ctx context.Context) ([]human, error) {
	list, err := s.users.List(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := s.users.Roles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]human, len(list))
	for n, u := range list {
		for _, r := range roles {
			if r.ID == u.Role {
				u.Permissions = r.Permissions
			}
		}
		out[n].User = u
		if err := s.db.QueryRowContext(ctx, "SELECT notices FROM users WHERE id=?", u.ID).Scan(&out[n].notices); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) options(ctx context.Context, id string) (Options, error) {
	var saved string
	err := s.db.QueryRowContext(ctx, "SELECT options FROM channels WHERE integration_id=?", id).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return load(saved, shared), err
}

// collect reads a batch of new events and queues the news in them. It returns true if there may be more.
func (s *Service) collect(ctx context.Context) (bool, error) {
	var from, last int64
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key='notify.cursor'),0),COALESCE((SELECT MAX(id) FROM events),0)").Scan(&from, &last); err != nil || last <= from {
		return false, err
	}
	to, err := s.targets(ctx)
	if err != nil {
		return false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	const batch = 500
	rows, err := tx.QueryContext(ctx, "SELECT id,at,actor,action,subject,detail,ref,part,actor_name,subject_name FROM events WHERE id>? ORDER BY id LIMIT ?", from, batch)
	if err != nil {
		return false, err
	}
	now := s.Now()
	var list []event
	count := 0
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.id, &e.at, &e.actor, &e.action, &e.subject, &e.detail, &e.ref, &e.part, &e.actorName, &e.subjectName); err != nil {
			rows.Close()
			return false, err
		}
		from = e.id
		count++
		if e.at > now.Add(-stale).Unix() {
			list = append(list, e)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return false, err
	}
	fresh := false
	for _, e := range list {
		news, err := s.read(ctx, tx, e) // even with no one to tell, so later news isn't about the past
		if err != nil {
			return false, err
		}
		for _, i := range news {
			fresh = true
			if _, err := tx.ExecContext(ctx, "INSERT INTO news(event_id,user_id,kind,title,text,link,at,by) VALUES(?,NULLIF(?,''),?,?,?,?,?,?)", e.id, i.user, i.kind, i.title, i.text, i.path, e.at, i.by); err != nil {
				return false, err
			}
			if i.doer != "" { // people know what they did themselves
				if _, err := tx.ExecContext(ctx, "INSERT INTO news_read SELECT id,(SELECT MAX(id) FROM news) FROM users WHERE username=?", i.doer); err != nil {
					return false, err
				}
			}
			for _, t := range to {
				by := i.by
				if i.user == "" && !slices.Contains(t.kinds, "requested") {
					by = "" // who asked for what is for those who handle requests
				}
				if i.user != "" && i.user != t.user || !slices.Contains(t.opts.Events, i.kind) || !slices.Contains(t.kinds, i.kind) {
					continue
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO notices(integration_id,user_id,way,kind,title,text,link,at,send_at,by) VALUES(NULLIF(?,''),NULLIF(?,''),?,?,?,?,?,?,?,?)",
					t.service, t.user, t.way, i.kind, i.title, i.text, i.path, e.at, t.opts.due(now).Unix(), by); err != nil {
					return false, err
				}
			}
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('notify.cursor',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", strconv.FormatInt(from, 10)); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if fresh {
		s.hub.Publish(InboxTopic)
	}
	return count == batch, nil
}

type notice struct {
	id                      int64
	kind, title, text, path string
	by                      string
	tries                   int
}

type dest struct{ service, user, way string }

// deliver sends everything that's due, each service on its own so a slow one holds up no other.
func (s *Service) deliver(ctx context.Context) error {
	now := s.Now()
	if _, err := s.db.ExecContext(ctx, `DELETE FROM notices WHERE at<? OR integration_id IN (SELECT id FROM integrations WHERE enabled=0) OR user_id IN (SELECT id FROM users WHERE disabled=1)
		OR way='email' AND (user_id IN (SELECT id FROM users WHERE email='') OR user_id IN (SELECT user_id FROM ways WHERE type='email' AND enabled=0))
		OR way NOT IN ('','email') AND NOT EXISTS(SELECT 1 FROM ways w WHERE w.user_id=notices.user_id AND w.type=notices.way AND w.enabled=1)`, now.Add(-3*stale).Unix()); err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT COALESCE(integration_id,''),COALESCE(user_id,''),way FROM notices WHERE send_at<=?", now.Unix())
	if err != nil {
		return err
	}
	due := map[string][]dest{}
	for rows.Next() {
		var d dest
		if err := rows.Scan(&d.service, &d.user, &d.way); err != nil {
			rows.Close()
			return err
		}
		due[d.service+"/"+d.way] = append(due[d.service+"/"+d.way], d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(due) == 0 {
		return err
	}
	ready, err := s.conn.Ready(ctx, adapter.Notifier)
	if err != nil {
		return err
	}
	channels := map[string]adapter.NotifierService{}
	for _, r := range ready {
		if svc, ok := r.Service.(adapter.NotifierService); ok {
			channels[r.ID] = svc
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var all error
	for _, list := range due {
		wg.Go(func() {
			for _, d := range list {
				if d.way == "" && channels[d.service] == nil {
					continue // it may work again later
				}
				if err := s.pass(ctx, d, channels[d.service]); err != nil {
					mu.Lock()
					all = errors.Join(all, err)
					mu.Unlock()
					return
				}
			}
		})
	}
	wg.Wait()
	s.hub.Publish(InboxTopic) // less is waiting now
	return all
}

// pass sends one channel or person everything waiting for them, as one message.
func (s *Service) pass(ctx context.Context, d dest, svc adapter.NotifierService) error {
	now := s.Now()
	var o Options
	if d.user == "" {
		var err error
		if o, err = s.options(ctx, d.service); err != nil {
			return err
		}
	} else {
		var saved string
		if err := s.db.QueryRowContext(ctx, "SELECT notices FROM users WHERE id=?", d.user).Scan(&saved); err != nil {
			return err
		}
		o = load(saved, nil)
	}
	const theirs = " WHERE COALESCE(integration_id,'')=? AND COALESCE(user_id,'')=? AND way=?"
	if at := o.allowed(now); at.After(now) { // quiet hours began while it waited
		_, err := s.db.ExecContext(ctx, "UPDATE notices SET send_at=?"+theirs, at.Unix(), d.service, d.user, d.way)
		return err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,kind,title,text,link,tries,by FROM notices"+theirs+" ORDER BY id", d.service, d.user, d.way)
	if err != nil {
		return err
	}
	var list []notice
	tries := 0
	for rows.Next() {
		var x notice
		if err := rows.Scan(&x.id, &x.kind, &x.title, &x.text, &x.path, &x.tries, &x.by); err != nil {
			rows.Close()
			return err
		}
		tries = max(tries, x.tries)
		list = append(list, x)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || len(list) == 0 {
		return err
	}
	address, err := s.Address(ctx)
	if err != nil {
		return err
	}
	m := compose(list, address, now)
	each, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	if d.user == "" {
		err = svc.Send(each, m)
	} else {
		var send func(context.Context, adapter.Message) error
		if send, err = s.openWay(each, d.user, d.way); err == nil {
			err = send(each, m)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	last := list[len(list)-1].id
	trouble, sent := "", now.Unix()
	if err != nil {
		trouble, sent = explain(err), 0
		if _, err := s.db.ExecContext(ctx, "UPDATE notices SET tries=?,send_at=?"+theirs+" AND id<=?", tries+1, now.Add(min(time.Hour, time.Minute<<min(tries, 6))).Unix(), d.service, d.user, d.way, last); err != nil {
			return err
		}
	} else if _, err := s.db.ExecContext(ctx, "DELETE FROM notices"+theirs+" AND id<=?", d.service, d.user, d.way, last); err != nil {
		return err
	}
	if d.user != "" {
		err = nil          // it's kept as trouble, and tried again later
		if trouble != "" { // the address may be the problem, which isn't the service's fault
			s.log.Warn("couldn't send a personal notification", "way", d.way, "reason", trouble)
		} else if d.way == email {
			err = s.note(ctx, d.service, "", sent)
		}
		return errors.Join(err, s.noteWay(ctx, d.user, d.way, trouble, sent))
	}
	return s.note(ctx, d.service, trouble, sent)
}

func explain(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Message
	}
	var o *remote.Outage
	if errors.As(err, &o) {
		return o.Message
	}
	return "It couldn't be sent."
}

// note keeps how the last try went, for the Services page.
func (s *Service) note(ctx context.Context, service, trouble string, sent int64) error {
	defer s.hub.Publish(integrations.Topic)
	_, err := s.db.ExecContext(ctx, `INSERT INTO channels(integration_id,trouble,sent_at) SELECT id,?2,?3 FROM integrations WHERE id=?1
		ON CONFLICT DO UPDATE SET trouble=excluded.trouble, sent_at=CASE WHEN excluded.sent_at=0 THEN sent_at ELSE excluded.sent_at END`, service, trouble, sent)
	return err
}

// compose makes one message out of everything waiting. News of the same kind about the same title
// becomes one line.
func compose(list []notice, address string, now time.Time) adapter.Message {
	type line struct {
		notice
		count int
	}
	var all []*line
	m := adapter.Message{At: now, Events: []string{}}
	path := list[0].path
	for _, x := range list {
		if !slices.Contains(m.Events, x.kind) {
			m.Events = append(m.Events, x.kind)
		}
		if x.path != path { // the show, if it's about more than one of its episodes
			a, _, _ := strings.Cut(path, "?")
			if b, _, _ := strings.Cut(x.path, "?"); a == b {
				path = a
			} else {
				path = "/"
			}
		}
		if n := slices.IndexFunc(all, func(l *line) bool { return l.title == x.title }); n >= 0 {
			if all[n].kind == x.kind { // otherwise it's the same news, as someone's request and as the library's
				all[n].count++
				all[n].text, all[n].by = x.text, x.by
			}
		} else {
			all = append(all, &line{x, 1})
		}
	}
	if address != "" {
		m.Link = address + path
	}
	if len(all) == 1 {
		m.Title, m.Text = all[0].title, all[0].text
		if n := all[0].count; n > 1 {
			m.Text = strings.TrimSpace(fmt.Sprintf("%d updates. The latest: %s", n, m.Text))
		}
		if by := all[0].by; by != "" {
			m.Text = strings.TrimSpace(m.Text + "\n" + by + ".")
		}
		return m
	}
	m.Title = fmt.Sprintf("%d updates from Cachearr", len(all))
	var out []string
	for n, l := range all {
		if n == lines {
			out = append(out, fmt.Sprintf("And %d more.", len(all)-lines))
			break
		}
		text := l.title
		if l.by != "" {
			text += ", " + strings.ToLower(l.by[:1]) + l.by[1:]
		}
		if l.count > 1 {
			text += fmt.Sprintf(" (%d updates)", l.count)
		}
		if l.kind == "requested" || strings.HasPrefix(l.kind, "service") || strings.HasSuffix(l.kind, "declined") || l.kind == "paused" || l.kind == "expiring" {
			text = strings.TrimSuffix(text+". "+l.text, ". ")
		}
		out = append(out, "• "+text)
	}
	m.Text = strings.Join(out, "\n")
	return m
}

// Address is where people open Cachearr, for links. Empty means no links.
func (s *Service) Address(ctx context.Context) (string, error) {
	var a string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='address'").Scan(&a)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return a, err
}

func (s *Service) SaveAddress(ctx context.Context, actor, a string) error {
	a = strings.TrimRight(strings.TrimSpace(a), "/")
	if a != "" {
		u, err := url.Parse(a)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(a) > 300 || strings.ContainsAny(a, "<>|\" ") {
			return integrations.FieldErrors{"address": "Enter a full address, such as https://cachearr.example.com."}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('address',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", a); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, "settings.address_changed", "", a); err != nil {
		return err
	}
	return tx.Commit()
}

type Channel struct {
	ID      string  `json:"id"`
	Options Options `json:"options"`
	Shared  bool    `json:"shared"` // false for email with only people's own addresses
	SentAt  int64   `json:"sentAt"`
	Trouble string  `json:"trouble"`
	Waiting int     `json:"waiting"`
	NextAt  int64   `json:"nextAt"` // when the first of those is sent
}

type Page struct {
	Kinds    []Kind    `json:"kinds"`
	Channels []Channel `json:"channels"`
	Zone     string    `json:"zone"`
}

func (s *Service) zone() string {
	now := s.Now()
	name, _ := now.Zone()
	if l := now.Location().String(); l != "Local" {
		return l
	}
	return name
}

func (s *Service) Channels(ctx context.Context) (*Page, error) {
	p := &Page{Kinds: shared, Channels: []Channel{}, Zone: s.zone()}
	list, err := s.conn.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, i := range list {
		if i.Kind != adapter.Notifier {
			continue
		}
		c := Channel{ID: i.ID, Shared: i.Type != "email" || i.Settings["to"] != ""}
		if c.Options, err = s.options(ctx, i.ID); err != nil {
			return nil, err
		}
		if err := s.db.QueryRowContext(ctx, "SELECT COALESCE((SELECT sent_at FROM channels WHERE integration_id=?1),0),COALESCE((SELECT trouble FROM channels WHERE integration_id=?1),''),(SELECT COUNT(*) FROM notices WHERE integration_id=?1 AND user_id IS NULL),COALESCE((SELECT MIN(send_at) FROM notices WHERE integration_id=?1 AND user_id IS NULL),0)", i.ID).Scan(&c.SentAt, &c.Trouble, &c.Waiting, &c.NextAt); err != nil {
			return nil, err
		}
		p.Channels = append(p.Channels, c)
	}
	return p, nil
}

// channel finds a notification service by its id.
func (s *Service) channel(ctx context.Context, id string) (*integrations.Integration, error) {
	i, err := s.conn.Get(ctx, id)
	if err == nil && i.Kind != adapter.Notifier {
		err = integrations.ErrNotFound
	}
	return i, err
}

func (s *Service) SaveChannel(ctx context.Context, actor, id string, o Options) error {
	i, err := s.channel(ctx, id)
	if err != nil {
		return err
	}
	if err := o.check(shared); err != nil {
		return err
	}
	b, _ := json.Marshal(o)
	if _, err := s.db.ExecContext(ctx, "INSERT INTO channels(integration_id,options) VALUES(?,?) ON CONFLICT DO UPDATE SET options=excluded.options", id, string(b)); err != nil {
		return err
	}
	return errors.Join(s.reschedule(ctx, id, "", o), events.Add(ctx, s.db, actor, "integration.notices_changed", i.Name, ""))
}

// reschedule applies new choices to what's already waiting.
func (s *Service) reschedule(ctx context.Context, service, user string, o Options) error {
	where, args := " WHERE tries=0 AND integration_id=? AND user_id IS NULL", []any{service}
	if user != "" {
		where, args = " WHERE tries=0 AND user_id=?", []any{user}
	}
	b, _ := json.Marshal(o.Events)
	if _, err := s.db.ExecContext(ctx, "DELETE FROM notices"+where+" AND kind NOT IN (SELECT value FROM json_each(?))", append(slices.Clone(args), string(b))...); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "UPDATE notices SET send_at=?"+where, append([]any{o.due(s.Now()).Unix()}, args...)...)
	return err
}

// Failure is why a test couldn't be sent.
type Failure struct{ Message string }

func (f *Failure) Error() string { return f.Message }

func (s *Service) sample(ctx context.Context) (adapter.Message, error) {
	a, err := s.Address(ctx)
	if a != "" {
		a += "/"
	}
	return adapter.Message{Title: "Cachearr can reach you", Text: "This is a test. Notifications will look like this.", Link: a, Events: []string{"test"}, At: s.Now()}, err
}

// Test sends a message now, whatever the hour.
func (s *Service) Test(ctx context.Context, id string) error {
	if _, err := s.channel(ctx, id); err != nil {
		return err
	}
	m, err := s.sample(ctx)
	if err != nil {
		return err
	}
	ready, err := s.conn.Ready(ctx, adapter.Notifier)
	if err != nil {
		return err
	}
	for _, r := range ready {
		if svc, ok := r.Service.(adapter.NotifierService); ok && r.ID == id {
			err := svc.Send(ctx, m)
			trouble, sent := "", s.Now().Unix()
			if err != nil {
				trouble, sent = explain(err), 0
			}
			if e := s.note(context.WithoutCancel(ctx), id, trouble, sent); e != nil {
				return e
			}
			if err != nil {
				return &Failure{trouble}
			}
			return nil
		}
	}
	return &Failure{"This service is turned off or its settings don't work."}
}

// Mine is what one person gets, and how.
type Mine struct {
	Kinds     []Kind  `json:"kinds"`
	Options   Options `json:"options"`
	Available bool    `json:"available"` // an email service is connected
	Zone      string  `json:"zone"`
	Email     *Way    `json:"email"`
	Ways      []*Way  `json:"ways"`
	Offers    []Offer `json:"offers"`
}

func (s *Service) mailer(ctx context.Context) (adapter.Mailer, error) {
	ready, err := s.conn.Ready(ctx, adapter.Notifier)
	for _, r := range ready {
		if m, ok := r.Service.(adapter.Mailer); ok {
			return m, nil
		}
	}
	return nil, err
}

func (s *Service) Mine(ctx context.Context, u *auth.User) (*Mine, error) {
	m, err := s.mailer(ctx)
	if err != nil {
		return nil, err
	}
	var saved string
	if err := s.db.QueryRowContext(ctx, "SELECT notices FROM users WHERE id=?", u.ID).Scan(&saved); err != nil {
		return nil, err
	}
	all, err := s.ways(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	k := kindsFor(u)
	x := &Mine{Kinds: k, Options: load(saved, k), Available: m != nil, Zone: s.zone(), Ways: []*Way{}, Email: &Way{Type: email, Name: "Email", Settings: adapter.Values{}, SecretsSet: []string{}, Enabled: true}}
	for _, w := range all[u.ID] {
		if w.Type == email {
			x.Email.Enabled, x.Email.Trouble, x.Email.SentAt = w.Enabled, w.Trouble, w.SentAt
		} else {
			x.Ways = append(x.Ways, w)
		}
	}
	for _, w := range append(slices.Clone(x.Ways), x.Email) {
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(MIN(send_at),0) FROM notices WHERE user_id=? AND way=?", u.ID, w.Type).Scan(&w.Waiting, &w.NextAt); err != nil {
			return nil, err
		}
	}
	x.Offers, err = s.offers(ctx)
	return x, err
}

func (s *Service) SaveMine(ctx context.Context, u *auth.User, o Options) error {
	if err := o.check(kindsFor(u)); err != nil {
		return err
	}
	b, _ := json.Marshal(o)
	if _, err := s.db.ExecContext(ctx, "UPDATE users SET notices=? WHERE id=?", string(b), u.ID); err != nil {
		return err
	}
	return s.reschedule(ctx, "", u.ID, o)
}
