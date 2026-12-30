package notify

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/integrations"
)

// Everyone can add ntfy, whatever their role. So that nobody can point Cachearr at other machines
// on its network, it only ever reaches ntfy.sh or a server an admin connected. The others go to
// addresses of someone's own choosing, so they're for people who manage services.
var ownTypes = []string{"ntfy", addresses, "webhook", "apprise"}

const (
	email     = "email"     // a person's own address
	addresses = "addresses" // any others, by the same mail server
	most      = 20          // services a person can have
)

func open(typ string, u *auth.User) bool { return typ == "ntfy" || u.Can(auth.ManageIntegrations) }

// Offer is a service people can add for themselves.
type Offer struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Fields      []adapter.Field `json:"fields"`

	def    adapter.Definition
	shared []integrations.Filled // the ntfy servers an admin connected
	mail   adapter.Mailer
}

// Way is one way a person gets their notifications.
type Way struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Name       string         `json:"name"`
	Settings   adapter.Values `json:"settings"`
	SecretsSet []string       `json:"secretsSet"`
	Enabled    bool           `json:"enabled"`
	Options    Options        `json:"options"`
	Trouble    string         `json:"trouble"`
	SentAt     int64          `json:"sentAt"`
	Waiting    int            `json:"waiting"`
	NextAt     int64          `json:"nextAt"`

	saved  string // the options, as they were saved
	values adapter.Values
	broken error
}

func wayOwner(user, typ string) string { return "way:" + user + ":" + typ }

// HasSecrets reports whether anyone saved a service of their own.
func HasSecrets(ctx context.Context, d *sql.DB) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, "SELECT COUNT(*) FROM ways WHERE secrets IS NOT NULL").Scan(&n)
	return n > 0, err
}

func (s *Service) offers(ctx context.Context, u *auth.User) ([]Offer, error) {
	filled, err := s.conn.Filled(ctx, adapter.Notifier)
	if err != nil {
		return nil, err
	}
	out := []Offer{}
	for _, typ := range ownTypes {
		d, ok := s.own.Get(typ)
		if !ok || !open(typ, u) {
			continue
		}
		o := Offer{Type: typ, Name: d.Name, Description: d.Description}
		if typ == addresses {
			if o.mail, err = s.mailer(ctx); err != nil {
				return nil, err
			}
			if o.mail == nil {
				continue
			}
		}
		for _, f := range d.Fields {
			if typ == "ntfy" && f.Key == "url" {
				servers := []adapter.Option{{Value: "", Label: "ntfy.sh"}}
				for _, x := range filled {
					if x.Type == typ {
						o.shared = append(o.shared, x)
						servers = append(servers, adapter.Option{Value: x.ID, Label: x.Name})
					}
				}
				if len(servers) == 1 {
					continue // there's nothing to choose
				}
				f = adapter.Field{Key: "server", Label: "Server", Type: adapter.Select, Options: servers}
			}
			o.Fields = append(o.Fields, f)
		}
		d.Fields = o.Fields
		o.def = d
		out = append(out, o)
	}
	return out, nil
}

const publicNtfy = "https://ntfy.sh"

func offer(list []Offer, typ string) (Offer, bool) {
	n := slices.IndexFunc(list, func(o Offer) bool { return o.Type == typ })
	if n < 0 {
		return Offer{}, false
	}
	return list[n], true
}

// letters writes to addresses of someone's choosing.
type letters struct {
	adapter.Service
	mail adapter.Mailer
	to   string
}

func (l *letters) Send(ctx context.Context, m adapter.Message) error {
	return l.mail.SendTo(ctx, l.to, m)
}

// open turns someone's values into a service that can send.
func (o Offer) open(v adapter.Values) (adapter.NotifierService, error) {
	full := maps.Clone(v)
	delete(full, "server")
	if o.Type == "ntfy" {
		full["url"] = publicNtfy
		if v["server"] != "" {
			n := slices.IndexFunc(o.shared, func(f integrations.Filled) bool { return f.ID == v["server"] })
			if n < 0 {
				return nil, &Failure{"The " + o.Name + " server this used is no longer connected. Choose another one."}
			}
			full["url"] = o.shared[n].Values["url"]
		}
	}
	svc, err := o.def.New(full)
	if err != nil {
		return nil, &Failure{"These settings don't work."}
	}
	if o.Type == addresses {
		return &letters{svc, o.mail, v["to"]}, nil
	}
	n, ok := svc.(adapter.NotifierService)
	if !ok {
		return nil, &Failure{"These settings don't work."}
	}
	return n, nil
}

// ways reads what one person set up, or everyone with an empty user. Everyone has their own email
// address in the list, whether or not they ever changed anything about it.
func (s *Service) ways(ctx context.Context, user string) (map[string][]*Way, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id,COALESCE(w.id,?2),COALESCE(w.type,?2),COALESCE(w.name,''),w.secrets,COALESCE(w.enabled,1),COALESCE(w.options,''),COALESCE(w.trouble,''),COALESCE(w.sent_at,0)
		FROM users u JOIN (SELECT user_id,id FROM ways UNION SELECT id,?2 FROM users) k ON k.user_id=u.id LEFT JOIN ways w ON w.user_id=u.id AND w.id=k.id
		WHERE ?1='' OR u.id=?1 ORDER BY w.rowid IS NOT NULL,w.rowid`, user, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]*Way{}
	for rows.Next() {
		w := &Way{Settings: adapter.Values{}, SecretsSet: []string{}, values: adapter.Values{}}
		var who string
		var sealed []byte
		if err := rows.Scan(&who, &w.ID, &w.Type, &w.Name, &sealed, &w.Enabled, &w.saved, &w.Trouble, &w.SentAt); err != nil {
			return nil, err
		}
		if len(sealed) > 0 {
			plain, err := s.box.Open(sealed, wayOwner(who, w.Type))
			if err != nil {
				w.broken = err // it can still be shown, fixed or removed
			} else if err := json.Unmarshal(plain, &w.values); err != nil {
				return nil, err
			}
		}
		if d, ok := s.own.Get(w.Type); ok {
			if w.Name == "" {
				w.Name = d.Name
			}
			for _, f := range d.Fields {
				if v := w.values[f.Key]; f.Type == adapter.Secret && v != "" {
					w.SecretsSet = append(w.SecretsSet, f.Key)
				} else if v != "" {
					w.Settings[f.Key] = v
				}
			}
			if v, ok := w.values["server"]; ok {
				w.Settings["server"] = v
			}
		}
		if w.ID == email {
			w.Name = "Email"
		}
		out[who] = append(out[who], w)
	}
	return out, rows.Err()
}

func find(list []*Way, id string) *Way {
	if n := slices.IndexFunc(list, func(w *Way) bool { return w.ID == id }); n >= 0 {
		return list[n]
	}
	return nil
}

// WayInput adds or changes a way. What's left out stays as it is.
type WayInput struct {
	Type    string         `json:"type"` // only for a new one
	Name    *string        `json:"name"`
	Values  adapter.Values `json:"values"`
	Enabled *bool          `json:"enabled"`
	Options *Options       `json:"options"`
}

// SaveWay adds a service of a person's own, once it has answered, or changes one. It returns its id.
func (s *Service) SaveWay(ctx context.Context, u *auth.User, id string, in WayInput) (string, error) {
	all, err := s.ways(ctx, u.ID)
	if err != nil {
		return "", err
	}
	w := find(all[u.ID], id)
	if id != "" && w == nil {
		return "", integrations.ErrNotFound
	}
	if w == nil {
		if len(all[u.ID]) > most {
			return "", &Failure{"That's as many as one person can have. Remove one first."}
		}
		w = &Way{ID: rand.Text(), Type: in.Type, Enabled: true, values: adapter.Values{}}
		if in.Values == nil {
			in.Values = adapter.Values{}
		}
	}
	if in.Enabled != nil {
		w.Enabled = *in.Enabled
	}
	if in.Options != nil {
		if err := in.Options.check(kindsFor(u)); err != nil {
			return "", err
		}
		b, _ := json.Marshal(in.Options)
		w.saved = string(b)
	}
	if in.Name != nil {
		w.Name = strings.Join(strings.Fields(*in.Name), " ")
		if len(w.Name) > 100 {
			return "", integrations.FieldErrors{"name": "Use a shorter name."}
		}
	}
	if w.ID != email && in.Values != nil {
		if w.values, err = s.check(ctx, u, w, in.Values); err != nil {
			return "", err
		}
		w.Trouble = ""
	}
	if d, ok := s.own.Get(w.Type); ok && w.Name == d.Name || w.ID == email {
		w.Name = ""
	}
	var sealed []byte
	if w.ID != email && in.Values != nil {
		plain, err := json.Marshal(w.values)
		if err != nil {
			return "", err
		}
		sealed = s.box.Seal(plain, wayOwner(u.ID, w.Type))
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO ways(user_id,id,type,name,secrets,enabled,options,trouble) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(user_id,id) DO UPDATE SET name=excluded.name,secrets=COALESCE(excluded.secrets,secrets),enabled=excluded.enabled,options=excluded.options,trouble=excluded.trouble`,
		u.ID, w.ID, w.Type, w.Name, sealed, w.Enabled, w.saved, w.Trouble); err != nil {
		return "", err
	}
	if in.Options != nil {
		return w.ID, s.reschedule(ctx, u.ID, w.ID, *in.Options)
	}
	return w.ID, nil
}

// check completes new values for a way with its saved ones, and tries them.
func (s *Service) check(ctx context.Context, u *auth.User, w *Way, in adapter.Values) (adapter.Values, error) {
	list, err := s.offers(ctx, u)
	if err != nil {
		return nil, err
	}
	o, ok := offer(list, w.Type)
	if !ok {
		return nil, &Failure{"That service can't be used here."}
	}
	v := adapter.Values{}
	for k, x := range in {
		v[k] = strings.TrimSpace(x)
	}
	choose := slices.ContainsFunc(o.Fields, func(f adapter.Field) bool { return f.Key == "server" })
	if v["server"] == w.values["server"] && !choose {
		delete(v, "server") // the one it used is gone, and there's nothing left to choose
	}
	moved := v["server"] != w.values["server"] && (choose || w.values["server"] != "") // saved secrets never go somewhere else
	for _, f := range o.Fields {
		if x, given := v[f.Key]; given && (f.Address || f.Type == adapter.URL) && x != w.values[f.Key] {
			moved = true
		}
	}
	for _, f := range o.Fields {
		if _, given := v[f.Key]; !given && (f.Type != adapter.Secret || f.Address || !moved) && w.values[f.Key] != "" {
			v[f.Key] = w.values[f.Key]
		}
	}
	v, bad := o.def.Validate(v)
	if len(bad) > 0 {
		return nil, integrations.FieldErrors(bad)
	}
	svc, err := o.open(v)
	if err != nil {
		return nil, err
	}
	ask, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	if h := svc.Check(ask); h.State == adapter.Failed {
		return nil, &Failure{strings.TrimSpace(h.Message + " " + h.Fix)}
	}
	return v, nil
}

func (s *Service) RemoveWay(ctx context.Context, u *auth.User, id string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM ways WHERE user_id=? AND id=? AND id<>'email'", u.ID, id)
	return err
}

// openWay finds how to send something to one person.
func (s *Service) openWay(ctx context.Context, u *auth.User, id string) (func(context.Context, adapter.Message) error, error) {
	if id == email {
		m, err := s.mailer(ctx)
		if err != nil {
			return nil, err
		}
		if m == nil {
			return nil, &Failure{"No email service is connected."}
		}
		if u.Email == "" {
			return nil, &Failure{"Save your email address first."}
		}
		return func(ctx context.Context, x adapter.Message) error { return m.SendTo(ctx, u.Email, x) }, nil
	}
	all, err := s.ways(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	w := find(all[u.ID], id)
	if w == nil {
		return nil, integrations.ErrNotFound
	}
	if w.broken != nil {
		return nil, &Failure{"The saved key can't be read. Enter it again."}
	}
	list, err := s.offers(ctx, u)
	if err != nil {
		return nil, err
	}
	o, ok := offer(list, w.Type)
	if !ok {
		if w.Type == addresses && open(w.Type, u) {
			return nil, &Failure{"No email service is connected."}
		}
		return nil, &Failure{"Your account can't use " + w.Name + " any more."}
	}
	svc, err := o.open(w.values)
	if err != nil {
		return nil, err
	}
	return svc.Send, nil
}

// noteWay keeps how the last try went, for the person's Profile.
func (s *Service) noteWay(ctx context.Context, user, id, trouble string, sent int64) error {
	if id == email {
		if _, err := s.db.ExecContext(ctx, "INSERT INTO ways(user_id,id,type) VALUES(?,'email','email') ON CONFLICT DO NOTHING", user); err != nil {
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, "UPDATE ways SET trouble=?1,sent_at=CASE WHEN ?2=0 THEN sent_at ELSE ?2 END WHERE user_id=?3 AND id=?4", trouble, sent, user, id)
	return err
}

// TestMine sends a person a message now, one way.
func (s *Service) TestMine(ctx context.Context, u *auth.User, id string) error {
	send, err := s.openWay(ctx, u, id)
	if err != nil {
		return err
	}
	key := u.ID + id
	s.mu.Lock()
	early := s.Now().Sub(s.tested[key]) < time.Minute
	if !early {
		s.tested[key] = s.Now()
	}
	s.mu.Unlock()
	if early {
		return &Failure{"Wait a minute before sending another test."}
	}
	m, err := s.sample(ctx)
	if err != nil {
		return err
	}
	err = send(ctx, m)
	trouble, sent := "", s.Now().Unix()
	if err != nil {
		trouble, sent = explain(err), 0
	}
	if e := s.noteWay(context.WithoutCancel(ctx), u.ID, id, trouble, sent); e != nil {
		return e
	}
	if err != nil {
		return &Failure{trouble}
	}
	return nil
}

// Mine is what one person gets, and how.
type Mine struct {
	Kinds     []Kind  `json:"kinds"`
	Usual     Options `json:"usual"`     // for a new one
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
	all, err := s.ways(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	k := kindsFor(u)
	x := &Mine{Kinds: k, Usual: usual(k), Available: m != nil, Zone: s.zone(), Ways: []*Way{}}
	for _, w := range all[u.ID] {
		w.Options = load(w.saved, k)
		w.Options.check(k) // leaves out what their role no longer covers
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(MIN(send_at),0) FROM notices WHERE user_id=? AND way=?", u.ID, w.ID).Scan(&w.Waiting, &w.NextAt); err != nil {
			return nil, err
		}
		if w.ID == email {
			x.Email = w
		} else {
			x.Ways = append(x.Ways, w)
		}
	}
	x.Offers, err = s.offers(ctx, u)
	return x, err
}

// Adopt gives an admin the services that sent the same news for everybody, which is how it worked
// before 0.9.1. They keep their choices, and what was still waiting.
func (s *Service) Adopt(ctx context.Context) error {
	var boss string
	err := s.db.QueryRowContext(ctx, "SELECT id FROM users WHERE role_id='admin' AND disabled=0 ORDER BY created_at,id LIMIT 1").Scan(&boss)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT i.id,i.type,i.name,i.enabled,i.settings,i.secrets,COALESCE(c.options,''),COALESCE(c.trouble,''),COALESCE(c.sent_at,0)
		FROM integrations i LEFT JOIN channels c ON c.integration_id=i.id WHERE i.kind='notifier' ORDER BY i.priority,i.id`)
	if err != nil {
		return err
	}
	type old struct {
		id, typ, name, settings, options, trouble string
		on                                        bool
		sealed                                    []byte
		sent                                      int64
	}
	var list []old
	for rows.Next() {
		var x old
		if err := rows.Scan(&x.id, &x.typ, &x.name, &x.on, &x.settings, &x.sealed, &x.options, &x.trouble, &x.sent); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, x := range list {
		open, hidden := adapter.Values{}, adapter.Values{}
		if err := json.Unmarshal([]byte(x.settings), &open); err != nil {
			return err
		}
		if len(x.sealed) > 0 {
			plain, err := s.box.Open(x.sealed, x.id)
			if err != nil {
				s.log.Warn("a notification service stays under Services, because its saved key can't be read", "name", x.name)
				continue
			}
			if err := json.Unmarshal(plain, &hidden); err != nil {
				return err
			}
		}
		typ, mine, gone := x.typ, adapter.Values{}, false
		take := func(from adapter.Values, keys ...string) {
			for _, k := range keys {
				if from[k] != "" {
					mine[k] = from[k]
				}
				delete(from, k)
			}
		}
		switch {
		case typ == "webhook" || typ == "apprise":
			maps.Copy(mine, open)
			maps.Copy(mine, hidden)
			gone = true
		case typ == "ntfy" && hidden["topic"] != "":
			take(hidden, "topic", "token")
			if gone = strings.TrimRight(open["url"], "/") == publicNtfy; !gone {
				mine["server"] = x.id
			}
		case typ == email && strings.TrimSpace(open["to"]) != "":
			take(open, "to")
			typ = addresses
		default:
			continue
		}
		if x.options == "" {
			b, _ := json.Marshal(usual(shared))
			x.options = string(b)
		}
		plain, _ := json.Marshal(mine)
		id := rand.Text()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		do := func(q string, args ...any) {
			if err == nil {
				_, err = tx.ExecContext(ctx, q, args...)
			}
		}
		do("INSERT INTO ways(user_id,id,type,name,secrets,enabled,options,trouble,sent_at) VALUES(?,?,?,?,?,?,?,?,?)", boss, id, typ, x.name, s.box.Seal(plain, wayOwner(boss, typ)), x.on, x.options, x.trouble, x.sent)
		do("UPDATE notices SET integration_id=NULL,user_id=?,way=? WHERE integration_id=? AND user_id IS NULL", boss, id, x.id)
		do("DELETE FROM channels WHERE integration_id=?", x.id)
		if gone {
			do("DELETE FROM integrations WHERE id=?", x.id)
		} else {
			o, _ := json.Marshal(open)
			h, _ := json.Marshal(hidden)
			do("UPDATE integrations SET settings=?,secrets=?,revision=revision+1 WHERE id=?", string(o), s.box.Seal(h, x.id), x.id)
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		s.log.Info("a notification service moved to an admin's profile", "name", x.name)
	}
	return nil
}
