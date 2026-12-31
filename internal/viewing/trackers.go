package viewing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/remote"
	"cachearr/internal/trackers"
)

const (
	batch   = 100 // titles sent at once
	batches = 10  // to one tracker in one go
	longest = 6 * time.Hour

	backlog   = "viewing.backlog"
	goOnAfter = 2 * time.Minute // when more waits than fits in one go
)

// Offer is a tracker people can connect.
type Offer struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Fields      []adapter.Field `json:"fields"`
	Code        bool            `json:"code"`             // it's connected by entering a code there
	Closed      string          `json:"closed,omitempty"` // why this person can't connect it now
}

// Tracker is one that someone connected.
type Tracker struct {
	Type       string         `json:"type"`
	Name       string         `json:"name"`
	Account    string         `json:"account"`
	Settings   adapter.Values `json:"settings"`
	SecretsSet []string       `json:"secretsSet"`
	Trouble    string         `json:"trouble"`
	SentAt     int64          `json:"sentAt"`
	Since      int64          `json:"since"`
	Waiting    int            `json:"waiting"`
	Unknown    int            `json:"unknown"` // titles it doesn't have
	Older      int            `json:"older"`   // finished before it was connected, and never sent
	Undated    int            `json:"undated"` // watched at a time nobody knows, and never sent
	NextAt     int64          `json:"nextAt"`  // when what waits goes on, or 0
	Resting    bool           `json:"resting"` // it allows no more until then

	user   string
	next   int64
	tries  int
	values adapter.Values
	broken bool
}

func owner(user, typ string) string { return "tracker:" + user + ":" + typ }

// HasSecrets reports whether anyone connected a tracker.
func HasSecrets(ctx context.Context, d *sql.DB) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM trackers").Scan(&n)
	return n > 0, err
}

// connected reads one person's trackers, or everyone's with an empty user.
func (s *Service) connected(ctx context.Context, user string) ([]*Tracker, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.user_id,t.type,t.account,t.secrets,t.since,t.trouble,t.sent_at,t.tries,t.next_at FROM trackers t JOIN users u ON u.id=t.user_id
		WHERE ?1='' AND u.disabled=0 OR t.user_id=?1 ORDER BY t.user_id,t.type`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Tracker{}
	for rows.Next() {
		t := &Tracker{Settings: adapter.Values{}, SecretsSet: []string{}, values: adapter.Values{}}
		var sealed []byte
		if err := rows.Scan(&t.user, &t.Type, &t.Account, &sealed, &t.Since, &t.Trouble, &t.SentAt, &t.tries, &t.next); err != nil {
			return nil, err
		}
		plain, err := s.box.Open(sealed, owner(t.user, t.Type))
		if err != nil {
			t.broken, t.Trouble = true, "The saved key can't be read. Enter it again."
		} else if err := json.Unmarshal(plain, &t.values); err != nil {
			return nil, err
		}
		t.Name = t.Type
		if d, ok := s.reg.Get(t.Type); ok {
			t.Name = d.Name
			for _, f := range d.Fields {
				if v := t.values[f.Key]; f.Type == adapter.Secret && v != "" {
					t.SecretsSet = append(t.SecretsSet, f.Key)
				} else if v != "" {
					t.Settings[f.Key] = v
				}
			}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// addresses are the ones that people who manage services use for a tracker. Others can use the same ones,
// but can't point Cachearr anywhere else.
func (s *Service) addresses(ctx context.Context, typ string) ([]string, error) {
	all, err := s.connected(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range all {
		at := t.values["url"]
		if t.Type != typ || at == "" || slices.Contains(out, at) {
			continue
		}
		u, err := s.users.User(ctx, t.user)
		if err != nil {
			return nil, err
		}
		if u.Can(auth.ManageIntegrations) {
			out = append(out, at)
		}
	}
	return out, nil
}

func (s *Service) offers(ctx context.Context, u *auth.User) ([]Offer, error) {
	out := []Offer{}
	for _, d := range s.reg.List() {
		o := Offer{Type: d.Type, Name: d.Name, Description: d.Description, Fields: []adapter.Field{}}
		svc, err := d.New(adapter.Values{})
		if err != nil {
			return nil, err
		}
		_, o.Code = svc.(trackers.Coder)
		for _, f := range d.Fields {
			if f.Type == adapter.URL && !u.Can(auth.ManageIntegrations) {
				list, err := s.addresses(ctx, d.Type)
				if err != nil {
					return nil, err
				}
				if len(list) == 0 {
					o.Closed = "Ask an admin to connect theirs first. Then you can use the same address."
				}
				f = adapter.Field{Key: f.Key, Label: f.Label, Type: adapter.Select, Required: true}
				for _, a := range list {
					f.Options = append(f.Options, adapter.Option{Value: a, Label: a})
				}
			}
			o.Fields = append(o.Fields, f)
		}
		out = append(out, o)
	}
	return out, nil
}

func (s *Service) open(typ string, v adapter.Values) (adapter.TrackerService, error) {
	d, ok := s.reg.Get(typ)
	if !ok {
		return nil, integrations.ErrNotFound
	}
	svc, err := d.New(v)
	if err != nil {
		return nil, &Failure{"These settings don't work."}
	}
	t, ok := svc.(adapter.TrackerService)
	if !ok {
		return nil, integrations.ErrNotFound
	}
	return t, nil
}

func (s *Service) mine(ctx context.Context, user, typ string) (*Tracker, error) {
	all, err := s.connected(ctx, user)
	if err != nil {
		return nil, err
	}
	if n := slices.IndexFunc(all, func(t *Tracker) bool { return t.Type == typ }); n >= 0 {
		return all[n], nil
	}
	return nil, nil
}

// Connect adds a tracker for someone, or changes theirs, once it has answered.
func (s *Service) Connect(ctx context.Context, u *auth.User, typ string, in adapter.Values) error {
	d, ok := s.reg.Get(typ)
	if !ok || len(d.Fields) == 0 {
		return integrations.ErrNotFound
	}
	old, err := s.mine(ctx, u.ID, typ)
	if err != nil {
		return err
	}
	v, moved := adapter.Values{}, false
	for k, x := range in {
		v[k] = strings.TrimSpace(x)
	}
	if old != nil {
		for _, f := range d.Fields {
			if x, given := v[f.Key]; given && f.Type == adapter.URL && trackers.Trim(x) != trackers.Trim(old.values[f.Key]) {
				moved = true // a saved key never goes somewhere else
			}
		}
		for _, f := range d.Fields {
			if v[f.Key] == "" && (f.Type != adapter.Secret || !moved) {
				v[f.Key] = old.values[f.Key]
			}
		}
	}
	v, bad := d.Validate(v)
	if len(bad) > 0 {
		return integrations.FieldErrors(bad)
	}
	if err := s.reaches(ctx, u, typ, v); err != nil {
		return err
	}
	return s.save(ctx, u, typ, v)
}

func (s *Service) reaches(ctx context.Context, u *auth.User, typ string, v adapter.Values) error {
	if v["url"] == "" || u.Can(auth.ManageIntegrations) {
		return nil
	}
	list, err := s.addresses(ctx, typ)
	if err != nil {
		return err
	}
	if !slices.Contains(list, v["url"]) {
		return &Failure{"Only the addresses that an admin uses can be used here. Ask an admin."}
	}
	return nil
}

// save tries a tracker and keeps it. What was sent to another account before doesn't count for this one.
func (s *Service) save(ctx context.Context, u *auth.User, typ string, v adapter.Values) error {
	svc, err := s.open(typ, v)
	if err != nil {
		return err
	}
	ask, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	account, err := svc.Account(ask)
	if err != nil {
		d, _ := s.reg.Get(typ)
		return &Failure{explain(err, d.Name)}
	}
	if x := svc.Renewed(); x != nil {
		v = x
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.mine(ctx, u.ID, typ)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if old != nil && (old.Account != account || trackers.Trim(old.values["url"]) != trackers.Trim(v["url"])) {
		if _, err := tx.ExecContext(ctx, "DELETE FROM trackers WHERE user_id=? AND type=?", u.ID, typ); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM tracker_sends WHERE user_id=? AND type=?", u.ID, typ); err != nil {
			return err
		}
	}
	plain, _ := json.Marshal(v)
	if _, err := tx.ExecContext(ctx, `INSERT INTO trackers(user_id,type,account,secrets,since) VALUES(?,?,?,?,?)
		ON CONFLICT DO UPDATE SET account=excluded.account,secrets=excluded.secrets,trouble='',tries=0,next_at=0`, u.ID, typ, account, s.box.Seal(plain, owner(u.ID, typ)), s.Now().Unix()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.hub.Publish(Topic)
	return s.soon(ctx)
}

// Disconnect forgets a tracker, its key, and what was sent there. Nothing changes at the tracker.
func (s *Service) Disconnect(ctx context.Context, u *auth.User, typ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, "DELETE FROM trackers WHERE user_id=? AND type=?", u.ID, typ)
	if err == nil {
		_, err = s.db.ExecContext(ctx, "DELETE FROM tracker_sends WHERE user_id=? AND type=?", u.ID, typ)
	}
	s.hub.Publish(Topic)
	return err
}

// Test asks a connected tracker whether it still answers, and sends what's waiting if it does.
func (s *Service) Test(ctx context.Context, u *auth.User, typ string) error {
	t, err := s.mine(ctx, u.ID, typ)
	if err != nil {
		return err
	}
	if t == nil {
		return integrations.ErrNotFound
	}
	if t.broken {
		return &Failure{t.Trouble}
	}
	if err := s.reaches(ctx, u, typ, t.values); err != nil {
		return err
	}
	return s.save(ctx, u, typ, t.values)
}

type asked struct {
	code        string
	until, next time.Time
	every       time.Duration
}

// Code is what someone has to enter at a tracker.
type Code struct {
	Code  string `json:"code"`
	Link  string `json:"link"`
	Until int64  `json:"until"`
	Every int64  `json:"every"` // how often to ask whether it's done, in seconds
}

func (s *Service) coder(typ string) (trackers.Coder, error) {
	svc, err := s.open(typ, adapter.Values{})
	if err != nil {
		return nil, err
	}
	c, ok := svc.(trackers.Coder)
	if !ok {
		return nil, integrations.ErrNotFound
	}
	return c, nil
}

func (s *Service) AskCode(ctx context.Context, u *auth.User, typ string) (*Code, error) {
	c, err := s.coder(typ)
	if err != nil {
		return nil, err
	}
	x, err := c.Ask(ctx)
	if err != nil {
		return nil, &Failure{explain(err, typ)}
	}
	now := s.Now()
	s.codes.Lock()
	s.asking[u.ID+typ] = asked{x.Code, now.Add(x.Ends), now.Add(x.Every), x.Every}
	s.codes.Unlock()
	return &Code{x.User, x.Link, now.Add(x.Ends).Unix(), int64(x.Every.Seconds())}, nil
}

// PollCode says whether someone entered their code, and connects the tracker if so.
func (s *Service) PollCode(ctx context.Context, u *auth.User, typ string) (bool, error) {
	c, err := s.coder(typ)
	if err != nil {
		return false, err
	}
	now, key := s.Now(), u.ID+typ
	s.codes.Lock()
	a, ok := s.asking[key]
	wait := ok && now.Before(a.next)
	if ok && !wait {
		a.next = now.Add(a.every)
		s.asking[key] = a
	}
	s.codes.Unlock()
	if !ok || now.After(a.until) {
		return false, &Failure{"The code is no longer valid. Get a new one."}
	}
	if wait {
		return false, nil
	}
	v, slower, err := c.Poll(ctx, a.code)
	if slower {
		a.every += 5 * time.Second
		a.next = now.Add(a.every)
	}
	s.codes.Lock()
	if v != nil {
		delete(s.asking, key)
	} else if slower {
		s.asking[key] = a
	}
	s.codes.Unlock()
	if err != nil {
		return false, &Failure{explain(err, typ)}
	}
	if v == nil {
		return false, nil
	}
	return true, s.save(ctx, u, typ, v)
}

// Those finished before a tracker was connected go there only when its owner says so. Trackers never get sports.
const older = "FROM viewings v WHERE v.user_id=?1 AND v.finished=1 AND v.removed=0 AND v.kind<>'sport' AND NOT EXISTS (SELECT 1 FROM tracker_sends s WHERE s.viewing_id=v.id AND s.type=?2)"

// SendOlder queues everything someone finished before they connected a tracker. It may have been there before,
// so each counts as tried, which makes trackers look first. What has no date goes along if undated is set.
func (s *Service) SendOlder(ctx context.Context, u *auth.User, typ string, undated bool) (int64, error) {
	t, err := s.mine(ctx, u.ID, typ)
	if err != nil {
		return 0, err
	}
	if t == nil {
		return 0, integrations.ErrNotFound
	}
	r, err := s.db.ExecContext(ctx, "INSERT INTO tracker_sends(user_id,type,viewing_id,state,tried,at) SELECT ?1,?2,v.id,'waiting',1,?3 "+older+" AND (v.at>0 OR ?4)", u.ID, typ, s.Now().Unix(), undated)
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, err
	}
	s.hub.Publish(Topic)
	return n, s.soon(ctx)
}

// goOn sends the rest of what was too much for one go. Media servers aren't asked for that.
func (s *Service) goOn(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sent, _, err := s.pass(ctx)
	if sent > 0 {
		s.hub.Publish(Topic)
	}
	return err
}

// next is when a tracker gets what waits for it.
func (s *Service) next(ctx context.Context, t *Tracker) (int64, error) {
	at, err := s.jobs.Next(ctx, job)
	if err != nil {
		return 0, err
	}
	rest, err := s.jobs.Next(ctx, backlog)
	if err != nil {
		return 0, err
	}
	if rest > 0 && (at == 0 || rest < at) {
		at = rest
	}
	if at = max(at, t.next); at <= s.Now().Unix() {
		return 0, nil // any moment
	}
	return at, nil
}

// pass sends what people finished to their trackers. It says how much was sent, and how much still waits.
func (s *Service) pass(ctx context.Context) (sent, waiting int, _ error) {
	now := s.Now().Unix()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO tracker_sends(user_id,type,viewing_id,state,at) SELECT t.user_id,t.type,v.id,'waiting',?1 FROM trackers t JOIN users u ON u.id=t.user_id AND u.tracking=1
		JOIN viewings v ON v.user_id=t.user_id AND v.finished=1 AND v.removed=0 AND v.kind<>'sport' AND v.at>=t.since WHERE NOT EXISTS (SELECT 1 FROM tracker_sends s WHERE s.viewing_id=v.id AND s.type=t.type)`, now); err != nil {
		return 0, 0, err
	}
	all, err := s.connected(ctx, "")
	if err != nil {
		return 0, 0, err
	}
	left := false
	for _, t := range all {
		if t.broken || t.next > now {
			continue
		}
		n, more, rest, err := s.send(ctx, t)
		sent += n
		left = left || more
		if ctx.Err() != nil {
			return sent, 0, ctx.Err()
		}
		if !rest.IsZero() { // nothing is wrong, it just allows no more for now
			_, err = s.db.ExecContext(ctx, "UPDATE trackers SET trouble='',tries=0,next_at=? WHERE user_id=? AND type=?", rest.Unix(), t.user, t.Type)
		} else if err != nil {
			t.tries++
			wait := min(s.every()*time.Duration(1<<min(t.tries-1, 6)), longest)
			var o *remote.Outage
			if !errors.As(err, &o) {
				s.log.Error("could not send to a tracker", "tracker", t.Name, "error", err)
			}
			_, err = s.db.ExecContext(ctx, "UPDATE trackers SET trouble=?,tries=?,next_at=? WHERE user_id=? AND type=?", explain(err, t.Name), t.tries, now+int64(wait.Seconds())-60, t.user, t.Type)
		} else if t.tries > 0 || t.Trouble != "" || t.next > 0 {
			_, err = s.db.ExecContext(ctx, "UPDATE trackers SET trouble='',tries=0,next_at=0 WHERE user_id=? AND type=?", t.user, t.Type)
		}
		if err != nil {
			return sent, 0, err
		}
	}
	if left {
		if err := s.jobs.Add(ctx, jobs.Job{Type: backlog, Key: backlog, Delay: goOnAfter}); err != nil {
			return sent, 0, err
		}
	}
	err = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM tracker_sends s JOIN viewings v ON v.id=s.viewing_id JOIN trackers t ON t.user_id=s.user_id AND t.type=s.type WHERE s.state='waiting' AND v.removed=0").Scan(&waiting)
	return sent, waiting, err
}

type due struct {
	id    string
	tried int
	kind  string
	adapter.Seen
}

func (s *Service) due(ctx context.Context, t *Tracker) ([]due, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT v.id,s.tried,v.kind,v.tmdb_id,v.season,v.number,v.at,COALESCE(e.tmdb,''),COALESCE(h.numbering,'') FROM tracker_sends s JOIN viewings v ON v.id=s.viewing_id
		LEFT JOIN shows h ON v.kind='episode' AND v.tmdb_id>0 AND h.tmdb_id=v.tmdb_id LEFT JOIN episodes e ON e.show_id=h.id AND e.season=v.season AND e.number=v.number
		WHERE s.user_id=? AND s.type=? AND s.state='waiting' AND v.removed=0 ORDER BY s.tried,v.at LIMIT ?`, t.user, t.Type, batch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []due
	for rows.Next() {
		var d due
		var there, order string
		if err := rows.Scan(&d.id, &d.tried, &d.kind, &d.TMDB, &d.Season, &d.Number, &d.At, &there, &order); err != nil {
			return nil, err
		}
		d.Episode, d.Again = d.kind == "episode", d.tried > 0
		if d.Episode && order != "" && order != adapter.ByTMDB { // the show follows TheTVDB, and trackers go by TMDB
			at, ok := number(there)
			if !ok {
				d.TMDB = 0
			}
			d.Season, d.Number = at[0], at[1]
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// send gives one tracker what waits for it. More says that this was all that fits in one go, and rest until
// when the tracker wants to be left alone, if it does.
func (s *Service) send(ctx context.Context, t *Tracker) (sent int, more bool, rest time.Time, _ error) {
	u, err := s.users.User(ctx, t.user)
	if err != nil {
		return 0, false, rest, err
	}
	if err := s.reaches(ctx, u, t.Type, t.values); err != nil {
		return 0, false, rest, err
	}
	svc, err := s.open(t.Type, t.values)
	if err != nil {
		return 0, false, rest, err
	}
	for range batches {
		list, err := s.due(ctx, t)
		if err != nil {
			return sent, false, rest, err
		}
		if len(list) == 0 {
			return sent, false, rest, nil
		}
		note := func(id, state, text string) error {
			_, err := s.db.ExecContext(ctx, "UPDATE tracker_sends SET state=?,text=?,at=? WHERE viewing_id=? AND type=?", state, text, s.Now().Unix(), id, t.Type)
			return err
		}
		var ready []due
		var seen []adapter.Seen
		for _, d := range list {
			if d.TMDB == 0 {
				if err := note(d.id, "unknown", "It has no number on TMDB, which "+t.Name+" needs."); err != nil {
					return sent, false, rest, err
				}
				continue
			}
			ready, seen = append(ready, d), append(seen, d.Seen)
			// Noted first: if Cachearr stops halfway, the next try knows that this one may have worked.
			if _, err := s.db.ExecContext(ctx, "UPDATE tracker_sends SET tried=tried+1 WHERE viewing_id=? AND type=?", d.id, t.Type); err != nil {
				return sent, false, rest, err
			}
		}
		if len(ready) == 0 {
			continue
		}
		answers, failed := svc.Send(ctx, seen)
		if v := svc.Renewed(); v != nil {
			plain, _ := json.Marshal(v)
			if _, err := s.db.ExecContext(context.WithoutCancel(ctx), "UPDATE trackers SET secrets=? WHERE user_id=? AND type=?", s.box.Seal(plain, owner(t.user, t.Type)), t.user, t.Type); err != nil {
				return sent, false, rest, err
			}
		}
		for i, a := range answers {
			state, text := "sent", ""
			if a != nil {
				state, text = "unknown", explain(a, t.Name)
				var no *adapter.Unlisted
				if errors.As(a, &no) {
					text = no.Message
				}
			} else {
				sent++
			}
			if err := note(ready[i].id, state, text); err != nil {
				return sent, false, rest, err
			}
		}
		if len(answers) > 0 {
			if _, err := s.db.ExecContext(ctx, "UPDATE trackers SET sent_at=? WHERE user_id=? AND type=?", s.Now().Unix(), t.user, t.Type); err != nil {
				return sent, false, rest, err
			}
		}
		if x, ok := svc.(interface{ Rest() time.Time }); ok {
			rest = x.Rest()
		}
		if failed != nil || !rest.IsZero() {
			return sent, false, rest, failed
		}
	}
	return sent, true, rest, nil
}

// Lister reads someone's own lists, where they connected a tracker that has them. It's nil for others.
func (s *Service) Lister(ctx context.Context, user string) (adapter.ListSource, error) {
	all, err := s.connected(ctx, user)
	if err != nil {
		return nil, err
	}
	for _, t := range all {
		if t.broken {
			continue
		}
		svc, err := s.open(t.Type, t.values)
		if err != nil {
			continue
		}
		if x, ok := svc.(interface{ Lists() adapter.ListSource }); ok {
			return x.Lists(), nil
		}
	}
	return nil, nil
}
