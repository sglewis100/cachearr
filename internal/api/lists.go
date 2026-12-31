package api

import (
	"net/http"
	"strconv"

	"cachearr/internal/auth"
	"cachearr/internal/lists"
)

// listRoutes are for looking at what others watch. Adding and requesting go through the usual calls.
func (s *Server) listRoutes() []route {
	id := func(r *request) string { return r.PathValue("id") }
	return []route{
		{"GET", "/api/lists", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) { return s.Lists.Overview(r.Context(), r.user) }},
		{"GET", "/api/lists/{id}", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Lists.Titles(r.Context(), r.user, id(r))
		}},
		{"PUT", "/api/me/lists", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Order []lists.Placed `json:"order"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Lists.SaveOrder(r.Context(), r.user, b.Order)
		}},
		{"PUT", "/api/me/lists/{id}", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Choice lists.Choice `json:"choice"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Lists.Choose(r.Context(), r.user, id(r), b.Choice)
		}},
		{"GET", "/api/settings/lists", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Lists.Everything(r.Context()) }},
		{"PUT", "/api/settings/lists", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			c, err := read[lists.Settings](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Lists.SaveSettings(r.Context(), r.user.Username, c)
		}},
		{"GET", "/api/collections", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Lists.Collections(r.Context(), r.URL.Query().Get("q"))
		}},
		{"GET", "/api/collections/{id}", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Lists.Collection(r.Context(), r.user, id(r))
		}},
		{"GET", "/api/awards", auth.ViewLibrary, func(http.ResponseWriter, *request) (any, error) { return lists.Awards() }},
		{"GET", "/api/awards/{id}/{year}", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			y, err := strconv.Atoi(r.PathValue("year"))
			if err != nil {
				return nil, errBadRequest
			}
			return s.Lists.Year(r.Context(), r.user, id(r), y)
		}},
	}
}
