package api

import (
	"net/http"
	"strconv"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/auth"
	"cachearr/internal/integrations"
	"cachearr/internal/viewing"
)

// viewingRoutes are about what people watched. Everyone only gets their own, admins too.
func (s *Server) viewingRoutes() []route {
	typ := func(r *request) string { return r.PathValue("type") }
	return []route{
		{"GET", "/api/me/tracking", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return s.Viewing.Mine(r.Context(), r.user) }},
		{"PUT", "/api/me/tracking", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			o, err := read[viewing.Options](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Viewing.SaveOptions(r.Context(), r.user, o)
		}},
		{"PUT", "/api/me/trackers/{type}", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Values adapter.Values `json:"values"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Viewing.Connect(r.Context(), r.user, typ(r), b.Values)
		}},
		{"DELETE", "/api/me/trackers/{type}", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Viewing.Disconnect(r.Context(), r.user, typ(r))
		}},
		{"POST", "/api/me/trackers/{type}/test", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Viewing.Test(r.Context(), r.user, typ(r))
		}},
		{"POST", "/api/me/trackers/{type}/older", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Undated bool `json:"undated"`
			}](r)
			if err != nil {
				return nil, err
			}
			n, err := s.Viewing.SendOlder(r.Context(), r.user, typ(r), b.Undated)
			return map[string]int64{"count": n}, err
		}},
		{"POST", "/api/me/trackers/{type}/code", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Viewing.AskCode(r.Context(), r.user, typ(r))
		}},
		{"POST", "/api/me/trackers/{type}/poll", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			ok, err := s.Viewing.PollCode(r.Context(), r.user, typ(r))
			return map[string]bool{"connected": ok}, err
		}},
		{"GET", "/api/me/viewing", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Viewing.Chart(r.Context(), r.user, r.URL.Query().Get("span"))
		}},
		{"GET", "/api/me/viewings", signedIn, s.viewings},
		{"DELETE", "/api/me/viewings", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Viewing.Forget(r.Context(), r.user)
		}},
		{"GET", "/api/me/viewings/{id}/before", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Viewing.Before(r.Context(), r.user, r.PathValue("id"))
		}},
		{"DELETE", "/api/me/viewings/{id}", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Viewing.Remove(r.Context(), r.user, r.PathValue("id"))
		}},
		{"GET", "/api/me/seen", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return s.Viewing.Seen(r.Context(), r.user) }},

		{"GET", "/api/viewers", auth.ManageUsers, func(_ http.ResponseWriter, r *request) (any, error) { return s.Viewing.Accounts(r.Context()) }},
		{"PUT", "/api/viewers", auth.ManageUsers, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Server  string `json:"server"`
				Account string `json:"account"`
				User    string `json:"user"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Viewing.Link(r.Context(), r.user.Username, b.Server, b.Account, b.User)
		}},
	}
}

func (s *Server) viewings(_ http.ResponseWriter, r *request) (any, error) {
	q := r.URL.Query()
	f := viewing.Filter{Words: q.Get("q"), Kind: q.Get("kind"), Show: q.Get("show"), Server: q.Get("server"), Sport: q.Get("sport")}
	if f.Kind != "" && f.Kind != "movie" && f.Kind != "episode" && f.Kind != "sport" {
		return nil, integrations.FieldErrors{"kind": "Use movie, episode or sport."}
	}
	for k, into := range map[string]*int64{"from": &f.From, "to": &f.To} {
		if q.Get(k) == "" {
			continue
		}
		d, err := time.ParseInLocation(time.DateOnly, q.Get(k), time.Local)
		if err != nil {
			return nil, integrations.FieldErrors{k: "Write the day as in 2026-12-29."}
		}
		if k == "to" {
			d = d.AddDate(0, 0, 1)
		}
		*into = d.Unix()
	}
	if x := q.Get("skip"); x != "" {
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 {
			return nil, errBadRequest
		}
		f.Skip = n
	}
	return s.Viewing.History(r.Context(), r.user, f)
}
