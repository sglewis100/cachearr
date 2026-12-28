package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/integrations"
)

// People add their own services here, whatever their role. So that nobody can point Cachearr at
// other machines on its network, these only ever reach the service's own site, or a server an
// admin connected. That's why webhooks and Apprise aren't offered.
var ownTypes = []string{"discord", "slack", "telegram", "pushover", "ntfy", "gotify"}

const email = "email"

// Offer is a service people can add for themselves.
type Offer struct {
	Type   string          `json:"type"`
	Name   string          `json:"name"`
	Fields []adapter.Field `json:"fields"`

	def    adapter.Definition
	shared []integrations.Filled // what an admin connected of the same type
}

// Way is one way a person gets their notifications.
type Way struct {
	Type       string         `json:"type"`
	Name       string         `json:"name"`
	Settings   adapter.Values `json:"settings"`
	SecretsSet []string       `json:"secretsSet"`
	Enabled    bool           `json:"enabled"`
	Trouble    string         `json:"trouble"`
	SentAt     int64          `json:"sentAt"`
	Waiting    int            `json:"waiting"`
	NextAt     int64          `json:"nextAt"`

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

func (s *Service) offers(ctx context.Context) ([]Offer, error) {
	filled, err := s.conn.Filled(ctx, adapter.Notifier)
	if err != nil {
		return nil, err
	}
	out := []Offer{}
	for _, typ := range ownTypes {
		d, ok := s.reg.Get(typ)
		if !ok {
			continue
		}
		o := Offer{Type: typ, Name: d.Name}
		for _, f := range filled {
			if f.Type == typ {
				o.shared = append(o.shared, f)
			}
		}
		for _, f := range d.Fields {
			switch {
			case f.Type == adapter.URL:
				servers := []adapter.Option{}
				if f.Default == publicNtfy {
					servers = append(servers, adapter.Option{Value: "", Label: "ntfy.sh"})
				}
				for _, x := range o.shared {
					if x.Values[f.Key] != publicNtfy {
						servers = append(servers, adapter.Option{Value: x.ID, Label: x.Name})
					}
				}
				if len(servers) == 0 {
					ok = false
				}
				if len(servers) < 2 && ok && servers[0].Value == "" {
					continue // there's nothing to choose
				}
				f = adapter.Field{Key: "server", Label: "Server", Type: adapter.Select, Options: servers}
				if ok {
					f.Default = servers[0].Value
				}
			case f.Key == "token" && len(o.shared) > 0 && typ == "telegram":
				f.Required, f.Help = false, "Leave this empty to get messages from the bot this server already uses."
			case f.Key == "token" && len(o.shared) > 0 && typ == "pushover":
				f.Required, f.Help, f.Link = false, "Leave this empty to use the application this server already uses.", ""
			}
			o.Fields = append(o.Fields, f)
		}
		if ok {
			d.Fields = o.Fields
			o.def = d
			out = append(out, o)
		}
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

// open turns someone's values into a service that can send.
func (o Offer) open(v adapter.Values) (adapter.NotifierService, error) {
	full := adapter.Values{}
	for k, x := range v {
		full[k] = x
	}
	delete(full, "server")
	switch o.Type {
	case "ntfy", "gotify":
		if v["server"] == "" && o.Type == "ntfy" {
			full["url"] = publicNtfy
			break
		}
		n := slices.IndexFunc(o.shared, func(f integrations.Filled) bool { return f.ID == v["server"] })
		if n < 0 {
			return nil, &Failure{"The " + o.Name + " server this used is no longer connected. Choose another one."}
		}
		full["url"] = o.shared[n].Values["url"]
	case "telegram", "pushover":
		if full["token"] == "" {
			if len(o.shared) == 0 {
				return nil, &Failure{"This server's own " + o.Name + " is no longer connected, so this needs a token of its own."}
			}
			full["token"] = o.shared[0].Values["token"]
		}
	}
	svc, err := o.def.New(full)
	if err != nil {
		return nil, &Failure{"These settings don't work."}
	}
	n, ok := svc.(adapter.NotifierService)
	if !ok {
		return nil, &Failure{"These settings don't work."}
	}
	return n, nil
}

// ways reads what one person set up, or everyone with an empty user.
func (s *Service) ways(ctx context.Context, user string) (map[string][]*Way, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT user_id,type,secrets,enabled,trouble,sent_at FROM ways WHERE ?1='' OR user_id=?1 ORDER BY type", user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]*Way{}
	for rows.Next() {
		w := &Way{Settings: adapter.Values{}, SecretsSet: []string{}, values: adapter.Values{}}
		var who string
		var sealed []byte
		if err := rows.Scan(&who, &w.Type, &sealed, &w.Enabled, &w.Trouble, &w.SentAt); err != nil {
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
		w.Name = w.Type
		if d, ok := s.reg.Get(w.Type); ok {
			w.Name = d.Name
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
		out[who] = append(out[who], w)
	}
	return out, rows.Err()
}

func find(list []*Way, typ string) *Way {
	if n := slices.IndexFunc(list, func(w *Way) bool { return w.Type == typ }); n >= 0 {
		return list[n]
	}
	return nil
}

// WayInput changes a way. Values left out stay as they are.
type WayInput struct {
	Values  adapter.Values `json:"values"`
	Enabled *bool          `json:"enabled"`
}

// SaveWay adds or changes one of a person's own services, once it has answered.
func (s *Service) SaveWay(ctx context.Context, u *auth.User, typ string, in WayInput) error {
	all, err := s.ways(ctx, u.ID)
	if err != nil {
		return err
	}
	old := find(all[u.ID], typ)
	on := in.Enabled == nil && (old == nil || old.Enabled) || in.Enabled != nil && *in.Enabled
	if typ == email || in.Values == nil && old != nil {
		_, err := s.db.ExecContext(ctx, "INSERT INTO ways(user_id,type,enabled) VALUES(?,?,?) ON CONFLICT DO UPDATE SET enabled=excluded.enabled", u.ID, typ, on)
		return err
	}
	list, err := s.offers(ctx)
	if err != nil {
		return err
	}
	o, ok := offer(list, typ)
	if !ok {
		return &Failure{"That service can't be used here."}
	}
	v := adapter.Values{}
	for k, x := range in.Values {
		v[k] = strings.TrimSpace(x)
	}
	if old != nil {
		moved := v["server"] != old.values["server"] // saved secrets never go to another server
		for _, f := range o.Fields {
			if _, given := v[f.Key]; !given && (f.Type != adapter.Secret || !moved) && old.values[f.Key] != "" {
				v[f.Key] = old.values[f.Key]
			}
		}
	}
	v, bad := o.def.Validate(v)
	if len(bad) > 0 {
		return integrations.FieldErrors(bad)
	}
	svc, err := o.open(v)
	if err != nil {
		return err
	}
	ask, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	if h := svc.Check(ask); h.State == adapter.Failed {
		return &Failure{strings.TrimSpace(h.Message + " " + h.Fix)}
	}
	plain, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO ways(user_id,type,secrets,enabled) VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET secrets=excluded.secrets,enabled=excluded.enabled,trouble=''", u.ID, typ, s.box.Seal(plain, wayOwner(u.ID, typ)), on)
	return err
}

func (s *Service) RemoveWay(ctx context.Context, u *auth.User, typ string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM ways WHERE user_id=? AND type=? AND type<>'email'", u.ID, typ)
	return err
}

// openWay finds how to send something to one person.
func (s *Service) openWay(ctx context.Context, user, typ string) (func(context.Context, adapter.Message) error, error) {
	if typ == email {
		m, err := s.mailer(ctx)
		if err != nil {
			return nil, err
		}
		var to string
		if err := s.db.QueryRowContext(ctx, "SELECT email FROM users WHERE id=?", user).Scan(&to); err != nil {
			return nil, err
		}
		if m == nil {
			return nil, &Failure{"No email service is connected."}
		}
		if to == "" {
			return nil, &Failure{"Save your email address first."}
		}
		return func(ctx context.Context, x adapter.Message) error { return m.SendTo(ctx, to, x) }, nil
	}
	all, err := s.ways(ctx, user)
	if err != nil {
		return nil, err
	}
	w := find(all[user], typ)
	if w == nil {
		return nil, integrations.ErrNotFound
	}
	if w.broken != nil {
		return nil, &Failure{"The saved key can't be read. Enter it again."}
	}
	list, err := s.offers(ctx)
	if err != nil {
		return nil, err
	}
	o, ok := offer(list, typ)
	if !ok {
		return nil, &Failure{w.Name + " can't be used here any more."}
	}
	svc, err := o.open(w.values)
	if err != nil {
		return nil, err
	}
	return svc.Send, nil
}

// noteWay keeps how the last try went, for the person's Profile.
func (s *Service) noteWay(ctx context.Context, user, typ, trouble string, sent int64) error {
	if typ == email {
		if _, err := s.db.ExecContext(ctx, "INSERT INTO ways(user_id,type) VALUES(?,'email') ON CONFLICT DO NOTHING", user); err != nil {
			return err
		}
	}
	_, err := s.db.ExecContext(ctx, "UPDATE ways SET trouble=?1,sent_at=CASE WHEN ?2=0 THEN sent_at ELSE ?2 END WHERE user_id=?3 AND type=?4", trouble, sent, user, typ)
	return err
}

// TestMine sends a person a message now, one way.
func (s *Service) TestMine(ctx context.Context, u *auth.User, typ string) error {
	send, err := s.openWay(ctx, u.ID, typ)
	if err != nil {
		return err
	}
	key := u.ID + typ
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
	if e := s.noteWay(context.WithoutCancel(ctx), u.ID, typ, trouble, sent); e != nil {
		return e
	}
	if err != nil {
		return &Failure{trouble}
	}
	return nil
}
