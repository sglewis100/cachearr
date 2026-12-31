// Package notify tells people what happened. It reads the history, so nothing else has to know
// about it, and groups what happens close together into one message.
package notify

import (
	"cachearr/internal/timing"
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
	stale = 24 * time.Hour // older events are history, not news
	lines = 15             // at most, in one message
)

type Service struct {
	Timing *timing.Timing
	db     *sql.DB
	box    *secret.Box
	own    *adapter.Registry // what people can add for themselves
	conn   *integrations.Service
	users  *auth.Service
	hub    *live.Hub
	log    *slog.Logger
	Now    func() time.Time

	mu     sync.Mutex
	tested map[string]time.Time // when each person last sent themselves a test, each way
}

func New(db *sql.DB, box *secret.Box, own *adapter.Registry, conn *integrations.Service, users *auth.Service, hub *live.Hub, log *slog.Logger) *Service {
	return &Service{db: db, box: box, own: own, conn: conn, users: users, hub: hub, log: log, Now: time.Now, tested: map[string]time.Time{}}
}

// Options say what someone gets one way, and when. Times are HH:MM in the server's time zone.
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

// due is when something that happens now is sent, once others had their time to join it.
func (o *Options) due(now time.Time, gather time.Duration) time.Time {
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
	service, user, way string // service is the mail server, for email
	opts               Options
	kinds              []string // those the person may know about
}

// targets lists everything that people get news by.
func (s *Service) targets(ctx context.Context) ([]target, error) {
	ready, err := s.conn.Ready(ctx, adapter.Notifier)
	if err != nil {
		return nil, err
	}
	mailer := ""
	for _, r := range ready {
		if _, ok := r.Service.(adapter.Mailer); ok && mailer == "" {
			mailer = r.ID
		}
	}
	people, err := s.people(ctx)
	if err != nil {
		return nil, err
	}
	ways, err := s.ways(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []target
	for _, p := range people {
		if p.Disabled {
			continue
		}
		k := kindsFor(&p)
		for _, w := range ways[p.ID] {
			t := target{user: p.ID, way: w.ID, opts: load(w.saved, k), kinds: ids(k)}
			if w.ID == email {
				if mailer == "" || p.Email == "" {
					continue
				}
				t.service = mailer
			} else if !open(w.Type, &p) {
				continue
			}
			if w.Enabled {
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

// people lists everyone with what their role allows now.
func (s *Service) people(ctx context.Context) ([]auth.User, error) {
	list, err := s.users.List(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := s.users.Roles(ctx)
	if err != nil {
		return nil, err
	}
	for n := range list {
		for _, r := range roles {
			if r.ID == list[n].Role {
				list[n].Permissions = r.Permissions
			}
		}
	}
	return list, nil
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
				by, text := i.by, i.text
				if i.kind == "ready" && !slices.Contains(t.kinds, "changed") {
					text = whichOnes(text)
				}
				if i.user == "" && !slices.Contains(t.kinds, "requested") {
					by = "" // who asked for what is for those who handle requests
				}
				if i.user != "" && i.user != t.user || !slices.Contains(t.opts.Events, i.kind) || !slices.Contains(t.kinds, i.kind) {
					continue
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO notices(integration_id,user_id,way,kind,title,text,link,at,send_at,by) VALUES(NULLIF(?,''),NULLIF(?,''),?,?,?,?,?,?,?,?)",
					t.service, t.user, t.way, i.kind, i.title, text, i.path, e.at, t.opts.due(now, s.Timing.For(timing.Gather)).Unix(), by); err != nil {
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
		OR way='email' AND (user_id IN (SELECT id FROM users WHERE email='') OR user_id IN (SELECT user_id FROM ways WHERE id='email' AND enabled=0))
		OR way<>'email' AND NOT EXISTS(SELECT 1 FROM ways w WHERE w.user_id=notices.user_id AND w.id=notices.way AND w.enabled=1)`, now.Add(-3*stale).Unix()); err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT COALESCE(integration_id,''),user_id,way FROM notices WHERE send_at<=? AND user_id IS NOT NULL", now.Unix())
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
	people, err := s.people(ctx)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var all error
	for _, list := range due {
		wg.Go(func() {
			for _, d := range list {
				n := slices.IndexFunc(people, func(u auth.User) bool { return u.ID == d.user })
				if n < 0 {
					continue
				}
				if err := s.pass(ctx, d, &people[n]); err != nil {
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

// pass sends a person everything waiting for them one way, as one message.
func (s *Service) pass(ctx context.Context, d dest, u *auth.User) error {
	now := s.Now()
	all, err := s.ways(ctx, u.ID)
	if err != nil {
		return err
	}
	w := find(all[u.ID], d.way)
	if w == nil {
		return nil // removed just now
	}
	o := load(w.saved, nil)
	const theirs = " WHERE COALESCE(integration_id,'')=? AND user_id=? AND way=?"
	if at := o.allowed(now); at.After(now) { // quiet hours began while it waited
		_, err := s.db.ExecContext(ctx, "UPDATE notices SET send_at=?"+theirs, at.Unix(), d.service, d.user, d.way)
		return err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,kind,title,text,link,tries,by FROM notices"+theirs+" ORDER BY id", d.service, d.user, d.way)
	if err != nil {
		return err
	}
	var list []notice
	tries, last, kinds := 0, int64(0), ids(kindsFor(u))
	for rows.Next() {
		var x notice
		if err := rows.Scan(&x.id, &x.kind, &x.title, &x.text, &x.path, &x.tries, &x.by); err != nil {
			rows.Close()
			return err
		}
		tries, last = max(tries, x.tries), x.id
		// Their role may have changed since it was written.
		if !slices.Contains(kinds, x.kind) {
			continue
		}
		if x.kind == "ready" && !slices.Contains(kinds, "changed") {
			x.text = whichOnes(x.text)
		}
		if !strings.HasPrefix(x.kind, mine) && !slices.Contains(kinds, "requested") {
			x.by = ""
		}
		list = append(list, x)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(list) == 0 {
		_, err := s.db.ExecContext(ctx, "DELETE FROM notices"+theirs+" AND id<=?", d.service, d.user, d.way, last)
		return err
	}
	address, err := s.Address(ctx)
	if err != nil {
		return err
	}
	m := compose(list, address, now)
	each, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	send, err := s.openWay(each, u, d.way)
	if err == nil {
		err = send(each, m)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	trouble, sent := "", now.Unix()
	if err != nil {
		trouble, sent = explain(err), 0
		if _, err := s.db.ExecContext(ctx, "UPDATE notices SET tries=?,send_at=?"+theirs+" AND id<=?", tries+1, now.Add(min(time.Hour, time.Minute<<min(tries, 6))).Unix(), d.service, d.user, d.way, last); err != nil {
			return err
		}
	} else if _, err := s.db.ExecContext(ctx, "DELETE FROM notices"+theirs+" AND id<=?", d.service, d.user, d.way, last); err != nil {
		return err
	}
	if trouble != "" { // it's kept, and tried again later
		s.log.Warn("couldn't send a notification", "way", w.Type, "reason", trouble)
	}
	return s.noteWay(ctx, d.user, d.way, trouble, sent)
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

func (s *Service) zone() string {
	now := s.Now()
	name, _ := now.Zone()
	if l := now.Location().String(); l != "Local" {
		return l
	}
	return name
}

// reschedule applies new choices to what's already waiting.
func (s *Service) reschedule(ctx context.Context, user, way string, o Options) error {
	const where = " WHERE tries=0 AND user_id=? AND way=?"
	b, _ := json.Marshal(o.Events)
	if _, err := s.db.ExecContext(ctx, "DELETE FROM notices"+where+" AND kind NOT IN (SELECT value FROM json_each(?))", user, way, string(b)); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "UPDATE notices SET send_at=?"+where, o.due(s.Now(), s.Timing.For(timing.Gather)).Unix(), user, way)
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
