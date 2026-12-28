package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"cachearr/internal/events"
)

// block is a part of Home that can be moved or turned off.
type block struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}

// homeBlocks is the usual order.
var homeBlocks = []block{{"playing", true}, {"coming", true}, {"services", true}, {"library", true}}

func isBlock(id string) func(block) bool { return func(b block) bool { return b.ID == id } }

// home says what Home shows, in order. Blocks added since it was saved come last.
func (s *Server) home(_ http.ResponseWriter, r *request) (any, error) {
	var v string
	err := s.DB.QueryRowContext(r.Context(), "SELECT value FROM settings WHERE key='home'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return homeBlocks, nil
	}
	if err != nil {
		return nil, err
	}
	var saved []block
	if err := json.Unmarshal([]byte(v), &saved); err != nil {
		return nil, err
	}
	out := []block{}
	for _, b := range slices.Concat(saved, homeBlocks) {
		if slices.ContainsFunc(homeBlocks, isBlock(b.ID)) && !slices.ContainsFunc(out, isBlock(b.ID)) {
			out = append(out, b)
		}
	}
	return out, nil
}

func (s *Server) saveHome(_ http.ResponseWriter, r *request) (any, error) {
	list, err := read[[]block](r)
	if err != nil {
		return nil, err
	}
	for _, b := range homeBlocks {
		if len(list) != len(homeBlocks) || !slices.ContainsFunc(list, isBlock(b.ID)) {
			return nil, errBadRequest
		}
	}
	b, err := json.Marshal(list)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), "INSERT INTO settings VALUES('home',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b)); err != nil {
		return nil, err
	}
	if err := events.Add(r.Context(), tx, r.user.Username, "settings.home_changed", "", ""); err != nil {
		return nil, err
	}
	return list, tx.Commit()
}
