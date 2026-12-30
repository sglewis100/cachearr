package api

import (
	"net/http"
	"strings"

	"cachearr/internal/auth"
)

// Apps with an API key may use only what's listed here. Anything else is refused, however much the key's
// owner may do: passwords, users, services and their keys, settings and backups stay with people who sign
// in. The API guide is made from this list, in the app and in docs/api.md.

type param struct {
	Name string `json:"name"`
	Type string `json:"type"` // text, number, yes/no or list
	Must bool   `json:"must"`
	Say  string `json:"say"`
}

type open struct {
	Method string  `json:"method"`
	Path   string  `json:"path"`
	Group  string  `json:"group"`
	Say    string  `json:"say"`
	Reads  bool    `json:"reads"` // changes nothing, so a read-only key may use it
	Query  []param `json:"query,omitempty"`
	Body   []param `json:"body,omitempty"`
	Gives  string  `json:"gives,omitempty"`
}

const (
	inLibrary  = "Library"
	inAdding   = "Finding and Adding"
	inSearches = "Searches and Files"
	inRequests = "Requests"
	inNews     = "What's Happening"
)

var (
	forTMDB    = param{"tmdbId", "number", true, "The title's number on TMDB, from a lookup."}
	forProfile = param{"profile", "text", true, "The ID of a quality profile, from /api/profiles."}
	forGet     = param{"get", "text", true, "Which episodes: all, latest (the latest season), new (only as they air), first (the first season) or none."}
	forSeason  = param{"season", "number", true, "The season. Specials are season 0."}
	forWords   = param{"q", "text", true, "The title to look for. A year narrows it down."}
)

var opened = []open{
	{"GET", "/api/me", inNews, "Who the key belongs to, and what they may do.", true, nil, nil, "Their username, role and permissions."},
	{"GET", "/api/wanted", inLibrary, "Everything that's out and wanted but has no file.", true, nil, nil, "A list of movies and episodes, each with why there's no file yet and when it's searched for next."},
	{"GET", "/api/calendar", inLibrary, "What comes out between two days.", true, []param{{"from", "text", true, "The first day, as in 2026-12-29."}, {"to", "text", true, "The last day, at most 62 days later."}}, nil, "A list of movie releases and episodes."},
	{"GET", "/api/library/week", inLibrary, "How many files arrived and were replaced on each of the last days.", true, nil, nil, ""},
	{"GET", "/api/profiles", inLibrary, "The quality profiles.", true, nil, nil, "Each profile's ID, name and rules."},

	{"GET", "/api/movies", inLibrary, "Every movie.", true, nil, nil, "A list with each movie's ID, status, details and file."},
	{"GET", "/api/movies/{id}", inLibrary, "One movie, with its file, backups, search results and history.", true, nil, nil, ""},
	{"GET", "/api/movies/{id}/related", inLibrary, "Its collection and similar movies.", true, nil, nil, ""},
	{"GET", "/api/movies/{id}/scores", inLibrary, "Its scores on IMDb, Rotten Tomatoes and Metacritic, if OMDb is connected.", true, nil, nil, ""},
	{"GET", "/api/shows", inLibrary, "Every TV show.", true, nil, nil, "A list with each show's ID, details and how many episodes are ready or missing."},
	{"GET", "/api/shows/{id}", inLibrary, "One show, with every season and episode.", true, nil, nil, ""},
	{"GET", "/api/shows/{id}/related", inLibrary, "Similar shows.", true, nil, nil, ""},
	{"GET", "/api/shows/{id}/scores", inLibrary, "Its scores on IMDb, Rotten Tomatoes and Metacritic, if OMDb is connected.", true, nil, nil, ""},
	{"GET", "/api/shows/{id}/history", inLibrary, "What happened to a show, or to one episode.", true, []param{{"season", "number", true, "The season, or 0 for the whole show."}, {"episode", "number", true, "The episode, or 0 for the whole show."}}, nil, ""},
	{"GET", "/api/shows/{id}/results", inLibrary, "What the latest search for a season or an episode found.", true, []param{forSeason, {"episode", "number", true, "The episode, or 0 for the search of the whole season."}}, nil, "A list of releases with their score, and why each was or wasn't used."},

	{"GET", "/api/lookup/movies", inAdding, "Finds movies on TMDB by title.", true, []param{forWords}, nil, "A list of movies. Those with an id are in the library already."},
	{"GET", "/api/lookup/shows", inAdding, "Finds TV shows on TMDB by title.", true, []param{forWords}, nil, "A list of shows. Those with an id are in the library already."},
	{"POST", "/api/movies", inAdding, "Adds a movie and looks for it.", false, nil, []param{forTMDB, forProfile, {"later", "yes/no", false, "Only add it, without a search."}}, "The movie."},
	{"POST", "/api/shows", inAdding, "Adds a TV show and looks for its episodes.", false, nil, []param{forTMDB, forProfile, forGet, {"keep", "number", false, "Keep only this many of the latest episodes. 0 keeps them all."}}, "The show."},
	{"PATCH", "/api/movies/{id}", inAdding, "Changes a movie's quality profile.", false, nil, []param{forProfile}, "The movie."},
	{"PATCH", "/api/shows/{id}", inAdding, "Changes a show. Send only what should change.", false, nil, []param{{"profile", "text", false, forProfile.Say}, {"kind", "text", false, "How releases number its episodes: standard, daily or anime."}, {"follow", "yes/no", false, "Get new episodes as they air."}, {"keep", "number", false, "Keep only this many of the latest episodes. 0 keeps them all."}}, "The show."},
	{"PUT", "/api/movies/{id}/wanted", inAdding, "Chooses whether to look for a movie.", false, nil, []param{{"wanted", "yes/no", true, "Whether to get it."}}, "The movie."},
	{"PUT", "/api/shows/{id}/wanted", inAdding, "Chooses whether to get an episode or a whole season.", false, nil, []param{forSeason, {"episode", "number", false, "The episode. Leave it out for the whole season."}, {"wanted", "yes/no", true, "Whether to get it."}}, ""},
	{"DELETE", "/api/movies/{id}", inAdding, "Removes a movie from the library. Nothing is deleted from the debrid accounts.", false, nil, nil, ""},
	{"DELETE", "/api/shows/{id}", inAdding, "Removes a show from the library. Nothing is deleted from the debrid accounts.", false, nil, nil, ""},

	{"POST", "/api/movies/{id}/search", inSearches, "Searches for a movie now. The search goes on after the answer.", false, nil, []param{{"hash", "text", false, "Use this release from the search results, rather than the best one."}, {"anyway", "yes/no", false, "Replace the file even while someone is playing it."}}, ""},
	{"POST", "/api/shows/{id}/search", inSearches, "Searches for an episode, a season, or everything a show is missing. The search goes on after the answer.", false, nil, []param{{"season", "number", false, "The season. Leave it out, and the episode, to search for everything that's missing."}, {"episode", "number", false, "The episode. Leave it out for the whole season."}, {"hash", "text", false, "Use this release from the search results, rather than the best one."}, {"anyway", "yes/no", false, "Replace files even while someone is playing them."}}, ""},
	{"POST", "/api/movies/{id}/refresh", inSearches, "Fetches a movie's details from TMDB again.", false, nil, nil, ""},
	{"POST", "/api/shows/{id}/refresh", inSearches, "Fetches a show's details and episodes from TMDB again.", false, nil, nil, ""},
	{"POST", "/api/movies/{id}/fix", inSearches, "Checks a movie's file and replaces it if it's broken.", false, nil, []param{{"wrong", "yes/no", false, "Report it as the wrong video or a bad copy, and replace it even though it plays."}}, ""},
	{"POST", "/api/shows/{id}/fix", inSearches, "Checks an episode's file and replaces it if it's broken.", false, nil, []param{forSeason, {"episode", "number", true, "The episode."}, {"wrong", "yes/no", false, "Report it as the wrong video or a bad copy, and replace it even though it plays."}}, ""},
	{"GET", "/api/files", inSearches, "File Health: broken files, backups and upgrades.", true, nil, nil, ""},
	{"GET", "/api/blacklist", inSearches, "Releases that aren't used, and why.", true, []param{{"q", "text", false, "Words from the title or the reason."}, {"kind", "text", false, "open for those that can be allowed again, now for those left alone for a while, wrong for those someone reported, or good for those a service refused for good."}, {"skip", "number", false, "How many to skip. An answer has 100 at most."}}, nil, "How many there are, and a list with each release's title, service, hash and reason."},
	{"POST", "/api/blacklist/allow", inSearches, "Lets a release be used again.", false, nil, []param{{"service", "text", true, "The service from the blacklist, or * for a release that isn't used anywhere."}, {"hash", "text", true, "The release's hash from the blacklist."}}, ""},

	{"GET", "/api/requests", inRequests, "Requests. People who can't approve them only see their own.", true, nil, nil, ""},
	{"GET", "/api/requests/{id}", inRequests, "One request.", true, nil, nil, ""},
	{"POST", "/api/requests", inRequests, "Asks for a movie or a show.", false, nil, []param{{"kind", "text", true, "movie or show."}, forTMDB, {"get", "text", false, "For a show, which episodes: all, latest, new or first."}}, "The request."},
	{"DELETE", "/api/requests/{id}", inRequests, "Takes back a request of your own.", false, nil, nil, ""},
	{"POST", "/api/requests/{id}/approve", inRequests, "Approves a request.", false, nil, []param{forProfile, {"get", "text", false, "For a show, which episodes: all, latest, new, first or none."}, {"later", "yes/no", false, "For a movie, only add it, without a search."}}, ""},
	{"POST", "/api/requests/{id}/decline", inRequests, "Declines a request.", false, nil, []param{{"reason", "text", false, "Why, for whoever asked."}}, ""},

	{"GET", "/api/playing", inNews, "What's being played on your media servers right now.", true, nil, nil, ""},
	{"GET", "/api/inbox", inNews, "The latest notifications.", true, nil, nil, ""},
	{"GET", "/api/inbox/unread", inNews, "How many notifications are unread.", true, nil, nil, ""},
	{"GET", "/api/activity", inNews, "What people and Cachearr have done, newest first.", true, []param{{"before", "number", false, "Only entries older than this ID, for the next page."}}, nil, ""},
}

var openAt = func() map[string]*open {
	m := map[string]*open{}
	for n := range opened {
		m[opened[n].Method+" "+opened[n].Path] = &opened[n]
	}
	return m
}()

// keyOf is the API key a request came with, if any. A proxy may sign people in with a header of its
// own, so anything else there is left alone while the browser has a session.
func keyOf(r *http.Request) string {
	key := r.Header.Get("X-Api-Key")
	if kind, text, ok := strings.Cut(r.Header.Get("Authorization"), " "); key == "" && ok && strings.EqualFold(kind, "Bearer") {
		key = strings.TrimSpace(text)
	}
	if _, err := r.Cookie(cookie); err == nil && !strings.HasPrefix(key, auth.KeyPrefix) {
		return ""
	}
	return key
}

// who finds the person asking, by their key or their session.
func (s *Server) who(r *request) (*auth.User, error) {
	key := keyOf(r.Request)
	if key == "" {
		return s.Auth.FromToken(r.Context(), r.token)
	}
	u, write, err := s.Auth.FromKey(r.Context(), key, s.visitor(r.Request))
	r.key, r.write = true, write
	return u, err
}

// refusesKey says why a key can't be used for something, or "" if it can.
func refusesKey(r *request, rt route) string {
	if !r.key {
		return ""
	}
	o := openAt[rt.method+" "+rt.path]
	if o == nil {
		return "API keys can't be used for this. Sign in to Cachearr instead."
	}
	if !o.Reads && !r.write {
		return "This API key can only read. Use one that can also make changes."
	}
	return ""
}

// guide is what a person's keys can do, for the guide in the app.
func (s *Server) guide(u *auth.User) map[string]any {
	need := map[string]auth.Permission{}
	for _, rt := range s.routes() {
		need[rt.method+" "+rt.path] = rt.need
	}
	list := []open{}
	for _, o := range opened {
		if n := need[o.Method+" "+o.Path]; n == signedIn || u.Can(n) {
			list = append(list, o)
		}
	}
	type about struct {
		Name  string `json:"name"`
		Say   string `json:"say"`
		Reads bool   `json:"reads"`
	}
	can := []about{}
	for _, t := range s.toolsFor(u, true) {
		can = append(can, about{t.name, t.say, t.reads()})
	}
	return map[string]any{"calls": list, "tools": can}
}
