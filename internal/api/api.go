// Package api serves the HTTP API and the web interface.
package api

import (
	"cachearr/internal/timing"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/appbackup"
	"cachearr/internal/arr"
	"cachearr/internal/auth"
	"cachearr/internal/events"
	"cachearr/internal/files"
	"cachearr/internal/imports"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/library"
	"cachearr/internal/lists"
	"cachearr/internal/live"
	"cachearr/internal/naming"
	"cachearr/internal/notify"
	"cachearr/internal/release"
	"cachearr/internal/requests"
	"cachearr/internal/viewing"
)

const cookie = "cachearr_session"

type Server struct {
	DB           *sql.DB
	Auth         *auth.Service
	Integrations *integrations.Service
	Library      *library.Service
	Requests     *requests.Service
	Imports      *imports.Service
	Copies       *appbackup.Service
	Notify       *notify.Service
	Viewing      *viewing.Service
	Lists        *lists.Service
	Timing       *timing.Timing
	Registry     *adapter.Registry
	Hub          *live.Hub
	Jobs         *jobs.Queue
	Arr          *arr.Server
	Log          *slog.Logger
	Web          fs.FS
	Version      string
	SetupCode    string // needed to create the first admin
	SetupDone    func() // when there is one

	proxies proxies
	reaches reachKept
	tickets tickets
	nets    func(netip.Addr) bool // for tests
}

// Access for routes that aren't tied to one permission.
const (
	public   auth.Permission = "public"
	signedIn auth.Permission = "signed in"
)

type request struct {
	*http.Request
	user  *auth.User // nil on public routes
	key   bool       // an app is asking, with one of their keys
	write bool       // and that key may change things
	token string
	whole io.ReadCloser // the body without the usual limit, for files
}

type handler func(http.ResponseWriter, *request) (any, error)

// route always names who may use it; the server refuses to start without one.
type route struct {
	method, path string
	need         auth.Permission
	do           handler
}

func (s *Server) routes() []route {
	return append(append(append(s.viewingRoutes(), s.listRoutes()...), s.sportRoutes()...), []route{
		{"GET", "/api/health", public, s.health},
		{"GET", "/api/status", public, s.status},
		{"POST", "/api/setup", public, s.fresh(s.setup)},
		{"POST", "/api/session", public, s.signIn},
		{"DELETE", "/api/session", signedIn, s.signOut},
		{"GET", "/api/me", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return r.user, nil }},
		{"PUT", "/api/me/appearance", signedIn, s.setAppearance},
		{"GET", "/api/skins", signedIn, s.listSkins},
		{"POST", "/api/skins", signedIn, s.saveSkin},
		{"PUT", "/api/skins/{id}", signedIn, s.saveSkin},
		{"DELETE", "/api/skins/{id}", signedIn, s.removeSkin},
		{"PUT", "/api/me/details", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			d, err := read[auth.Details](r)
			if err != nil {
				return nil, err
			}
			defer s.Hub.Publish("users")
			return s.Auth.SetDetails(r.Context(), r.user.ID, d)
		}},
		{"PUT", "/api/me/password", signedIn, s.changePassword},
		{"POST", "/api/me/two-factor", signedIn, s.startTwoFactor},
		{"POST", "/api/me/two-factor/confirm", signedIn, s.confirmTwoFactor},
		{"POST", "/api/me/two-factor/keys", signedIn, s.renewKeys},
		{"DELETE", "/api/me/two-factor", signedIn, s.stopTwoFactor},
		{"GET", "/api/me/keys", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return s.Auth.Keys(r.Context(), r.user.ID) }},
		{"POST", "/api/me/keys", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				proof
				Name  string `json:"name"`
				Write bool   `json:"write"`
			}](r)
			if err != nil {
				return nil, err
			}
			text, k, err := s.Auth.AddKey(r.Context(), r.user, s.guesser(r.Request), b.Current, b.Code, b.Name, b.Write)
			return map[string]any{"text": text, "key": k}, err
		}},
		{"DELETE", "/api/me/keys/{id}", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Auth.RemoveKey(r.Context(), r.user, r.PathValue("id"))
		}},
		{"GET", "/api/guide", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return s.guide(r.Context(), r.user) }},
		{"GET", "/api/stream", signedIn, s.stream},

		{"GET", "/api/inbox", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return s.Notify.Inbox(r.Context(), r.user) }},
		{"GET", "/api/inbox/unread", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			n, err := s.Notify.Unread(r.Context(), r.user)
			return map[string]int{"count": n}, err
		}},
		{"GET", "/api/me/inbox", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return s.Notify.Page(r.Context(), r.user) }},
		{"PUT", "/api/me/inbox", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Events []string `json:"events"` // null to follow the default
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Notify.SavePage(r.Context(), r.user, b.Events)
		}},
		{"GET", "/api/settings/inbox", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Notify.PageDefault(r.Context()) }},
		{"PUT", "/api/settings/inbox", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Events []string `json:"events"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Notify.SavePageDefault(r.Context(), r.user.Username, b.Events)
		}},
		{"POST", "/api/inbox/read", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				IDs []int64 `json:"ids"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Notify.MarkRead(r.Context(), r.user, b.IDs)
		}},
		{"GET", "/api/me/notifications", signedIn, func(_ http.ResponseWriter, r *request) (any, error) { return s.Notify.Mine(r.Context(), r.user) }},
		{"POST", "/api/me/notifications", signedIn, s.saveWay},
		{"PUT", "/api/me/notifications/{id}", signedIn, s.saveWay},
		{"DELETE", "/api/me/notifications/{id}", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Notify.RemoveWay(r.Context(), r.user, r.PathValue("id"))
		}},
		{"POST", "/api/me/notifications/{id}/test", signedIn, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Notify.TestMine(r.Context(), r.user, r.PathValue("id"))
		}},

		{"GET", "/api/users", auth.ManageUsers, func(_ http.ResponseWriter, r *request) (any, error) { return s.Auth.List(r.Context()) }},
		{"POST", "/api/users", auth.ManageUsers, s.createUser},
		{"PATCH", "/api/users/{id}", auth.ManageUsers, s.updateUser},
		{"DELETE", "/api/users/{id}", auth.ManageUsers, s.deleteUser},
		{"GET", "/api/roles", auth.ManageUsers, func(_ http.ResponseWriter, r *request) (any, error) { return s.Auth.Roles(r.Context()) }},

		{"GET", "/api/adapters", auth.ManageIntegrations, func(http.ResponseWriter, *request) (any, error) { return s.Registry.List(), nil }},
		{"GET", "/api/integrations", auth.ManageIntegrations, s.listIntegrations},
		{"POST", "/api/integrations", auth.ManageIntegrations, s.saveIntegration},
		{"POST", "/api/integrations/test", auth.ManageIntegrations, s.testIntegration},
		{"PUT", "/api/integrations/order", auth.ManageIntegrations, s.reorder},
		{"PATCH", "/api/integrations/{id}", auth.ManageIntegrations, s.saveIntegration},
		{"DELETE", "/api/integrations/{id}", auth.ManageIntegrations, s.deleteIntegration},
		{"POST", "/api/integrations/{id}/test", auth.ManageIntegrations, s.testIntegration},
		{"POST", "/api/integrations/{id}/check", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Integrations.Check(r.Context(), r.PathValue("id"))
		}},

		{"GET", "/api/mounts", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Spread(r.Context()) }},
		{"GET", "/api/media-servers/setup", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Inspect(r.Context()) }},
		{"GET", "/api/wizard", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.wizard(r.Context()) }},
		{"PUT", "/api/wizard", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			p, err := read[progress](r)
			if err != nil {
				return nil, err
			}
			if !stepRE.MatchString(p.Step) {
				return nil, errBadRequest
			}
			return p, s.saveWizard(r.Context(), p)
		}},
		{"GET", "/api/folders", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			return files.Suggest(r.Context(), r.URL.Query().Get("path")), nil
		}},
		{"GET", "/api/settings/address", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			a, err := s.Notify.Address(r.Context())
			return map[string]string{"address": a}, err
		}},
		{"PUT", "/api/settings/address", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Address string `json:"address"`
			}](r)
			if err != nil {
				return nil, err
			}
			if err := s.Notify.SaveAddress(r.Context(), r.user.Username, b.Address); err != nil {
				return nil, err
			}
			a, err := s.Notify.Address(r.Context())
			return map[string]string{"address": a}, err
		}},

		{"GET", "/api/movies", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			list, err := s.Library.List(r.Context())
			if err == nil && !r.user.Can(auth.ManageLibrary) {
				list = library.PlainMovies(list)
			}
			return list, err
		}},
		{"POST", "/api/movies", auth.ManageLibrary, s.addMovie},
		{"GET", "/api/movies/{id}", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			d, err := s.Library.Details(r.Context(), r.PathValue("id"))
			if err == nil && !r.user.Can(auth.ManageLibrary) {
				d = d.Plain()
			}
			return d, err
		}},
		{"GET", "/api/movies/{id}/related", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.Related(r.Context(), r.PathValue("id"))
		}},
		{"PATCH", "/api/movies/{id}", auth.ManageLibrary, s.changeMovie},
		{"PUT", "/api/movies/{id}/wanted", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Wanted bool `json:"wanted"`
			}](r)
			if err != nil {
				return nil, err
			}
			return s.Library.WantMovie(r.Context(), r.user.Username, r.PathValue("id"), b.Wanted)
		}},
		{"GET", "/api/movies/{id}/scores", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			x, err := s.Library.ScoresOf(r.Context(), "movies", r.PathValue("id"))
			return map[string]any{"scores": x}, err
		}},
		{"GET", "/api/shows/{id}/scores", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			x, err := s.Library.ScoresOf(r.Context(), "shows", r.PathValue("id"))
			return map[string]any{"scores": x}, err
		}},
		{"GET", "/api/shows/{id}/episodes/{season}/{episode}", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			season, err1 := strconv.Atoi(r.PathValue("season"))
			episode, err2 := strconv.Atoi(r.PathValue("episode"))
			if err1 != nil || err2 != nil || season < 0 || episode < 1 {
				return nil, errBadRequest
			}
			return s.Library.Episode(r.Context(), r.PathValue("id"), season, episode)
		}},
		{"GET", "/api/describe/{kind}/{tmdb}", auth.CreateRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			kind := map[string]string{"movies": "movie", "shows": "show"}[r.PathValue("kind")]
			n, err := strconv.Atoi(r.PathValue("tmdb"))
			if kind == "" || err != nil || n <= 0 {
				return nil, errBadRequest
			}
			t, err := s.Library.Describe(r.Context(), kind, n)
			if err != nil {
				return nil, err
			}
			imdb := ""
			switch x := t.Info.(type) {
			case *adapter.Movie:
				imdb = x.IMDB
			case *adapter.Show:
				imdb = x.IMDB
			}
			scores, err := s.Library.Scores(r.Context(), imdb)
			return map[string]any{"id": t.ID, "info": t.Info, "scores": scores}, err
		}},
		{"DELETE", "/api/movies/{id}", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.Remove(r.Context(), r.user.Username, r.PathValue("id"))
		}},
		{"POST", "/api/movies/{id}/search", auth.ManageLibrary, s.searchMovie},
		{"POST", "/api/movies/{id}/refresh", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.RefreshMovie(r.Context(), r.user.Username, r.PathValue("id"))
		}},
		{"POST", "/api/shows/{id}/refresh", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.RefreshShow(r.Context(), r.user.Username, r.PathValue("id"))
		}},
		{"POST", "/api/movies/{id}/find", auth.ManageLibrary, s.find("movies")},
		{"GET", "/api/movies/{id}/find/{find}", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.SeeFind("movies", r.PathValue("id"), r.PathValue("find"))
		}},
		{"DELETE", "/api/movies/{id}/find/{find}", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			s.Library.EndFind("movies", r.PathValue("id"), r.PathValue("find"))
			return done{true}, nil
		}},
		{"POST", "/api/movies/{id}/find/{find}/open", auth.ManageLibrary, s.openFind("movies")},
		{"POST", "/api/movies/{id}/find/{find}/times", auth.ManageLibrary, s.timeFind("movies")},
		{"POST", "/api/movies/{id}/find/{find}/use", auth.ManageLibrary, s.useFind("movies")},
		{"POST", "/api/shows/{id}/find", auth.ManageLibrary, s.find("shows")},
		{"GET", "/api/shows/{id}/find/{find}", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.SeeFind("shows", r.PathValue("id"), r.PathValue("find"))
		}},
		{"DELETE", "/api/shows/{id}/find/{find}", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			s.Library.EndFind("shows", r.PathValue("id"), r.PathValue("find"))
			return done{true}, nil
		}},
		{"POST", "/api/shows/{id}/find/{find}/open", auth.ManageLibrary, s.openFind("shows")},
		{"POST", "/api/shows/{id}/find/{find}/times", auth.ManageLibrary, s.timeFind("shows")},
		{"POST", "/api/shows/{id}/find/{find}/use", auth.ManageLibrary, s.useFind("shows")},
		{"PUT", "/api/movies/{id}/title", auth.ManageLibrary, s.chooseTitle("movies")},
		{"PUT", "/api/shows/{id}/title", auth.ManageLibrary, s.chooseTitle("shows")},
		{"GET", "/api/movies/{id}/folder", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.CheckFolder(r.Context(), "movies", r.PathValue("id"), r.URL.Query().Get("from"))
		}},
		{"POST", "/api/movies/{id}/folder/add", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.AddFile](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.AddFound(r.Context(), r.user.Username, "movies", r.PathValue("id"), b)
		}},
		{"POST", "/api/movies/{id}/folder/gone", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.Gone](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.SettleGone(r.Context(), r.user.Username, "movies", r.PathValue("id"), b)
		}},
		{"POST", "/api/movies/{id}/folder/apply", auth.ManageLibrary, s.applyFolder("movies")},
		{"POST", "/api/shows/{id}/folder/apply", auth.ManageLibrary, s.applyFolder("shows")},
		{"POST", "/api/shows/{id}/backups/keep", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				IDs []int64 `json:"ids"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.KeepBackups(r.Context(), r.PathValue("id"), b.IDs)
		}},
		{"POST", "/api/shows/{id}/backups/forget", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				IDs []int64 `json:"ids"`
			}](r)
			if err != nil {
				return nil, err
			}
			n, err := s.Library.ForgetBackups(r.Context(), r.user.Username, r.PathValue("id"), b.IDs)
			return map[string]int{"forgotten": n}, err
		}},
		{"POST", "/api/shows/{id}/confirm", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Season int `json:"season"`
				Number int `json:"number"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.Confirm(r.Context(), r.user.Username, r.PathValue("id"), b.Season, b.Number)
		}},
		{"GET", "/api/shows/{id}/folder", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.CheckFolder(r.Context(), "shows", r.PathValue("id"), r.URL.Query().Get("from"))
		}},
		{"POST", "/api/shows/{id}/folder/add", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.AddFile](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.AddFound(r.Context(), r.user.Username, "shows", r.PathValue("id"), b)
		}},
		{"POST", "/api/shows/{id}/folder/gone", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.Gone](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.SettleGone(r.Context(), r.user.Username, "shows", r.PathValue("id"), b)
		}},
		{"POST", "/api/movies/{id}/fix", auth.ManageLibrary, s.fix},
		{"POST", "/api/shows/{id}/order", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Season int  `json:"season"`
				Anyway bool `json:"anyway"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.FixOrder(r.Context(), r.user.Username, r.PathValue("id"), b.Season, b.Anyway)
		}},
		{"POST", "/api/shows/{id}/fix", auth.ManageLibrary, s.fix},
		{"GET", "/api/movies/{id}/preview", auth.ManageLibrary, s.preview},
		{"POST", "/api/movies/{id}/preview", auth.ManageLibrary, s.preview},
		{"GET", "/api/shows/{id}/preview", auth.ManageLibrary, s.preview},
		{"POST", "/api/shows/{id}/preview", auth.ManageLibrary, s.preview},
		{"GET", "/api/clips/{id}", auth.ManageLibrary, s.clip},
		{"GET", "/api/library/week", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Week(r.Context()) }},
		{"GET", "/api/playing", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.NowPlaying(r.Context()) }},
		{"GET", "/api/files", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Health(r.Context()) }},
		{"GET", "/api/files/folders", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.CheckLibrary(r.Context()) }},
		{"GET", "/api/mounts/folders", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.FindInMounts(r.Context(), r.URL.Query().Get("q"))
		}},
		{"PUT", "/api/files/settings", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.HealthSettings](r)
			if err != nil {
				return nil, err
			}
			return s.Library.SaveHealthSettings(r.Context(), r.user.Username, b)
		}},
		{"POST", "/api/files/upgrades", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.LookForUpgrades(r.Context())
		}},
		{"POST", "/api/files/backups", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.LookForBackups(r.Context())
		}},
		{"POST", "/api/files/resume", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.Resume(r.Context(), r.user.Username)
		}},
		{"GET", "/api/wanted", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			list, err := s.Library.Wanted(r.Context())
			if err == nil && !r.user.Can(auth.ManageLibrary) {
				list = library.PlainWanted(list)
			}
			return list, err
		}},
		{"GET", "/api/blacklist", auth.ManageBlacklist, func(_ http.ResponseWriter, r *request) (any, error) {
			q := r.URL.Query()
			skip, err := strconv.Atoi(cmp.Or(q.Get("skip"), "0"))
			if err != nil || !slices.Contains([]string{"", "now", "wrong", "good", "open"}, q.Get("kind")) {
				return nil, errBadRequest
			}
			return s.Library.Blacklisted(r.Context(), q.Get("q"), q.Get("kind"), skip)
		}},
		{"POST", "/api/blacklist/allow", auth.ManageBlacklist, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Service string `json:"service"`
				Hash    string `json:"hash"`
			}](r)
			if err != nil {
				return nil, err
			}
			defer s.Hub.Publish(library.HealthTopic)
			return done{true}, s.Library.Allow(r.Context(), r.user.Username, b.Service, b.Hash)
		}},
		{"GET", "/api/lookup/movies", auth.CreateRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.Lookup(r.Context(), r.URL.Query().Get("q"))
		}},
		{"GET", "/api/calendar", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.Calendar(r.Context(), r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		}},
		{"GET", "/api/app-backups", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) { return s.Copies.State(r.Context()) }},
		{"PUT", "/api/app-backups", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				proof
				Password string `json:"password"`
			}](r)
			if err != nil {
				return nil, err
			}
			if err := s.proven(r, b.proof); err != nil {
				return nil, err
			}
			return done{true}, s.Copies.Password(r.Context(), r.user.Username, b.Password)
		}},
		{"POST", "/api/app-backups", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Copies.Make(r.Context(), r.user.Username, "")
		}},
		{"PUT", "/api/app-backups/places/{id}", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[appbackup.Settings](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Copies.Plan(r.Context(), r.user.Username, r.PathValue("id"), b)
		}},
		{"POST", "/api/app-backups/places/{id}", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Copies.Make(r.Context(), r.user.Username, r.PathValue("id"))
		}},
		{"GET", "/api/app-backups/files", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) { return s.Copies.Files(r.Context()) }},
		{"POST", "/api/app-backups/files/{place}/{name}", auth.ManageIntegrations, s.allowDownload},
		{"GET", "/api/app-backups/files/{place}/{name}", auth.ManageIntegrations, s.download},
		{"POST", "/api/app-backups/upload", auth.ManageIntegrations, s.upload},
		{"POST", "/api/app-backups/restore", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				proof
				appbackup.Pick
			}](r)
			if err != nil {
				return nil, err
			}
			if err := s.proven(r, b.proof); err != nil {
				return nil, err
			}
			return done{true}, s.Copies.Restore(r.Context(), r.user.Username, b.Pick)
		}},
		// Before there's an admin, whoever sets Cachearr up can bring back a backup instead.
		{"POST", "/api/setup/upload", public, s.fresh(s.upload)},
		{"POST", "/api/setup/restore", public, s.fresh(func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[appbackup.Pick](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Copies.Restore(r.Context(), events.System, appbackup.Pick{Password: b.Password})
		})},
		{"GET", "/api/imports", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) { return s.Imports.State(r.Context()) }},
		{"GET", "/api/imports/titles/{id}", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Imports.Titles(r.Context(), r.PathValue("id"))
		}},
		{"POST", "/api/imports", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[imports.Choice](r)
			if err != nil {
				return nil, err
			}
			n, err := s.Imports.Add(r.Context(), r.user.Username, b)
			return map[string]int{"count": n}, err
		}},
		{"PUT", "/api/imports/settings", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[imports.Settings](r)
			if err != nil {
				return nil, err
			}
			return b, s.Imports.SaveSettings(r.Context(), b)
		}},
		{"POST", "/api/imports/remove", auth.ManageIntegrations, importRows(s.Imports.Remove)},
		{"POST", "/api/imports/retry", auth.ManageIntegrations, importRows(s.Imports.Retry)},
		{"GET", "/api/bazarr", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			k, err := s.Arr.Key(r.Context())
			return s.bazarr(r, k, err)
		}},
		{"POST", "/api/bazarr/key", auth.ManageIntegrations, func(_ http.ResponseWriter, r *request) (any, error) {
			k, err := s.Arr.NewKey(r.Context(), r.user.Username)
			return s.bazarr(r, k, err)
		}},
		{"GET", "/api/shows", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			list, err := s.Library.Shows(r.Context())
			if err == nil && !r.user.Can(auth.ManageLibrary) {
				list = library.PlainShows(list)
			}
			return list, err
		}},
		{"POST", "/api/shows", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.NewShow](r)
			if err != nil {
				return nil, err
			}
			x, err := s.Library.AddShow(r.Context(), r.user.Username, b)
			if err != nil {
				return nil, err
			}
			return x, s.Requests.Fulfil(r.Context(), r.user.Username, x.ID)
		}},
		{"GET", "/api/shows/{id}", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			d, err := s.Library.ShowDetails(r.Context(), r.PathValue("id"))
			if err == nil && !r.user.Can(auth.ManageLibrary) {
				d = d.Plain()
			}
			return d, err
		}},
		{"GET", "/api/shows/{id}/related", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.RelatedShows(r.Context(), r.PathValue("id"))
		}},
		{"GET", "/api/shows/{id}/results", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			season, err1 := strconv.Atoi(r.URL.Query().Get("season"))
			episode, err2 := strconv.Atoi(r.URL.Query().Get("episode"))
			if err1 != nil || err2 != nil {
				return nil, errBadRequest
			}
			if h := r.URL.Query().Get("holding"); h != "" { // a season's results that include one episode
				number, err := strconv.Atoi(h)
				if err != nil {
					return nil, errBadRequest
				}
				return s.Library.SeasonResultsFor(r.Context(), r.PathValue("id"), season, number)
			}
			return s.Library.ShowResults(r.Context(), r.PathValue("id"), season, episode)
		}},
		{"GET", "/api/shows/{id}/history", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			season, err1 := strconv.Atoi(r.URL.Query().Get("season"))
			episode, err2 := strconv.Atoi(r.URL.Query().Get("episode"))
			if err1 != nil || err2 != nil {
				return nil, errBadRequest
			}
			return s.Library.ShowHistory(r.Context(), r.PathValue("id"), season, episode)
		}},
		{"PATCH", "/api/shows/{id}", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[library.ShowChange](r)
			if err != nil {
				return nil, err
			}
			return s.Library.ChangeShow(r.Context(), r.user.Username, r.PathValue("id"), b)
		}},
		{"DELETE", "/api/shows/{id}", auth.ManageLibrary, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.RemoveShow(r.Context(), r.user.Username, r.PathValue("id"))
		}},
		{"POST", "/api/shows/{id}/search", auth.ManageLibrary, s.searchShow},
		{"PUT", "/api/shows/{id}/wanted", auth.ManageLibrary, s.wantEpisodes},
		{"GET", "/api/lookup/shows", auth.CreateRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.LookupShows(r.Context(), r.URL.Query().Get("q"))
		}},
		{"GET", "/api/requests", auth.CreateRequests, func(_ http.ResponseWriter, r *request) (any, error) { return s.Requests.List(r.Context(), r.user) }},
		{"POST", "/api/requests", auth.CreateRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[requests.Input](r)
			if err != nil {
				return nil, err
			}
			return s.Requests.Create(r.Context(), r.user, b)
		}},
		{"GET", "/api/requests/{id}", auth.CreateRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Requests.About(r.Context(), r.user, r.PathValue("id"))
		}},
		{"DELETE", "/api/requests/{id}", auth.CreateRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Requests.Withdraw(r.Context(), r.user, r.PathValue("id"))
		}},
		{"POST", "/api/requests/{id}/approve", auth.ApproveRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[requests.Choices](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Requests.Approve(r.Context(), r.user.Username, r.PathValue("id"), b)
		}},
		{"POST", "/api/requests/{id}/decline", auth.ApproveRequests, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Reason string `json:"reason"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Requests.Decline(r.Context(), r.user.Username, r.PathValue("id"), b.Reason)
		}},
		{"GET", "/api/settings/requests", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Requests.Settings(r.Context()) }},
		{"PUT", "/api/settings/requests", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[requests.Settings](r)
			if err != nil {
				return nil, err
			}
			return s.Requests.SaveSettings(r.Context(), r.user.Username, b)
		}},
		{"GET", "/api/settings/timing", auth.ManageSystem, func(http.ResponseWriter, *request) (any, error) {
			return map[string]any{"values": timing.Values, "now": s.Timing.Now()}, nil
		}},
		{"PUT", "/api/settings/timing", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				Now map[string]int `json:"now"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Timing.Save(r.Context(), r.user.Username, b.Now)
		}},
		{"GET", "/api/profiles", auth.ViewLibrary, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Profiles(r.Context()) }},
		{"GET", "/api/profiles/kinds", auth.ManageSystem, func(http.ResponseWriter, *request) (any, error) { return release.Kinds, nil }},
		{"POST", "/api/profiles", auth.ManageSystem, s.saveProfile},
		{"PUT", "/api/profiles/{id}", auth.ManageSystem, s.saveProfile},
		{"DELETE", "/api/profiles/{id}", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.DeleteProfile(r.Context(), r.user.Username, r.PathValue("id"), r.URL.Query().Get("to"))
		}},
		{"POST", "/api/profiles/restore", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.RestoreProfiles(r.Context(), r.user.Username, "")
		}},
		{"POST", "/api/profiles/{id}/reset", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.RestoreProfiles(r.Context(), r.user.Username, r.PathValue("id"))
		}},
		{"GET", "/api/naming", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Naming(r.Context()) }},
		{"POST", "/api/naming/preview", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			p, err := read[naming.Profile](r)
			if err != nil {
				return nil, err
			}
			return s.Library.PreviewNaming(r.Context(), p)
		}},
		{"GET", "/api/naming/import", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.ForeignNaming(r.Context()) }},
		{"PUT", "/api/naming/{kind}", auth.ManageSystem, s.saveNaming},
		{"DELETE", "/api/naming/{kind}/{id}", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.DeleteNaming(r.Context(), r.user.Username, r.PathValue("kind"), r.PathValue("id"))
		}},
		{"POST", "/api/naming/{kind}/use", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			b, err := read[struct {
				ID string `json:"id"`
			}](r)
			if err != nil {
				return nil, err
			}
			return done{true}, s.Library.UseNaming(r.Context(), r.user.Username, r.PathValue("kind"), b.ID)
		}},
		{"GET", "/api/naming/{kind}/changes", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return s.Library.Renames(r.Context(), r.PathValue("kind"))
		}},
		{"POST", "/api/naming/{kind}/rename", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.StartRename(r.Context(), r.user.Username, r.PathValue("kind"))
		}},
		{"POST", "/api/naming/{kind}/undo", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			return done{true}, s.Library.UndoRename(r.Context(), r.user.Username, r.PathValue("kind"))
		}},
		{"GET", "/api/shows/order", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Numbering(r.Context()) }},
		{"PUT", "/api/shows/order", auth.ManageSystem, s.order(func(r *request, b order) error { return s.Library.ChooseOrder(r.Context(), r.user.Username, b.Order) })},
		{"GET", "/api/shows/order/changes", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return s.Library.Planned() }},
		{"POST", "/api/shows/order/check", auth.ManageSystem, s.order(func(r *request, b order) error { return s.Library.CheckSwitch(r.Context(), b.Order) })},
		{"POST", "/api/shows/order/switch", auth.ManageSystem, s.order(func(r *request, b order) error {
			return s.Library.StartSwitch(r.Context(), r.user.Username, b.Order, b.Acknowledged)
		})},
		{"GET", "/api/art/{size}/{file}", auth.ViewLibrary, s.art},
		{"GET", "/api/settings/library", auth.ViewLibrary, s.librarySettings},
		{"PUT", "/api/settings/library", auth.ManageSystem, s.saveLibrarySettings},

		{"GET", "/api/activity", auth.ManageSystem, s.activity},
		{"GET", "/api/activity/people", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) { return events.People(r.Context(), s.DB) }},
		{"POST", "/api/activity/search", auth.ManageSystem, func(_ http.ResponseWriter, r *request) (any, error) {
			f, err := read[events.Filter](r)
			if err != nil {
				return nil, err
			}
			total := len(f.Actions)
			for _, w := range f.Words {
				total += len(w.Actions)
			}
			if len(f.Words) > 20 || total > 5000 || slices.ContainsFunc(f.Words, func(w events.Word) bool { return len(w.Text) > searchMost }) {
				return nil, errBadRequest
			}
			return events.Find(r.Context(), s.DB, f, 50)
		}},
		{"PUT", "/api/settings/appearance", auth.ManageSystem, s.setDefaults},
		{"GET", "/api/tasks", auth.ManageSystem, s.tasks},
		{"POST", "/api/tasks/{id}/run", auth.ManageSystem, s.runTask},
		{"GET", "/api/settings/proxies", auth.ManageSystem, s.proxySettings},
		{"PUT", "/api/settings/proxies", auth.ManageSystem, s.saveProxies},
		{"GET", "/api/settings/reach", auth.ManageSystem, s.reachSettings},
		{"PUT", "/api/settings/reach", auth.ManageSystem, s.saveReach},
		{"GET", "/api/settings/home", auth.ManageSystem, s.home},
		{"PUT", "/api/settings/home", auth.ManageSystem, s.saveHome},
		{"GET", "/api/me/home", signedIn, s.myHome},
		{"PUT", "/api/me/home", signedIn, s.saveMyHome},
	}...)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		if r.need == "" {
			panic("route without access rule: " + r.path)
		}
		mux.HandleFunc(r.method+" "+r.path, s.serve(r))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusNotFound, problem{Error: "Not found."})
	})
	bazarr := s.Arr.Handler() // checks its own key
	mux.Handle("/radarr/", bazarr)
	mux.Handle("/sonarr/", bazarr)
	mux.HandleFunc("/mcp", s.mcp(mux))
	mux.HandleFunc("/", s.web)
	guard := http.NewCrossOriginProtection()
	guard.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusForbidden, problem{Error: "This request came from another site and was blocked."})
	}))
	inner := guard.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; media-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		pace(w, r)
		inner.ServeHTTP(w, r)
	})
}

type problem struct {
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

var errBadRequest = errors.New("The request couldn't be read.")

func (s *Server) serve(rt route) http.HandlerFunc {
	return func(w http.ResponseWriter, hr *http.Request) {
		r := &request{Request: hr}
		if len(hr.URL.Query().Get("q")) > searchMost {
			s.fail(w, r, errBadRequest)
			return
		}
		if c, err := hr.Cookie(cookie); err == nil {
			r.token = c.Value
		}
		if rt.need != public {
			u, err := s.who(r)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if why := refusesKey(r, rt); why != "" {
				reply(w, http.StatusForbidden, problem{Error: why})
				return
			}
			if rt.need != signedIn && !u.Can(rt.need) {
				reply(w, http.StatusForbidden, problem{Error: "Your account isn't allowed to do that."})
				return
			}
			r.user = u
		}
		r.whole = hr.Body
		hr.Body = http.MaxBytesReader(w, hr.Body, 1<<20)
		v, err := rt.do(w, r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if v != nil {
			reply(w, http.StatusOK, v)
		}
	}
}

func (s *Server) fail(w http.ResponseWriter, r *request, err error) {
	var fe *auth.FieldError
	var ie integrations.FieldErrors
	var we *auth.WaitError
	var tb timing.Bad
	var st *library.Stop
	var nf *notify.Failure
	var vf *viewing.Failure
	var no *notAllowed
	switch {
	case errors.As(err, &tb):
		reply(w, http.StatusBadRequest, problem{Error: "Some values need another look.", Fields: tb})
	case errors.As(err, &no):
		reply(w, http.StatusForbidden, problem{Error: no.text})
	case errors.As(err, &vf):
		reply(w, http.StatusConflict, problem{Error: vf.Message})
	case errors.As(err, &nf):
		reply(w, http.StatusConflict, problem{Error: nf.Message})
	case errors.As(err, &fe):
		reply(w, http.StatusUnprocessableEntity, problem{fe.Message, map[string]string{fe.Field: fe.Message}})
	case errors.As(err, &ie):
		reply(w, http.StatusUnprocessableEntity, problem{ie.Error(), ie})
	case errors.As(err, &we):
		w.Header().Set("Retry-After", strconv.Itoa(int(we.Wait.Seconds())+1))
		reply(w, http.StatusTooManyRequests, problem{Error: we.Error()})
	case library.IsPlaying(err):
		reply(w, http.StatusConflict, problem{err.Error(), map[string]string{"playing": "It's being played right now. Replacing it may interrupt whoever is watching."}})
	case errors.As(err, &st):
		reply(w, http.StatusConflict, problem{Error: st.Message})
	case errors.Is(err, auth.ErrSignIn):
		reply(w, http.StatusUnauthorized, problem{Error: "That username and password don't match."})
	case errors.Is(err, auth.ErrKey):
		w.Header().Set("WWW-Authenticate", "Bearer")
		reply(w, http.StatusUnauthorized, problem{Error: "That API key doesn't work. It may have been deleted, or its owner's account turned off."})
	case errors.Is(err, auth.ErrNoSession):
		reply(w, http.StatusUnauthorized, problem{Error: "Sign in to continue."})
	case errors.Is(err, auth.ErrSetupDone):
		reply(w, http.StatusConflict, problem{Error: "Setup has already been completed. Sign in instead."})
	case errors.Is(err, auth.ErrTwoFactorOn), errors.Is(err, auth.ErrNotStarted):
		reply(w, http.StatusConflict, problem{Error: "Two-step sign-in has changed since this page opened. Reload it and try again."})
	case errors.Is(err, auth.ErrLastAdmin):
		reply(w, http.StatusConflict, problem{Error: "This is the only active admin. Make someone else an admin first."})
	case errors.Is(err, auth.ErrNotFound), errors.Is(err, integrations.ErrNotFound), errors.Is(err, library.ErrNotFound):
		reply(w, http.StatusNotFound, problem{Error: "That no longer exists. Reload the page."})
	case errors.Is(err, errBadRequest):
		reply(w, http.StatusBadRequest, problem{Error: err.Error()})
	case r.Context().Err() != nil: // the browser went away
	default:
		s.Log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		reply(w, http.StatusInternalServerError, problem{Error: "Something went wrong. The log has the details."})
	}
}

func read[T any](r *request) (T, error) {
	var v T
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return v, errBadRequest
	}
	return v, nil
}

// fresh lets a route be used only until there's an admin.
func (s *Server) fresh(do handler) handler {
	return func(w http.ResponseWriter, r *request) (any, error) {
		if need, err := s.Auth.SetupRequired(r.Context()); err != nil {
			return nil, err
		} else if !need {
			return nil, auth.ErrSetupDone
		}
		// Whoever can read the log or run a command on the server is who's setting it up.
		if err := s.Auth.CheckSetup(s.SetupCode, r.Header.Get("X-Setup-Code"), s.guesser(r.Request)); err != nil {
			return nil, err
		}
		return do(w, r)
	}
}

func (s *Server) upload(w http.ResponseWriter, r *request) (any, error) {
	if p, ok := r.whole.(*paced); ok {
		p.each = time.Minute
	}
	return s.Copies.Upload(r.Context(), http.MaxBytesReader(w, r.whole, 8<<30))
}

func (s *Server) download(w http.ResponseWriter, r *request) (any, error) {
	name := r.PathValue("name")
	if !s.tickets.use(r.URL.Query().Get("ticket"), r.user.ID+"/"+r.PathValue("place")+"/"+name) {
		return nil, &library.Stop{Message: "Choose Download again. That link worked only once."}
	}
	f, err := s.Copies.Open(r.Context(), r.PathValue("place"), name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err := io.Copy(w, f); err != nil {
		panic(http.ErrAbortHandler) // so the browser doesn't take half a file for a whole one
	}
	return nil, nil
}

func importRows(do func(context.Context, []int64) error) handler {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[struct {
			IDs []int64 `json:"ids"`
		}](r)
		if err != nil {
			return nil, err
		}
		return done{true}, do(r.Context(), b.IDs)
	}
}

// bazarr is what someone needs to connect Bazarr to Cachearr.
func (s *Server) bazarr(r *request, key string, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	c, err := s.Library.Settings(r.Context())
	return map[string]string{"key": key, "movies": c.Folder, "shows": c.Shows}, err
}

type done struct {
	OK bool `json:"ok"`
}

// fix handles a movie, or one episode of a show.
func (s *Server) fix(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		Season  int  `json:"season"`
		Episode int  `json:"episode"`
		Wrong   bool `json:"wrong"`
	}](r)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(r.URL.Path, "/api/shows/") != (b.Episode > 0) || b.Season < 0 || b.Episode < 0 {
		return nil, errBadRequest
	}
	return done{true}, s.Library.Fix(r.Context(), r.user.Username, r.PathValue("id"), b.Season, b.Episode, b.Wrong)
}

// preview describes a file (GET) or makes a clip from it (POST), for a movie or one episode.
func (s *Server) preview(_ http.ResponseWriter, r *request) (any, error) {
	season, episode := 0, 0
	if strings.HasPrefix(r.URL.Path, "/api/shows/") {
		var err1, err2 error
		season, err1 = strconv.Atoi(r.URL.Query().Get("season"))
		episode, err2 = strconv.Atoi(r.URL.Query().Get("episode"))
		if err1 != nil || err2 != nil || season < 0 || episode < 1 {
			return nil, errBadRequest
		}
	}
	if r.Method == http.MethodGet {
		return s.Library.Preview(r.Context(), r.PathValue("id"), season, episode)
	}
	b, err := read[struct {
		At    float64 `json:"at"`
		Audio int     `json:"audio"`
		Long  bool    `json:"long"`
	}](r)
	if err != nil {
		return nil, err
	}
	return s.Library.MakeClip(r.Context(), r.PathValue("id"), season, episode, b.At, b.Audio, b.Long)
}

func (s *Server) clip(w http.ResponseWriter, r *request) (any, error) {
	f, err := s.Library.OpenClip(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r.Request, "", time.Time{}, f) // browsers ask for parts
	return nil, nil
}

func (s *Server) health(_ http.ResponseWriter, r *request) (any, error) {
	return done{true}, s.DB.PingContext(r.Context())
}

type appearance struct {
	Mode string `json:"mode"` // auto, day or night
	Skin string `json:"skin"`
}

var skinRE = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

// valid allows blanks only for a user's own choice, where they mean "use the default".
func (a appearance) valid(blank bool) error {
	if !(a.Mode == "auto" || a.Mode == "day" || a.Mode == "night" || blank && a.Mode == "") {
		return auth.Invalid("mode", "Choose Auto, Day or Night.")
	}
	if !(skinRE.MatchString(a.Skin) || blank && a.Skin == "") {
		return auth.Invalid("skin", "Choose a skin.")
	}
	return nil
}

func (s *Server) defaults(ctx context.Context) (appearance, error) {
	a := appearance{"auto", "standby"}
	var v string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='appearance'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return a, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(v), &a)
	}
	return a, err
}

func (s *Server) status(_ http.ResponseWriter, r *request) (any, error) {
	need, err := s.Auth.SetupRequired(r.Context())
	if err != nil {
		return nil, err
	}
	a, err := s.defaults(r.Context())
	if err != nil {
		return nil, err
	}
	skin, err := s.defaultSkin(r.Context(), a.Skin)
	return map[string]any{"setupRequired": need, "appearance": a, "skin": skin, "version": s.Version}, err
}

func (s *Server) setDefaults(_ http.ResponseWriter, r *request) (any, error) {
	a, err := read[appearance](r)
	if err != nil {
		return nil, err
	}
	if err := a.valid(false); err != nil {
		return nil, err
	}
	if err := s.choosable(r.Context(), "", a.Skin); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(a)
	tx, err := s.DB.BeginTx(r.Context(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), "INSERT INTO settings VALUES('appearance',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b)); err != nil {
		return nil, err
	}
	if err := events.Add(r.Context(), tx, r.user.Username, "settings.appearance_changed", "", a.Skin+", "+a.Mode); err != nil {
		return nil, err
	}
	return a, tx.Commit()
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type signInInput struct {
	credentials
	Code string `json:"code"`
}

func (s *Server) start(w http.ResponseWriter, r *request, c signInInput) (any, error) {
	known := ""
	if k, err := r.Cookie(knownCookie); err == nil {
		known = k.Value
	}
	token, u, err := s.Auth.SignIn(r.Context(), c.Username, c.Password, c.Code, s.guesser(r.Request), known)
	if errors.Is(err, auth.ErrNeedsCode) {
		return map[string]bool{"needsCode": true}, nil
	}
	if err != nil {
		return nil, err
	}
	setCookie(w, r.Request, cookie, token, 365*24*3600) // the server decides when a session really ends
	setCookie(w, r.Request, knownCookie, s.Auth.Remember(u.ID), 365*24*3600)
	return u, nil
}

func (s *Server) setup(w http.ResponseWriter, r *request) (any, error) {
	c, err := read[credentials](r)
	if err != nil {
		return nil, err
	}
	if _, err := s.Auth.Setup(r.Context(), c.Username, c.Password); err != nil {
		return nil, err
	}
	if s.SetupDone != nil {
		s.SetupDone()
	}
	if err := s.saveWizard(r.Context(), progress{Step: "debrid"}); err != nil {
		return nil, err
	}
	return s.start(w, r, signInInput{credentials: c})
}

// progress is how far an admin got in the setup wizard.
type progress struct {
	Step string `json:"step"`
	Done bool   `json:"done"`
}

var stepRE = regexp.MustCompile(`^[a-z-]{0,20}$`)

// wizard is finished for anyone who set up Cachearr before there was one.
func (s *Server) wizard(ctx context.Context) (progress, error) {
	p := progress{Done: true}
	var v string
	err := s.DB.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='wizard'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(v), &p)
	}
	return p, err
}

func (s *Server) saveWizard(ctx context.Context, p progress) error {
	b, _ := json.Marshal(p)
	_, err := s.DB.ExecContext(ctx, "INSERT INTO settings VALUES('wizard',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b))
	return err
}

func (s *Server) signIn(w http.ResponseWriter, r *request) (any, error) {
	c, err := read[signInInput](r)
	if err != nil {
		return nil, err
	}
	return s.start(w, r, c)
}

func (s *Server) signOut(w http.ResponseWriter, r *request) (any, error) {
	if err := s.Auth.SignOut(r.Context(), r.token); err != nil {
		return nil, err
	}
	setCookie(w, r.Request, cookie, "", -1)
	return done{true}, nil
}

func (s *Server) setAppearance(_ http.ResponseWriter, r *request) (any, error) {
	a, err := read[appearance](r)
	if err != nil {
		return nil, err
	}
	if err := a.valid(true); err != nil {
		return nil, err
	}
	if err := s.choosable(r.Context(), r.user.ID, a.Skin); err != nil {
		return nil, err
	}
	return a, s.Auth.SetAppearance(r.Context(), r.user.ID, a.Mode, a.Skin)
}

func (s *Server) changePassword(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		Current string `json:"current"`
		Next    string `json:"password"`
	}](r)
	if err != nil {
		return nil, err
	}
	return done{true}, s.Auth.ChangePassword(r.Context(), r.user, r.token, s.guesser(r.Request), b.Current, b.Next)
}

type proof struct {
	Current string `json:"current"` // current password
	Code    string `json:"code"`    // authenticator code or recovery key
}

func (s *Server) proven(r *request, p proof) error {
	return s.Auth.Prove(r.Context(), r.user, s.guesser(r.Request), p.Current, p.Code)
}

func (s *Server) startTwoFactor(_ http.ResponseWriter, r *request) (any, error) {
	p, err := read[proof](r)
	if err != nil {
		return nil, err
	}
	return s.Auth.StartTwoFactor(r.Context(), r.user, s.guesser(r.Request), p.Current)
}

func (s *Server) confirmTwoFactor(_ http.ResponseWriter, r *request) (any, error) {
	p, err := read[proof](r)
	if err != nil {
		return nil, err
	}
	keys, err := s.Auth.ConfirmTwoFactor(r.Context(), r.user, r.token, p.Code)
	return map[string][]string{"keys": keys}, err
}

func (s *Server) renewKeys(_ http.ResponseWriter, r *request) (any, error) {
	p, err := read[proof](r)
	if err != nil {
		return nil, err
	}
	keys, err := s.Auth.RenewRecoveryKeys(r.Context(), r.user, s.guesser(r.Request), p.Current, p.Code)
	return map[string][]string{"keys": keys}, err
}

func (s *Server) stopTwoFactor(_ http.ResponseWriter, r *request) (any, error) {
	p, err := read[proof](r)
	if err != nil {
		return nil, err
	}
	return done{true}, s.Auth.StopTwoFactor(r.Context(), r.user, s.guesser(r.Request), p.Current, p.Code)
}

func (s *Server) createUser(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		credentials
		auth.Details
		Role         string `json:"role"`
		RequestLimit *int   `json:"requestLimit"`
		AutoApprove  *bool  `json:"autoApprove"`
	}](r)
	if err != nil {
		return nil, err
	}
	defer s.Hub.Publish("users")
	if n := b.RequestLimit; n != nil && (*n < -1 || *n > 1000) {
		return nil, auth.Invalid("requestLimit", "Enter a number from 1 to 1000.")
	}
	u, err := s.Auth.Create(r.Context(), r.user.Username, b.Username, b.Password, b.Role, b.Details)
	if err != nil {
		return nil, err
	}
	return s.Auth.Update(r.Context(), r.user.Username, u.ID, auth.Change{RequestLimit: b.RequestLimit, AutoApprove: b.AutoApprove})
}

func (s *Server) updateUser(_ http.ResponseWriter, r *request) (any, error) {
	c, err := read[auth.Change](r)
	if err != nil {
		return nil, err
	}
	defer s.Hub.Publish("users")
	return s.Auth.Update(r.Context(), r.user.Username, r.PathValue("id"), c)
}

func (s *Server) deleteUser(_ http.ResponseWriter, r *request) (any, error) {
	defer s.Hub.Publish("users")
	return done{true}, s.Auth.Delete(r.Context(), r.user.Username, r.PathValue("id"))
}

func (s *Server) listIntegrations(_ http.ResponseWriter, r *request) (any, error) {
	list, err := s.Integrations.List(r.Context())
	if err == nil {
		err = s.Library.ShowUse(r.Context(), list)
	}
	return list, err
}

func (s *Server) saveIntegration(_ http.ResponseWriter, r *request) (any, error) {
	in, err := read[integrations.Input](r)
	if err != nil {
		return nil, err
	}
	x, err := s.Integrations.Save(r.Context(), r.user.Username, r.PathValue("id"), in)
	if err != nil {
		return nil, err
	}
	if x.Kind == adapter.Mount || x.Kind == adapter.Debrid {
		err = s.Library.MountsChanged(r.Context())
	}
	if x.Kind == adapter.Metadata || x.Kind == adapter.Lists {
		err = s.Lists.Soon(r.Context())
	}
	return x, err
}

func (s *Server) testIntegration(_ http.ResponseWriter, r *request) (any, error) {
	in, err := read[integrations.Input](r)
	if err != nil {
		return nil, err
	}
	return s.Integrations.Test(r.Context(), r.PathValue("id"), in)
}

func (s *Server) deleteIntegration(_ http.ResponseWriter, r *request) (any, error) {
	err := s.Integrations.Delete(r.Context(), r.user.Username, r.PathValue("id"))
	return done{true}, errors.Join(err, s.Library.MountsChanged(r.Context()))
}

func (s *Server) reorder(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		Kind adapter.Kind `json:"kind"`
		IDs  []string     `json:"ids"`
	}](r)
	if err != nil {
		return nil, err
	}
	return done{true}, s.Integrations.Reorder(r.Context(), r.user.Username, b.Kind, b.IDs)
}

func (s *Server) addMovie(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		TMDB    int    `json:"tmdbId"`
		Profile string `json:"profile"`
		Later   bool   `json:"later"` // only add it, and don't look for it
	}](r)
	if err != nil {
		return nil, err
	}
	add := s.Library.Add
	if b.Later {
		add = s.Library.AddOnly
	}
	m, err := add(r.Context(), r.user.Username, b.TMDB, b.Profile)
	if err != nil {
		return nil, err
	}
	return m, s.Requests.Fulfil(r.Context(), r.user.Username, m.ID)
}

func (s *Server) changeMovie(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		Profile string `json:"profile"`
	}](r)
	if err != nil {
		return nil, err
	}
	return s.Library.SetProfile(r.Context(), r.user.Username, r.PathValue("id"), b.Profile)
}

func (s *Server) saveProfile(_ http.ResponseWriter, r *request) (any, error) {
	p, err := read[release.Profile](r)
	if err != nil {
		return nil, err
	}
	return s.Library.SaveProfile(r.Context(), r.user.Username, r.PathValue("id"), p)
}

func (s *Server) saveNaming(_ http.ResponseWriter, r *request) (any, error) {
	p, err := read[naming.Profile](r)
	if err != nil {
		return nil, err
	}
	p.Kind = r.PathValue("kind")
	return s.Library.SaveNaming(r.Context(), r.user.Username, p)
}

// order names whose episode numbers to follow. Acknowledged is what someone typed about lost progress.
type order struct {
	Order        string `json:"order"`
	Acknowledged string `json:"acknowledged"`
}

func (s *Server) order(do func(*request, order) error) func(http.ResponseWriter, *request) (any, error) {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[order](r)
		if err != nil {
			return nil, err
		}
		return done{true}, do(r, b)
	}
}

func (s *Server) searchMovie(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[struct {
		Hash   string `json:"hash"`   // empty to look for the best one
		Anyway bool   `json:"anyway"` // even while the current file is being played
	}](r)
	if err != nil {
		return nil, err
	}
	return done{true}, s.Library.Search(r.Context(), r.user.Username, r.PathValue("id"), b.Hash, b.Anyway)
}

// episode names one episode, or a whole season when Episode is 0. Season 0 holds the specials.
type episode struct {
	Season  *int   `json:"season"`
	Episode int    `json:"episode"`
	Hash    string `json:"hash"`
	Anyway  bool   `json:"anyway"`
	Wanted  bool   `json:"wanted"`
}

func readEpisode(r *request) (episode, error) {
	b, err := read[episode](r)
	if err == nil && (b.Season == nil || *b.Season < 0 || b.Episode < 0) {
		err = errBadRequest
	}
	return b, err
}

// searchShow looks for an episode, a season or, without either, everything the show is missing.
func (s *Server) searchShow(_ http.ResponseWriter, r *request) (any, error) {
	b, err := read[episode](r)
	if err != nil {
		return nil, err
	}
	if b == (episode{}) {
		return done{true}, s.Library.SearchWholeShow(r.Context(), r.user.Username, r.PathValue("id"))
	}
	if b.Season == nil || *b.Season < 0 || b.Episode < 0 {
		return nil, errBadRequest
	}
	return done{true}, s.Library.SearchShow(r.Context(), r.user.Username, r.PathValue("id"), *b.Season, b.Episode, b.Hash, b.Anyway)
}

func (s *Server) wantEpisodes(_ http.ResponseWriter, r *request) (any, error) {
	b, err := readEpisode(r)
	if err != nil {
		return nil, err
	}
	return done{true}, s.Library.Want(r.Context(), r.user.Username, r.PathValue("id"), *b.Season, b.Episode, b.Wanted)
}

// art passes on pictures from TMDB, so browsers never contact it themselves.
func (s *Server) art(w http.ResponseWriter, r *request) (any, error) {
	b, err := s.Library.Art(r.Context(), r.PathValue("size"), r.PathValue("file"))
	if err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "private, max-age=604800")
	w.Write(b)
	return nil, nil
}

func (s *Server) librarySettings(_ http.ResponseWriter, r *request) (any, error) {
	c, err := s.Library.Settings(r.Context())
	if err != nil {
		return nil, err
	}
	missing, err := s.Library.Missing(r.Context())
	if err != nil {
		return nil, err
	}
	shows, err := s.Library.MissingShows(r.Context())
	if err != nil {
		return nil, err
	}
	sports := ""
	if c.SportsOn {
		sports, err = s.Library.MissingSports(r.Context())
	}
	if !r.user.Can(auth.ManageSystem) { // where files are kept is for admins only
		c.Folder, c.Shows, c.Sports = "", "", ""
	}
	return struct {
		library.Settings
		Missing       string `json:"missing"`
		MissingShows  string `json:"missingShows"`
		MissingSports string `json:"missingSports"`
	}{c, missing, shows, sports}, err
}

func (s *Server) saveLibrarySettings(_ http.ResponseWriter, r *request) (any, error) {
	c, err := read[library.Settings](r)
	if err != nil {
		return nil, err
	}
	return s.Library.SaveSettings(r.Context(), r.user.Username, c)
}

func (s *Server) activity(_ http.ResponseWriter, r *request) (any, error) {
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	return events.List(r.Context(), s.DB, before, 50)
}

func (s *Server) stream(w http.ResponseWriter, r *request) (any, error) {
	rc := http.NewResponseController(w)
	topics, stop := s.Hub.Subscribe()
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	msg := ": hello\n\n"
	for {
		if _, err := w.Write([]byte(msg)); err != nil {
			return nil, nil
		}
		if rc.Flush() != nil {
			return nil, nil
		}
		select {
		case <-r.Context().Done():
			return nil, nil
		case t := <-topics:
			msg = "data: " + t + "\n\n"
		case <-beat.C:
			if _, err := s.Auth.FromToken(r.Context(), r.token); err != nil {
				return nil, nil // signed out or disabled since the page opened
			}
			msg = ": still here\n\n"
		}
	}
}

// web serves the interface. Unknown pages get index.html, which shows the right screen.
func (s *Server) web(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if st, err := fs.Stat(s.Web, name); name == "" || err != nil || st.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		name = "index.html"
	}
	if strings.HasPrefix(name, "assets/") { // names change with their content
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	b, err := fs.ReadFile(s.Web, name)
	if err != nil {
		http.Error(w, "The web interface isn't included in this build.", http.StatusNotFound)
		return
	}
	http.ServeContent(w, r, name, time.Time{}, strings.NewReader(string(b)))
}

// find starts an interactive search. The next two choose a release from it, and what its files are.
func (s *Server) find(kind string) handler {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[struct {
			Words string `json:"words"`
		}](r)
		if err != nil {
			return nil, err
		}
		return s.Library.StartFind(r.Context(), kind, r.PathValue("id"), b.Words)
	}
}

// applyFolder settles what a person ticked after checking a folder, several files at a time.
func (s *Server) applyFolder(kind string) handler {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[library.ApplyFolder](r)
		if err != nil {
			return nil, err
		}
		return s.Library.ApplyFolder(r.Context(), r.user.Username, kind, r.PathValue("id"), b)
	}
}

func (s *Server) openFind(kind string) handler {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[struct {
			Key    int `json:"key"`
			Season int `json:"season"`
		}](r)
		if err != nil {
			return nil, err
		}
		return s.Library.OpenFind(r.Context(), kind, r.PathValue("id"), r.PathValue("find"), b.Key, b.Season)
	}
}

// timeFind reads how long the files of an opened release run.
func (s *Server) timeFind(kind string) handler {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[struct {
			Key    int `json:"key"`
			Season int `json:"season"`
		}](r)
		if err != nil {
			return nil, err
		}
		return s.Library.TimeFind(r.Context(), kind, r.PathValue("id"), r.PathValue("find"), b.Key, b.Season)
	}
}

func (s *Server) useFind(kind string) handler {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[library.UseFind](r)
		if err != nil {
			return nil, err
		}
		return s.Library.UseFind(r.Context(), r.user.Username, kind, r.PathValue("id"), r.PathValue("find"), b)
	}
}

func (s *Server) chooseTitle(kind string) handler {
	return func(_ http.ResponseWriter, r *request) (any, error) {
		b, err := read[struct {
			Title string `json:"title"`
		}](r)
		if err != nil {
			return nil, err
		}
		return done{true}, s.Library.ChooseTitle(r.Context(), r.user.Username, kind, r.PathValue("id"), b.Title)
	}
}
