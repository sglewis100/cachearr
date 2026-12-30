package api

import (
	"context"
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
	inFolders  = "Files and Folders"
	inHand     = "Interactive Search"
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
	{"GET", "/api/movies/{id}/scores", inLibrary, "Its scores on IMDb and Rotten Tomatoes, if OMDb is connected.", true, nil, nil, ""},
	{"GET", "/api/shows", inLibrary, "Every TV show.", true, nil, nil, "A list with each show's ID, details and how many episodes are ready or missing."},
	{"GET", "/api/shows/{id}", inLibrary, "One show, with every season and episode.", true, nil, nil, ""},
	{"GET", "/api/shows/{id}/related", inLibrary, "Similar shows.", true, nil, nil, ""},
	{"GET", "/api/shows/{id}/scores", inLibrary, "Its scores on IMDb and Rotten Tomatoes, if OMDb is connected.", true, nil, nil, ""},
	{"GET", "/api/shows/{id}/episodes/{season}/{episode}", inLibrary, "One episode's description, director, writers, guest cast and scores. Its IMDb score needs OMDb.", true, nil, nil, ""},
	{"GET", "/api/movies/{id}/preview", inLibrary, "What a movie's file says about itself: picture, audio and subtitles. It's read from the mount, so it can take a few seconds.", true, nil, nil, "Its length in seconds, width, height, codec and range, with a list each for audio and subtitles."},
	{"GET", "/api/shows/{id}/preview", inLibrary, "The same for an episode's file.", true, []param{forSeason, {"episode", "number", true, "The episode."}}, nil, ""},
	{"GET", "/api/shows/{id}/history", inLibrary, "What happened to a show, or to one episode.", true, []param{{"season", "number", true, "The season, or 0 for the whole show."}, {"episode", "number", true, "The episode, or 0 for the whole show."}}, nil, ""},
	{"GET", "/api/shows/{id}/results", inLibrary, "What the latest search for a season or an episode found.", true, []param{forSeason, {"episode", "number", true, "The episode, or 0 for the search of the whole season."}}, nil, "A list of releases with their score, and why each was or wasn't used."},

	{"GET", "/api/lookup/movies", inAdding, "Finds movies on TMDB by title.", true, []param{forWords}, nil, "A list of movies. Those with an id are in the library already."},
	{"GET", "/api/lookup/shows", inAdding, "Finds TV shows on TMDB by title.", true, []param{forWords}, nil, "A list of shows. Those with an id are in the library already."},
	{"GET", "/api/describe/{kind}/{tmdb}", inAdding, "Everything about a title before it's added: its details, and its scores if OMDb is connected. The kind is movies or shows, and tmdb is its number from a lookup.", true, nil, nil, "Its details and scores, and its id if it's in the library already."},
	{"POST", "/api/movies", inAdding, "Adds a movie and looks for it.", false, nil, []param{forTMDB, forProfile, {"later", "yes/no", false, "Only add it, without a search."}}, "The movie."},
	{"POST", "/api/shows", inAdding, "Adds a TV show and looks for its episodes.", false, nil, []param{forTMDB, forProfile, forGet, {"keep", "number", false, "Keep only this many of the latest episodes. 0 keeps them all."}}, "The show."},
	{"PATCH", "/api/movies/{id}", inAdding, "Changes a movie's quality profile.", false, nil, []param{forProfile}, "The movie."},
	{"PATCH", "/api/shows/{id}", inAdding, "Changes a show. Send only what should change.", false, nil, []param{{"profile", "text", false, forProfile.Say}, {"kind", "text", false, "How releases number its episodes: standard, daily or anime."}, {"follow", "yes/no", false, "Get new episodes as they air."}, {"keep", "number", false, "Keep only this many of the latest episodes. 0 keeps them all."}}, "The show."},
	{"PUT", "/api/movies/{id}/wanted", inAdding, "Chooses whether to look for a movie.", false, nil, []param{{"wanted", "yes/no", true, "Whether to get it."}}, "The movie."},
	{"PUT", "/api/shows/{id}/wanted", inAdding, "Chooses whether to get an episode or a whole season.", false, nil, []param{forSeason, {"episode", "number", false, "The episode. Leave it out for the whole season."}, {"wanted", "yes/no", true, "Whether to get it."}}, ""},
	{"PUT", "/api/movies/{id}/title", inAdding, "Lists a movie under another of the names TMDB has for it.", false, nil, []param{{"title", "text", true, "One of its aliases, or its own title."}}, ""},
	{"PUT", "/api/shows/{id}/title", inAdding, "Lists a show under another of the names TMDB has for it.", false, nil, []param{{"title", "text", true, "One of its aliases, or its own title."}}, ""},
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

	{"POST", "/api/movies/{id}/find", inHand, "Starts an interactive search for a movie: everything the indexers have, for a person to choose from. Nothing changes until you use a release.", false, nil, []param{{"words", "text", true, "What to ask the indexers for, such as the title and the year."}}, "The search, with its ID. It goes on after the answer."},
	{"GET", "/api/movies/{id}/find/{find}", inHand, "How an interactive search is getting on. Ask about once a second, until working is empty.", true, nil, nil, "The releases found, each with a key, its score and where it's cached. Then the files of an opened release, and how using it went."},
	{"POST", "/api/movies/{id}/find/{find}/open", inHand, "Looks at the files of a release. Some have to be added to the debrid account for that.", false, nil, []param{{"key", "number", true, "The release's key in the search."}}, "The search. Follow it as above until opened has the files."},
	{"POST", "/api/movies/{id}/find/{find}/times", inHand, "Reads how long the files of the opened release run. That adds the release to the debrid account if it isn't there yet. In a big pack, the first time reads some of the files and the next time the rest.", false, nil, []param{{"key", "number", true, "The opened release's key."}}, "The search. Follow it as above until times in opened is no longer reading. Each file then has its seconds."},
	{"POST", "/api/movies/{id}/find/{find}/use", inHand, "Links files of the opened release.", false, nil, []param{{"key", "number", true, "The opened release's key."}, {"files", "list", true, "The files to use, as opened gave them, with movie set to true for the right one."}, {"anyway", "yes/no", false, "Replace files even while someone is playing them."}}, "The search. Follow it as above until done says how it went."},
	{"DELETE", "/api/movies/{id}/find/{find}", inHand, "Ends an interactive search. Otherwise it's forgotten after two hours.", false, nil, nil, ""},
	{"POST", "/api/shows/{id}/find", inHand, "Starts an interactive search for a show: everything the indexers have, for a person to choose from. Nothing changes until you use a release.", false, nil, []param{{"words", "text", true, "What to ask the indexers for, such as the title and the season."}}, "The search, with its ID. It goes on after the answer."},
	{"GET", "/api/shows/{id}/find/{find}", inHand, "How an interactive search is getting on. Ask about once a second, until working is empty.", true, nil, nil, "The releases found, each with a key, its score and where it's cached. Then the files of an opened release, and how using it went."},
	{"POST", "/api/shows/{id}/find/{find}/open", inHand, "Looks at the files of a release. Some have to be added to the debrid account for that.", false, nil, []param{{"key", "number", true, "The release's key in the search."}, {"season", "number", false, "In a big pack, the season whose running times are read first."}}, "The search. Follow it as above until opened has the files."},
	{"POST", "/api/shows/{id}/find/{find}/times", inHand, "Reads how long the files of the opened release run. That adds the release to the debrid account if it isn't there yet. In a big pack, the first time reads some of the files and the next time the rest.", false, nil, []param{{"key", "number", true, "The opened release's key."}, {"season", "number", false, "The season to read first."}}, "The search. Follow it as above until times in opened is no longer reading. Each file then has its seconds."},
	{"POST", "/api/shows/{id}/find/{find}/use", inHand, "Links files of the opened release.", false, nil, []param{{"key", "number", true, "The opened release's key."}, {"files", "list", true, "The files to use, as opened gave them, each with its season and episodes."}, {"anyway", "yes/no", false, "Replace files even while someone is playing them."}}, "The search. Follow it as above until done says how it went."},
	{"DELETE", "/api/shows/{id}/find/{find}", inHand, "Ends an interactive search. Otherwise it's forgotten after two hours.", false, nil, nil, ""},

	{"GET", "/api/files/folders", inFolders, "Compares every title's folder with what's on record, by the names of the files. Nothing changes.", true, nil, nil, "The titles that differ, and folders that belong to no title."},
	{"GET", "/api/mounts/folders", inFolders, "Finds release folders in the mounts by the words in their names.", true, []param{{"q", "text", true, "Words from the name of the release."}}, nil, "Up to 50 folders, each with its path."},
	{"GET", "/api/movies/{id}/folder", inFolders, "Compares a movie's folder with what's on record. Nothing changes.", true, []param{{"from", "text", false, "A folder in a mount to look in instead, from /api/mounts/folders."}}, nil, "Files Cachearr doesn't know (found), with what each seems to be, and files that are missing (gone)."},
	{"POST", "/api/movies/{id}/folder/apply", inFolders, "Settles what a folder check found, at most 100 files at a time.", false, nil, []param{{"add", "list", false, "Files to use, each with path, season, episodes, more (the paths of an episode's other parts), rename (give it Cachearr's name) and replace (even if there's a file already)."}, {"gone", "list", false, "What to do about missing files, each with season, episodes and do: restore, search or stop."}, {"from", "text", false, "The folder in a mount, if the files are there."}, {"last", "yes/no", false, "Send true with the last of several calls, so media servers are told once."}}, "How many were done, and which weren't, with why."},
	{"GET", "/api/shows/{id}/folder", inFolders, "Compares a show's folder with what's on record. Nothing changes.", true, []param{{"from", "text", false, "A folder in a mount to look in instead, from /api/mounts/folders."}}, nil, "Files Cachearr doesn't know (found), with what each seems to be, and files that are missing (gone)."},
	{"POST", "/api/shows/{id}/folder/apply", inFolders, "Settles what a folder check found, at most 100 files at a time.", false, nil, []param{{"add", "list", false, "Files to use, each with path, season, episodes, more (the paths of an episode's other parts), rename (give it Cachearr's name) and replace (even if there's a file already)."}, {"gone", "list", false, "What to do about missing files, each with season, episodes and do: restore, search or stop."}, {"from", "text", false, "The folder in a mount, if the files are there."}, {"last", "yes/no", false, "Send true with the last of several calls, so media servers are told once."}}, "How many were done, and which weren't, with why."},
	{"POST", "/api/shows/{id}/confirm", inFolders, "Says that an episode's file is the right one, where Cachearr has doubts.", false, nil, []param{forSeason, {"number", "number", true, "The episode."}}, ""},
	{"POST", "/api/shows/{id}/order", inFolders, "Puts a season's files with the right episodes. It goes on after the answer.", false, nil, []param{forSeason, {"anyway", "yes/no", false, "Even while someone is playing one of them."}}, ""},
	{"POST", "/api/shows/{id}/backups/forget", inFolders, "Forgets backups that hold the wrong episode. Nothing is deleted from the debrid accounts.", false, nil, []param{{"ids", "list", true, "The IDs of the backups, from the show's suspects."}}, "How many were forgotten."},
	{"POST", "/api/shows/{id}/backups/keep", inFolders, "Says that backups in question are right after all.", false, nil, []param{{"ids", "list", true, "The IDs of the backups, from the show's suspects."}}, ""},

	{"GET", "/api/requests", inRequests, "Requests. People who can't approve them only see their own.", true, nil, nil, ""},
	{"GET", "/api/requests/{id}", inRequests, "The title that a request is about.", true, nil, nil, ""},
	{"POST", "/api/requests", inRequests, "Asks for a movie or a show.", false, nil, []param{{"kind", "text", true, "movie or show."}, forTMDB, {"get", "text", false, "For a show, which episodes: all, latest, new or first."}}, "The request."},
	{"DELETE", "/api/requests/{id}", inRequests, "Takes back a request of your own.", false, nil, nil, ""},
	{"POST", "/api/requests/{id}/approve", inRequests, "Approves a request.", false, nil, []param{forProfile, {"get", "text", false, "For a show, which episodes: all, latest, new, first or none."}, {"later", "yes/no", false, "For a movie, only add it, without a search."}}, ""},
	{"POST", "/api/requests/{id}/decline", inRequests, "Declines a request.", false, nil, []param{{"reason", "text", false, "Why, for whoever asked."}}, ""},

	{"GET", "/api/me/viewing", inNews, "How much the key's owner watched lately, if they keep a history.", true, []param{{"span", "text", false, "days for the last 7 days, weeks for the last 4 weeks, or months for the last 12 months."}}, nil, "Time in seconds and titles finished for each day, week or month, and the most watched shows."},
	{"GET", "/api/me/viewings", inNews, "What the key's owner watched, newest first, if they keep a history.", true, []param{{"q", "text", false, "Words from the title."}, {"kind", "text", false, "movie or episode."}, {"show", "text", false, "The exact title of a show."}, {"server", "text", false, "The name of a media server."}, {"from", "text", false, "The first day, as in 2026-12-29."}, {"to", "text", false, "The last day."}, {"skip", "number", false, "How many to skip, for the next page of 100."}}, nil, "A list of viewings, and the totals of all that match."},
	{"GET", "/api/playing", inNews, "What's being played on your media servers right now.", true, nil, nil, ""},
	{"GET", "/api/inbox", inNews, "The latest notifications.", true, nil, nil, ""},
	{"GET", "/api/inbox/unread", inNews, "How many notifications are unread.", true, nil, nil, ""},
	{"GET", "/api/activity", inNews, "What people and Cachearr have done, newest first.", true, []param{{"before", "number", false, "Only entries older than this ID, for the next page."}}, nil, ""},
	{"POST", "/api/activity/search", inNews, "Searches everything people and Cachearr have done, newest first. Only for admins.", true, nil, []param{{"words", "list", false, "Words that must all be there, each as {\"text\": \"word\"}."}, {"actor", "text", false, "The username of who did it."}, {"actions", "list", false, "Only these actions, as entries name them."}, {"from", "number", false, "Not before this time."}, {"to", "number", false, "Not after this time."}, {"before", "number", false, "Only entries older than this ID, for the next page."}}, "Up to 50 entries."},
	{"POST", "/api/inbox/read", inNews, "Marks notifications as read.", false, nil, []param{{"ids", "list", true, "The IDs of the notifications."}}, ""},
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
	if strings.HasPrefix(key, auth.KeyPrefix) { // before the key is looked at, so a refusal tells nothing about it
		if err := s.keyMayReach(r.Request); err != nil {
			return nil, err
		}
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
func (s *Server) guide(ctx context.Context, u *auth.User) (any, error) {
	now, err := s.reach(ctx)
	if err != nil {
		return nil, err
	}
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
	return map[string]any{"calls": list, "tools": can, "reach": now}, nil
}
