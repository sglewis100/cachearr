package api

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/library"
)

const pictureMost = 10 << 20

// plainEvents leaves out where files come from, for those who only watch.
func plainEvents(r *request, list ...*library.SportEvent) {
	if r.user.Can(auth.ManageLibrary) {
		return
	}
	for _, e := range list {
		if e == nil {
			continue
		}
		for n, f := range e.Files {
			e.Files[n] = &library.SportFile{Part: f.Part, Size: f.Size, LinkedAt: f.LinkedAt, Points: []byte("[]")}
		}
	}
}

func (s *Server) sportRoutes() []route {
	id := func(r *request) string { return r.PathValue("id") }
	// Nothing of this is there while sports are off, except for how to turn them on.
	on := func(do handler) handler {
		return func(w http.ResponseWriter, r *request) (any, error) {
			if !s.Library.SportsOn(r.Context()) {
				return nil, library.ErrNotFound
			}
			return do(w, r)
		}
	}
	return []route{
		{"GET", "/api/sports", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			list, err := s.Library.Followed(r.Context())
			for _, l := range list {
				plainEvents(r, l.Next)
			}
			return list, err
		})},
		{"GET", "/api/sports/shelf", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.SportShelf(r.Context()) })},
		{"GET", "/api/sports/numbers", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.SportNumbers(r.Context()) })},
		{"GET", "/api/sports/show", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			x, err := s.Library.SportShow(r.Context(), r.URL.Query().Get("title"))
			if err != nil {
				return nil, err
			}
			for _, t := range x.Seasons {
				plainEvents(r, t.Events...)
			}
			return x, nil
		})},
		{"GET", "/api/sports/events", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			q := r.URL.Query()
			pages, _ := strconv.Atoi(q.Get("pages"))
			x, err := s.Library.SportEvents(r.Context(), q.Get("view"), library.SportFilter{Sport: q.Get("sport"), League: q.Get("league"), Program: q.Get("program"), Words: q.Get("q"), Year: q.Get("year"), Oldest: q.Get("order") == "oldest"}, pages)
			if err != nil {
				return nil, err
			}
			plainEvents(r, x.Events...)
			return x, nil
		})},
		{"GET", "/api/sports/events/{id}", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			x, err := s.Library.SportEvent(r.Context(), id(r), r.URL.Query().Get("result") == "1")
			if err != nil {
				return nil, err
			}
			if plainEvents(r, x.SportEvent); !r.user.Can(auth.ManageLibrary) {
				x.History = []events.Event{}
			}
			return x, nil
		})},
		{"PUT", "/api/sports/events/{id}", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.EventOptions](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.SetEvent(r.Context(), r.user.Username, id(r), b)
		})},
		{"DELETE", "/api/sports/events/{id}", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.RemoveEvent(r.Context(), r.user.Username, id(r))
		})},
		{"POST", "/api/sports/events/{id}/search", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Hash string `json:"hash"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.SearchEvent(r.Context(), r.user.Username, id(r), b.Hash)
		})},
		{"GET", "/api/sports/events/{id}/results", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.SportResults(r.Context(), id(r))
		})},
		{"GET", "/api/sports/find", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.FindSports(r.Context(), r.URL.Query().Get("q"))
		})},
		{"GET", "/api/sports/choices", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			q := r.URL.Query()
			return s.Library.SportChoices(r.Context(), q.Get("kind"), q.Get("id"))
		})},
		{"POST", "/api/sports/follow", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.Follow](r)
			if err != nil {
				return nil, err
			}
			return s.Library.FollowSport(r.Context(), r.user.Username, b)
		})},
		{"GET", "/api/sports/leagues/{id}", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			l, err := s.Library.FollowedLeague(r.Context(), id(r))
			if err != nil {
				return nil, err
			}
			plainEvents(r, l.Next)
			return l, nil
		})},
		{"PUT", "/api/sports/leagues/{id}", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.LeagueOptions](r)
			if err != nil {
				return nil, err
			}
			return s.Library.SetLeague(r.Context(), r.user.Username, id(r), b)
		})},
		{"DELETE", "/api/sports/leagues/{id}", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.Unfollow(r.Context(), r.user.Username, id(r), r.URL.Query().Get("team"))
		})},
		{"POST", "/api/sports/leagues/{id}/refresh", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.RefreshLeague(r.Context(), id(r))
		})},
		{"POST", "/api/sports/leagues/{id}/teams", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.SportTeam](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.SetTeam(r.Context(), r.user.Username, id(r), b)
		})},
		{"POST", "/api/sports/leagues/{id}/programs", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.ProgramOptions](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.AddProgram(r.Context(), r.user.Username, id(r), b)
		})},
		{"GET", "/api/sports/leagues/{id}/try", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			list, n, err := s.Library.TryRule(r.Context(), id(r), r.URL.Query().Get("rule"))
			return map[string]any{"names": list, "count": n}, err
		})},
		{"PUT", "/api/sports/programs/{id}", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.ProgramOptions](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.SetProgram(r.Context(), r.user.Username, id(r), b)
		})},
		{"POST", "/api/sports/programs/{id}/archives", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Year  string `json:"year"`
				Ahead bool   `json:"ahead"`
			}](r)
			if err != nil {
				return nil, err
			}
			n, err := s.Library.GetProgram(r.Context(), r.user.Username, id(r), b.Year, b.Ahead)
			return map[string]int{"count": n}, err
		})},
		{"DELETE", "/api/sports/programs/{id}/archives", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.StopProgram(r.Context(), id(r))
		})},
		{"DELETE", "/api/sports/programs/{id}", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.DeleteProgram(r.Context(), r.user.Username, id(r))
		})},
		{"GET", "/api/sports/confidence/{id}", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			c, err := s.Library.Confidence(r.Context(), id(r))
			if err == nil {
				plainEvents(r, c.Next)
			}
			return c, err
		})},
		{"GET", "/api/sports/olympics", auth.ViewLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Olympics(r.Context()) })},
		{"PUT", "/api/sports/olympics", auth.ManageLibrary, on(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Key        string `json:"key"`
				On         bool   `json:"on"`
				Who        string `json:"who"`
				With       bool   `json:"with"`
				Medals     bool   `json:"medals"`
				Highlights bool   `json:"highlights"`
			}](r)
			if err != nil {
				return nil, err
			}
			x := library.Subscription{On: b.On, Who: b.Who, With: b.With, Medals: b.Medals, Extra: b.Highlights}
			x.Key = b.Key
			return done{true}, s.Library.Subscribe(r.Context(), r.user.Username, x)
		})},
		{"GET", "/api/sports/art/{kind}/{id}", auth.ViewLibrary, on(func(w http.ResponseWriter, r *request) (any, error) {
			b, err := s.Library.SportPicture(r.Context(), id(r), r.PathValue("kind"), r.URL.Query().Get("part"))
			if err != nil {
				return nil, err
			}
			w.Header().Set("Content-Type", http.DetectContentType(b))
			w.Header().Set("Cache-Control", "private, max-age=86400")
			w.Write(b)
			return nil, nil
		})},
		// The picture itself is the body. An empty one takes it away.
		{"PUT", "/api/sports/art/{id}", auth.ManageLibrary, on(func(w http.ResponseWriter, r *request) (any, error) {
			b, err := io.ReadAll(http.MaxBytesReader(w, r.whole, pictureMost))
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				return nil, &library.Stop{Message: "Choose a picture of up to 10 MB."}
			} else if err != nil {
				return nil, errBadRequest
			}
			return done{true}, s.Library.SetSportPicture(r.Context(), r.user.Username, id(r), b)
		})},
		{"GET", "/api/settings/sports", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.SportSettings(r.Context()) }},
		{"PUT", "/api/settings/sports", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.SportSettings](r)
			if err != nil {
				return nil, err
			}
			return s.Library.SaveSportSettings(r.Context(), r.user.Username, b)
		}},
	}
}
