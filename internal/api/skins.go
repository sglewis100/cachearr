package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"time"

	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/library"
)

// SkinTopic is the hint that skins changed.
const SkinTopic = "skins"

// colors are the same ones as in web/src/skins.ts. A skin can only hold these, so it can't carry code.
type colors struct {
	Bg          string `json:"bg"`
	Surface     string `json:"surface"`
	Raised      string `json:"raised"`
	Line        string `json:"line"`
	Text        string `json:"text"`
	Muted       string `json:"muted"`
	Accent      string `json:"accent"`
	OnAccent    string `json:"onAccent"`
	Good        string `json:"good"`
	Warn        string `json:"warn"`
	Bad         string `json:"bad"`
	LogoStandby string `json:"logoStandby"`
	LogoLinked  string `json:"logoLinked"`
}

type skinColors struct {
	Day   colors `json:"day"`
	Night colors `json:"night"`
}

// Skin is one that a person made.
type Skin struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Shared bool   `json:"shared"` // everyone can choose it
	Mine   bool   `json:"mine"`
	By     string `json:"by"`
	skinColors
}

const (
	ownSkin  = "my-" // starts the ID of every skin a person made
	skinMost = 20    // for each person
)

var colorRE = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func (c colors) valid() bool {
	v := reflect.ValueOf(c)
	for n := range v.NumField() {
		if !colorRE.MatchString(v.Field(n).String()) {
			return false
		}
	}
	return true
}

// skins lists those a person can choose: their own, and the shared ones.
func (s *Server) skins(ctx context.Context, user, id string) ([]Skin, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT k.id,k.name,k.shared,k.made_by IS ?1,COALESCE(u.username,''),k.data FROM skins k LEFT JOIN users u ON u.id=k.made_by
		WHERE (k.shared=1 OR k.made_by=?1) AND (?2='' OR k.id=?2) ORDER BY k.name COLLATE NOCASE,k.id`, user, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Skin{}
	for rows.Next() {
		var x Skin
		var data string
		if err := rows.Scan(&x.ID, &x.Name, &x.Shared, &x.Mine, &x.By, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &x.skinColors); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// choosable checks a skin someone wants to use. As the default, it has to be there for everyone.
func (s *Server) choosable(ctx context.Context, user, id string) error {
	if !strings.HasPrefix(id, ownSkin) {
		return nil
	}
	list, err := s.skins(ctx, user, id)
	if err == nil && len(list) == 0 {
		if user == "" {
			return auth.Invalid("skin", "Only a skin that's shared with everyone can be the default.")
		}
		return auth.Invalid("skin", "That skin isn't there any more.")
	}
	return err
}

func (s *Server) listSkins(_ http.ResponseWriter, r *request) (any, error) {
	return s.skins(r.Context(), r.user.ID, "")
}

// saveSkin makes a skin, or changes one.
func (s *Server) saveSkin(_ http.ResponseWriter, r *request) (any, error) {
	ctx := r.Context()
	b, err := read[struct {
		Name   string `json:"name"`
		Shared bool   `json:"shared"`
		Day    colors `json:"day"`
		Night  colors `json:"night"`
	}](r)
	if err != nil {
		return nil, err
	}
	if b.Name = strings.Join(strings.Fields(b.Name), " "); b.Name == "" || len([]rune(b.Name)) > 40 {
		return nil, auth.Invalid("name", "Enter a name of up to 40 characters.")
	}
	if !b.Day.valid() || !b.Night.valid() {
		return nil, auth.Invalid("colors", "Every color has to be like #1a2b3c.")
	}
	was, err := s.skinToChange(r)
	if err != nil {
		return nil, err
	}
	admin := r.user.Can(auth.ManageSystem)
	if b.Shared != was.Shared && !admin {
		return nil, auth.Invalid("shared", "Only an admin can change who may use a skin.")
	}
	if was.Shared && !b.Shared {
		if err := s.notDefault(ctx, was.ID); err != nil {
			return nil, err
		}
	}
	data, _ := json.Marshal(skinColors{b.Day, b.Night})
	id := was.ID
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if id == "" {
		// Private ones of people who are gone can't be used by anyone.
		if _, err := tx.ExecContext(ctx, "DELETE FROM skins WHERE made_by IS NULL AND shared=0"); err != nil {
			return nil, err
		}
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM skins WHERE made_by=?", r.user.ID).Scan(&n); err != nil {
			return nil, err
		}
		if n >= skinMost {
			return nil, &library.Stop{Message: "You have 20 skins already. Delete one first."}
		}
		id = ownSkin + strings.ToLower(rand.Text()[:20])
		_, err = tx.ExecContext(ctx, "INSERT INTO skins(id,name,data,made_by,shared,updated_at) VALUES(?,?,?,?,?,?)", id, b.Name, string(data), r.user.ID, b.Shared, time.Now().Unix())
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE skins SET name=?,data=?,shared=?,updated_at=? WHERE id=?", b.Name, string(data), b.Shared, time.Now().Unix(), id)
	}
	if err != nil {
		return nil, err
	}
	if b.Shared {
		action := "skin.changed"
		if !was.Shared {
			action = "skin.shared"
		}
		if err := events.Add(ctx, tx, r.user.Username, action, b.Name, ""); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Hub.Publish(SkinTopic)
	return o1("id", id), nil
}

func o1(k string, v any) map[string]any { return map[string]any{k: v} }

// skinToChange finds the skin in the address, if the person may change it: their own, or as an admin a
// shared one. It's empty for a new one.
func (s *Server) skinToChange(r *request) (Skin, error) {
	id := r.PathValue("id")
	if id == "" {
		return Skin{}, nil
	}
	list, err := s.skins(r.Context(), r.user.ID, id)
	if err != nil {
		return Skin{}, err
	}
	if len(list) == 0 || !list[0].Mine && !r.user.Can(auth.ManageSystem) {
		return Skin{}, auth.ErrNotFound
	}
	return list[0], nil
}

func (s *Server) notDefault(ctx context.Context, id string) error {
	a, err := s.defaults(ctx)
	if err == nil && a.Skin == id {
		return &library.Stop{Message: "This is the default theme. Choose another default in Settings first."}
	}
	return err
}

func (s *Server) removeSkin(_ http.ResponseWriter, r *request) (any, error) {
	ctx := r.Context()
	x, err := s.skinToChange(r)
	if err != nil {
		return nil, err
	}
	if err := s.notDefault(ctx, x.ID); err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Whoever used it goes back to the default.
	if _, err := tx.ExecContext(ctx, "UPDATE users SET skin='' WHERE skin=?", x.ID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM skins WHERE id=?", x.ID); err != nil {
		return nil, err
	}
	if x.Shared {
		if err := events.Add(ctx, tx, r.user.Username, "skin.removed", x.Name, ""); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	s.Hub.Publish(SkinTopic)
	return done{true}, nil
}

// defaultSkin is the default one's colors, for the sign-in page, or nil if it came with Cachearr.
func (s *Server) defaultSkin(ctx context.Context, id string) (*Skin, error) {
	if !strings.HasPrefix(id, ownSkin) {
		return nil, nil
	}
	list, err := s.skins(ctx, "", id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	list[0].By = "" // the page is open to anyone
	return &list[0], nil
}
