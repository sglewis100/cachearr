package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/integrations"
)

// What the Notifications page leaves out until someone chooses. Everything else is on it.
var quiet = []string{"changed", "upgraded", "missing", "blocked"}

// shown is a choice of what the Notifications page has. It keeps both sides, so a kind of news
// that's added later follows the default until someone chooses again.
type shown struct {
	On  []string `json:"on"`
	Off []string `json:"off"`
}

func (x shown) has(id string, def bool) bool {
	if slices.Contains(x.On, id) {
		return true
	}
	return !slices.Contains(x.Off, id) && def
}

func chosen(list []string, kinds []Kind) (shown, error) {
	x := shown{On: []string{}, Off: []string{}}
	for _, k := range kinds {
		if slices.Contains(list, k.ID) {
			x.On = append(x.On, k.ID)
		} else {
			x.Off = append(x.Off, k.ID)
		}
	}
	if len(x.On) != len(list) {
		return x, integrations.FieldErrors{"events": "Choose from the list."}
	}
	return x, nil
}

// PageChoice is what the page has, for its form.
type PageChoice struct {
	Kinds  []Kind   `json:"kinds"`
	Events []string `json:"events"`
	Own    bool     `json:"own"` // the person's own choice, not the default
}

func (s *Service) pageDefault(ctx context.Context) (shown, error) {
	var x shown
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='inbox'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return x, nil
	}
	if err != nil {
		return x, err
	}
	return x, json.Unmarshal([]byte(v), &x)
}

// PageDefault is what everyone's page has unless they chose for themselves.
func (s *Service) PageDefault(ctx context.Context) (*PageChoice, error) {
	x, err := s.pageDefault(ctx)
	if err != nil {
		return nil, err
	}
	out := &PageChoice{Kinds: slices.Concat(shared, personal), Events: []string{}}
	for _, k := range out.Kinds {
		if x.has(k.ID, !slices.Contains(quiet, k.ID)) {
			out.Events = append(out.Events, k.ID)
		}
	}
	return out, nil
}

func (s *Service) SavePageDefault(ctx context.Context, actor string, list []string) error {
	x, err := chosen(list, slices.Concat(shared, personal))
	if err != nil {
		return err
	}
	b, _ := json.Marshal(x)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('inbox',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b)); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, "settings.inbox_changed", "", ""); err != nil {
		return err
	}
	defer s.hub.Publish(InboxTopic)
	return tx.Commit()
}

// Page is what one person's page has.
func (s *Service) Page(ctx context.Context, u *auth.User) (*PageChoice, error) {
	all, err := s.PageDefault(ctx)
	if err != nil {
		return nil, err
	}
	var v string
	if err := s.db.QueryRowContext(ctx, "SELECT inbox FROM users WHERE id=?", u.ID).Scan(&v); err != nil {
		return nil, err
	}
	var x shown
	if v != "" {
		if err := json.Unmarshal([]byte(v), &x); err != nil {
			return nil, err
		}
	}
	out := &PageChoice{Kinds: kindsFor(u), Events: []string{}, Own: v != ""}
	for _, k := range out.Kinds {
		if x.has(k.ID, slices.Contains(all.Events, k.ID)) {
			out.Events = append(out.Events, k.ID)
		}
	}
	return out, nil
}

// SavePage keeps a person's own choice. Without a list they follow the default again.
func (s *Service) SavePage(ctx context.Context, u *auth.User, list []string) error {
	v := ""
	if list != nil {
		x, err := chosen(list, kindsFor(u))
		if err != nil {
			return err
		}
		b, _ := json.Marshal(x)
		v = string(b)
	}
	defer s.hub.Publish(InboxTopic)
	_, err := s.db.ExecContext(ctx, "UPDATE users SET inbox=? WHERE id=?", v, u.ID)
	return err
}

// onPage lists what a person's page has, as a JSON list for a query. News about their own request
// takes the place of the library's, so that one shows if either is chosen.
func (s *Service) onPage(ctx context.Context, u *auth.User) (string, []Kind, error) {
	p, err := s.Page(ctx, u)
	if err != nil {
		return "", nil, err
	}
	for _, id := range slices.Clone(p.Events) {
		if own := mine + id; !strings.HasPrefix(id, mine) && !slices.Contains(p.Events, own) {
			p.Events = append(p.Events, own)
		}
	}
	b, _ := json.Marshal(p.Events)
	return string(b), slices.DeleteFunc(p.Kinds, func(k Kind) bool { return !slices.Contains(p.Events, k.ID) }), nil
}
