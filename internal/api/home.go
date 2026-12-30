package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/notify"
)

// block is a part of Home that can be moved or turned off.
type block struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}

// homeBlocks is the usual order.
var homeBlocks = []block{{"playing", true}, {"coming", true}, {"services", true}, {"library", true}, {"viewing", true}}

// homeNeeds says what someone's role has to allow for them to see a block. Their own viewing needs nothing.
var homeNeeds = map[string]auth.Permission{"playing": auth.ManageLibrary, "coming": auth.ViewLibrary, "services": auth.ManageIntegrations, "library": auth.ViewLibrary}

func isBlock(id string) func(block) bool { return func(b block) bool { return b.ID == id } }

// arrange puts what was saved first. Blocks added since then come last.
func arrange(saved string, rest []block) ([]block, error) {
	var list []block
	if saved != "" {
		if err := json.Unmarshal([]byte(saved), &list); err != nil {
			return nil, err
		}
	}
	out := []block{}
	for _, b := range slices.Concat(list, rest) {
		if slices.ContainsFunc(homeBlocks, isBlock(b.ID)) && !slices.ContainsFunc(out, isBlock(b.ID)) {
			out = append(out, b)
		}
	}
	return out, nil
}

// readHome reads an order that has each of these blocks once.
func readHome(list, all []block) (string, error) {
	for _, b := range all {
		if len(list) != len(all) || !slices.ContainsFunc(list, isBlock(b.ID)) {
			return "", errBadRequest
		}
	}
	b, err := json.Marshal(list)
	return string(b), err
}

func (s *Server) defaultHome(ctx context.Context) ([]block, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='home'").Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return arrange(v, homeBlocks)
}

// home is what Home shows to people who haven't chosen for themselves.
func (s *Server) home(_ http.ResponseWriter, r *request) (any, error) {
	return s.defaultHome(r.Context())
}

func (s *Server) saveHome(_ http.ResponseWriter, r *request) (any, error) {
	list, err := read[[]block](r)
	if err != nil {
		return nil, err
	}
	b, err := readHome(list, homeBlocks)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), "INSERT INTO settings VALUES('home',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", b); err != nil {
		return nil, err
	}
	if err := events.Add(r.Context(), tx, r.user.Username, "settings.home_changed", "", ""); err != nil {
		return nil, err
	}
	return list, tx.Commit()
}

type myHome struct {
	Blocks []block `json:"blocks"`
	Own    bool    `json:"own"` // it isn't the default
}

func (s *Server) homeOf(ctx context.Context, u *auth.User) (*myHome, error) {
	usual, err := s.defaultHome(ctx)
	if err != nil {
		return nil, err
	}
	var saved string
	if err := s.DB.QueryRowContext(ctx, "SELECT home FROM users WHERE id=?", u.ID).Scan(&saved); err != nil {
		return nil, err
	}
	all, err := arrange(saved, usual)
	if err != nil {
		return nil, err
	}
	return &myHome{slices.DeleteFunc(all, func(b block) bool { return homeNeeds[b.ID] != "" && !u.Can(homeNeeds[b.ID]) }), saved != ""}, nil
}

func (s *Server) myHome(_ http.ResponseWriter, r *request) (any, error) {
	return s.homeOf(r.Context(), r.user)
}

// saveMyHome keeps a person's own order, or goes back to the default.
func (s *Server) saveMyHome(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		Blocks []block `json:"blocks"`
	}](r)
	if err != nil {
		return nil, err
	}
	saved := ""
	if b.Blocks != nil {
		now, err := s.homeOf(r.Context(), r.user)
		if err != nil {
			return nil, err
		}
		if saved, err = readHome(b.Blocks, now.Blocks); err != nil {
			return nil, err
		}
	}
	if _, err := s.DB.ExecContext(r.Context(), "UPDATE users SET home=? WHERE id=?", saved, r.user.ID); err != nil {
		return nil, err
	}
	return s.homeOf(r.Context(), r.user)
}

// saveWay adds or changes one of the ways a person gets notifications.
func (s *Server) saveWay(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[notify.WayInput](r)
	if err != nil {
		return nil, err
	}
	id, err := s.Notify.SaveWay(r.Context(), r.user, r.PathValue("id"), b)
	return map[string]string{"id": id}, err
}
