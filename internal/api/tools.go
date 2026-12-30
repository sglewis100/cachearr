package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"cachearr/internal/auth"
)

// tool is something an AI app can do. Its calls decide who may use it.
type tool struct {
	name, title, say string
	calls            []string // from opened
	args             []arg
	ruins            bool // it removes something
	do               func(c *caller, a args) (any, error)
}

type arg struct {
	name, kind string // string, integer or boolean
	must       bool
	say        string
	of         []string // the only values it can have
}

type args map[string]any

func (a args) text(k string) string { v, _ := a[k].(string); return strings.TrimSpace(v) }
func (a args) on(k string) bool     { v, _ := a[k].(bool); return v }
func (a args) has(k string) bool    { _, ok := a[k]; return ok }
func (a args) number(k string) int  { v, _ := a[k].(float64); return int(v) }

// path is where the title that kind and id name is found.
func (a args) path() string {
	return "/api/" + a.text("kind") + "s/" + url.PathEscape(a.text("id"))
}

func (t *tool) reads() bool {
	return !slices.ContainsFunc(t.calls, func(c string) bool { return !openAt[c].Reads })
}

// toolsFor lists the tools a person's key can use.
func (s *Server) toolsFor(u *auth.User, write bool) []*tool {
	need := map[string]auth.Permission{}
	for _, rt := range s.routes() {
		need[rt.method+" "+rt.path] = rt.need
	}
	var out []*tool
	for _, t := range tools {
		if !write && !t.reads() || slices.ContainsFunc(t.calls, func(c string) bool { return need[c] != signedIn && !u.Can(need[c]) }) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (t *tool) describe() map[string]any {
	props, must := map[string]any{}, []string{}
	for _, a := range t.args {
		p := map[string]any{"type": a.kind, "description": a.say}
		if a.of != nil {
			p["enum"] = a.of
		}
		if props[a.name] = p; a.must {
			must = append(must, a.name)
		}
	}
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(must) > 0 {
		schema["required"] = must
	}
	return map[string]any{"name": t.name, "title": t.title, "description": t.say, "inputSchema": schema,
		"annotations": map[string]any{"title": t.title, "readOnlyHint": t.reads(), "destructiveHint": t.ruins, "openWorldHint": false}}
}

// read checks the arguments, and says what's wrong with them in words the app can act on.
func (t *tool) read(raw json.RawMessage) (args, string) {
	a := args{}
	if len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &a) != nil {
		return nil, "The arguments must be an object."
	}
	for k, v := range a {
		n := slices.IndexFunc(t.args, func(x arg) bool { return x.name == k })
		if n < 0 {
			return nil, "There's no argument called " + k + "."
		}
		if v == nil { // left out, in effect
			delete(a, k)
			continue
		}
		ok := false
		switch x := v.(type) {
		case string:
			ok = t.args[n].kind == "string" && (t.args[n].of == nil || slices.Contains(t.args[n].of, x))
		case bool:
			ok = t.args[n].kind == "boolean"
		case float64:
			ok = t.args[n].kind == "integer" && x == float64(int32(x)) && x >= 0
		}
		if !ok {
			want := map[string]string{"string": "text", "integer": "a whole number", "boolean": "true or false"}[t.args[n].kind]
			if t.args[n].of != nil {
				want = "one of " + strings.Join(t.args[n].of, ", ")
			}
			return nil, k + " must be " + want + "."
		}
	}
	for _, x := range t.args {
		if x.must && (!a.has(x.name) || x.kind == "string" && a.text(x.name) == "") {
			return nil, x.name + " is needed."
		}
	}
	return a, ""
}

var (
	aKind    = arg{"kind", "string", true, "Whether it's a movie or a TV show.", []string{"movie", "show"}}
	anID     = arg{"id", "string", true, "The title's id in the library, from search_library.", nil}
	aTMDB    = arg{"tmdb_id", "integer", true, "The title's number on TMDB, from find_title.", nil}
	aProfile = arg{"profile", "string", false, "The id of a quality profile, from quality_profiles. Leave it out for the usual one.", nil}
	aSeason  = arg{"season", "integer", false, "The season. Specials are season 0.", nil}
	anEp     = arg{"episode", "integer", false, "The episode in that season.", nil}
	aGet     = arg{"get", "string", false, "For a show, which episodes: all, latest (the latest season), new (only as they air) or first (the first season). all if left out.", []string{"all", "latest", "new", "first"}}
)

const most = 50 // of anything in one answer

type found map[string]any

func capped(name string, list []any, total int) found {
	f := found{name: list}
	if total > len(list) {
		f["shown"], f["total"] = len(list), total
	}
	return f
}

// stamp turns seconds into a time that can be read, or nothing.
func stamp(v any) any {
	if n, _ := v.(float64); n > 0 {
		return time.Unix(int64(n), 0).UTC().Format(time.RFC3339)
	}
	return nil
}

// pick takes only some fields of an object, and leaves out empty ones. "a:b" gives a the name b.
func pick(from map[string]any, names ...string) found {
	out := found{}
	for _, n := range names {
		at, to, ok := strings.Cut(n, ":")
		if !ok {
			to = at
		}
		v := from[at]
		if strings.HasSuffix(at, "At") || at == "since" || at == "until" || at == "at" {
			v = stamp(v)
		}
		switch x := v.(type) {
		case nil:
			continue
		case string:
			if x == "" {
				continue
			}
		case []any:
			if len(x) == 0 {
				continue
			}
		}
		out[to] = v
	}
	return out
}

func inner(from map[string]any, name string) map[string]any {
	m, _ := from[name].(map[string]any)
	return m
}

func listOf(from map[string]any, name string) []map[string]any {
	l, _ := from[name].([]any)
	out := []map[string]any{}
	for _, x := range l {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func aFile(c map[string]any) any {
	if c == nil {
		return nil
	}
	return pick(c, "title:release", "service", "size:bytes", "score", "health", "trouble", "doubt", "linkedAt:linked", "manual:chosen_by_hand")
}

func aRelease(r map[string]any) any {
	return pick(r, "title:release", "hash", "indexer", "size:bytes", "score", "service:cached_on", "reason:not_used_because", "covers:holds")
}

func firstOf(list []map[string]any, n int, say func(map[string]any) any) []any {
	out := []any{}
	for _, x := range list[:min(len(list), n)] {
		out = append(out, say(x))
	}
	return out
}

func matches(info map[string]any, query string) bool {
	all := fmt.Sprint(info["title"], " ", info["listedTitle"], " ", info["originalTitle"], " ", info["aliases"], " ", info["year"])
	all = strings.ToLower(all)
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return true
}

func (c *caller) usual(profile string) (string, error) {
	if profile != "" {
		return profile, nil
	}
	set, err := c.s.Library.Settings(c.r.Context())
	return set.Profile, err
}

var tools = []*tool{
	{"search_library", "Search the library", "Finds movies and TV shows in the library, with how much of each is ready to watch. Without a query it lists everything, a page at a time.", []string{"GET /api/movies", "GET /api/shows"},
		[]arg{{"query", "string", false, "Words from the title, or a year.", nil}, {"kind", "string", false, "Only movies or only shows.", []string{"movie", "show"}}, {"skip", "integer", false, "How many results to skip.", nil}}, false,
		func(c *caller, a args) (any, error) {
			out := []any{}
			if a.text("kind") != "show" {
				var list []map[string]any
				if err := c.call(c.r.Context(), "GET", "/api/movies", nil, &list); err != nil {
					return nil, err
				}
				for _, m := range list {
					if i := inner(m, "info"); matches(i, a.text("query")) {
						x := pick(i, "title", "year", "tmdbId:tmdb_id")
						x["kind"], x["id"], x["status"] = "movie", m["id"], m["status"]
						if note := m["note"]; note != "" {
							x["note"] = note
						}
						out = append(out, x)
					}
				}
			}
			if a.text("kind") != "movie" {
				var list []map[string]any
				if err := c.call(c.r.Context(), "GET", "/api/shows", nil, &list); err != nil {
					return nil, err
				}
				for _, m := range list {
					if i := inner(m, "info"); matches(i, a.text("query")) {
						x := pick(i, "title", "year", "tmdbId:tmdb_id")
						x["kind"], x["id"] = "show", m["id"]
						x["episodes_ready"], x["episodes_missing"], x["episodes_broken"], x["episodes_to_come"] = m["ready"], m["missing"], m["broken"], m["unaired"]
						out = append(out, x)
					}
				}
			}
			total := len(out)
			out = out[min(a.number("skip"), total):]
			f := capped("titles", out[:min(len(out), most)], len(out))
			f["total"] = total
			return f, nil
		}},
	{"get_title", "Look at a title", "Everything about one movie or show in the library: its file or episodes, what's missing and why, and when it's searched for next. For a show, name a season to see its episodes.", []string{"GET /api/movies/{id}", "GET /api/shows/{id}"},
		[]arg{aKind, anID, aSeason}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", a.path(), nil, &d); err != nil {
				return nil, err
			}
			i := inner(d, "info")
			x := pick(i, "title", "year", "tmdbId:tmdb_id", "imdbId:imdb_id", "overview", "genres", "rating", "runtime:minutes", "directors", "creators", "networks", "cinema", "digital", "physical", "first:first_aired", "stage")
			x["kind"], x["id"], x["profile"] = a["kind"], d["id"], d["profile"]
			if a.text("kind") == "movie" {
				for k, v := range pick(d, "status", "note", "searchedAt:last_searched", "nextAt:next_search") {
					x[k] = v
				}
				x["file"], x["backups"] = aFile(inner(d, "copy")), len(listOf(d, "backups"))
				x["search_results"] = firstOf(listOf(d, "results"), 10, aRelease)
				return x, nil
			}
			seasons := []any{}
			for _, s := range listOf(d, "seasons") {
				es := listOf(s, "episodes")
				if a.has("season") {
					if s["number"] == a["season"] {
						x["season"] = pick(s, "number", "note", "progress", "searchedAt:last_searched")
						x["episodes"] = firstOf(es, len(es), func(e map[string]any) any {
							o := pick(e, "number", "title", "aired", "status", "note", "nextAt:next_search")
							if f := aFile(inner(e, "copy")); f != nil {
								o["file"] = f
							}
							return o
						})
						return x, nil
					}
					continue
				}
				n := map[string]int{}
				for _, e := range es {
					n[fmt.Sprint(e["status"])]++
				}
				o := pick(s, "number", "note", "progress")
				o["episodes"], o["by_status"] = len(es), n
				seasons = append(seasons, o)
			}
			if a.has("season") {
				return nil, &refusal{"That show has no such season."}
			}
			x["seasons"], x["gets_new_episodes"] = seasons, d["follow"]
			return x, nil
		}},
	{"find_title", "Find a title on TMDB", "Finds movies or TV shows on TMDB, for adding or requesting one. Those with an id are in the library already.", []string{"GET /api/lookup/movies", "GET /api/lookup/shows"},
		[]arg{aKind, {"query", "string", true, "The title. A year narrows it down.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", "/api/lookup/"+a.text("kind")+"s?q="+url.QueryEscape(a.text("query")), nil, &list)
			return capped("titles", firstOf(list, 20, func(m map[string]any) any { return pick(m, "tmdbId:tmdb_id", "title", "year", "overview", "id") }), len(list)), err
		}},
	{"add_title", "Add a title", "Adds a movie or a show to the library and starts looking for it.", []string{"POST /api/movies", "POST /api/shows", "GET /api/profiles"},
		[]arg{aKind, aTMDB, aProfile, aGet}, false,
		func(c *caller, a args) (any, error) {
			p, err := c.usual(a.text("profile"))
			if err != nil {
				return nil, err
			}
			body := map[string]any{"tmdbId": a.number("tmdb_id"), "profile": p}
			if a.text("kind") == "show" {
				if body["get"] = "all"; a.has("get") {
					body["get"] = a.text("get")
				}
			}
			var d map[string]any
			if err := c.call(c.r.Context(), "POST", "/api/"+a.text("kind")+"s", body, &d); err != nil {
				return nil, err
			}
			x := pick(inner(d, "info"), "title", "year")
			x["id"], x["kind"], x["note"] = d["id"], a["kind"], "Added. Cachearr is looking for it now, so use get_title in a minute to see how that went."
			return x, nil
		}},
	{"search_now", "Search for a file", "Searches right away for a movie, an episode, a season, or everything a show is missing. It runs in the background.", []string{"POST /api/movies/{id}/search", "POST /api/shows/{id}/search"},
		[]arg{aKind, anID, aSeason, anEp, {"hash", "string", false, "Use this release from search_results, rather than the best one.", nil}}, false,
		func(c *caller, a args) (any, error) {
			body := map[string]any{}
			for _, k := range []string{"season", "episode", "hash"} {
				if a.has(k) {
					body[k] = a[k]
				}
			}
			if a.text("kind") == "movie" && (a.has("season") || a.has("episode")) {
				return nil, &refusal{"A movie has no seasons or episodes."}
			}
			if a.has("episode") && !a.has("season") {
				return nil, &refusal{"Name the season as well."}
			}
			return "The search has started. Use get_title in a minute to see how it went.", c.call(c.r.Context(), "POST", a.path()+"/search", body, nil)
		}},
	{"search_results", "See search results", "What the latest search for a season or an episode found, and why each release was or wasn't used. For a movie, get_title has them.", []string{"GET /api/shows/{id}/results"},
		[]arg{{"id", "string", true, "The show's id.", nil}, {"season", "integer", true, aSeason.say, nil}, {"episode", "integer", false, "The episode. Leave it out for the search of the whole season.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", fmt.Sprintf("/api/shows/%s/results?season=%d&episode=%d", url.PathEscape(a.text("id")), a.number("season"), a.number("episode")), nil, &list)
			return capped("results", firstOf(list, 25, aRelease), len(list)), err
		}},
	{"set_wanted", "Choose what to get", "Chooses whether to get a movie, a season or an episode. Turning it off stops the searches and keeps a file that's there.", []string{"PUT /api/movies/{id}/wanted", "PUT /api/shows/{id}/wanted"},
		[]arg{aKind, anID, {"wanted", "boolean", true, "Whether to get it.", nil}, aSeason, anEp}, false,
		func(c *caller, a args) (any, error) {
			body := map[string]any{"wanted": a["wanted"]}
			if a.text("kind") == "show" {
				if !a.has("season") {
					return nil, &refusal{"Name the season as well."}
				}
				if body["season"] = a["season"]; a.has("episode") {
					body["episode"] = a["episode"]
				}
			}
			return "Saved.", c.call(c.r.Context(), "PUT", a.path()+"/wanted", body, nil)
		}},
	{"fix_file", "Fix a file", "Checks the file of a movie or an episode and replaces it if it's broken. Say it's wrong to replace one that plays but is the wrong video or a bad copy.", []string{"POST /api/movies/{id}/fix", "POST /api/shows/{id}/fix"},
		[]arg{aKind, anID, aSeason, anEp, {"wrong", "boolean", false, "It's the wrong video or a bad copy.", nil}}, false,
		func(c *caller, a args) (any, error) {
			body := map[string]any{"wrong": a.on("wrong")}
			if a.text("kind") == "show" {
				if !a.has("season") || !a.has("episode") {
					return nil, &refusal{"Name the season and the episode."}
				}
				body["season"], body["episode"] = a["season"], a["episode"]
			}
			return "Cachearr is working on it. Use get_title in a minute to see how it went.", c.call(c.r.Context(), "POST", a.path()+"/fix", body, nil)
		}},
	{"remove_title", "Remove a title", "Takes a movie or a whole show out of the library. Nothing is deleted from the debrid accounts. Only use this when the person clearly asked for it.", []string{"DELETE /api/movies/{id}", "DELETE /api/shows/{id}"},
		[]arg{aKind, anID}, true,
		func(c *caller, a args) (any, error) {
			return "Removed.", c.call(c.r.Context(), "DELETE", a.path(), nil, nil)
		}},
	{"wanted", "See what's missing", "Movies and episodes that are out and wanted but have no file, with why, and when each is searched for next.", []string{"GET /api/wanted"},
		[]arg{{"query", "string", false, "Words from the title.", nil}, {"skip", "integer", false, "How many to skip.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var list, some []map[string]any
			if err := c.call(c.r.Context(), "GET", "/api/wanted", nil, &list); err != nil {
				return nil, err
			}
			for _, m := range list {
				if matches(m, a.text("query")) {
					some = append(some, m)
				}
			}
			total := len(some)
			f := capped("missing", firstOf(some[min(a.number("skip"), total):], most, func(m map[string]any) any {
				x := pick(m, "kind", "id", "title", "year", "name:episode_title", "aired", "note:why", "searchedAt:last_searched", "nextAt:next_search")
				if m["kind"] == "episode" {
					x["season"], x["episode"] = m["season"], m["number"]
				}
				if m["working"] == true {
					x["searching_now"] = true
				}
				return x
			}), total)
			f["total"] = total
			return f, nil
		}},
	{"calendar", "See what comes out", "Movies and episodes that come out between two days.", []string{"GET /api/calendar"},
		[]arg{{"from", "string", false, "The first day, as in 2026-12-29. Today if left out.", nil}, {"to", "string", false, "The last day. A week later if left out.", nil}}, false,
		func(c *caller, a args) (any, error) {
			from, to := a.text("from"), a.text("to")
			if from == "" {
				from = time.Now().Format(time.DateOnly)
			}
			if d, err := time.Parse(time.DateOnly, from); to == "" && err == nil {
				to = d.AddDate(0, 0, 7).Format(time.DateOnly)
			}
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", "/api/calendar?from="+url.QueryEscape(from)+"&to="+url.QueryEscape(to), nil, &list)
			return capped("dates", firstOf(list, 100, func(m map[string]any) any {
				x := pick(m, "day", "kind", "id", "title", "release", "name:episode_title", "status")
				if m["kind"] == "episode" {
					x["season"], x["episode"] = m["season"], m["number"]
				}
				return x
			}), len(list)), err
		}},
	{"now_playing", "See what's playing", "What's being played on the media servers right now.", []string{"GET /api/playing"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var v any
			err := c.call(c.r.Context(), "GET", "/api/playing", nil, &v)
			return found{"servers": v}, err
		}},
	{"file_health", "Check file health", "Broken files, files worth checking, backups and upgrades.", []string{"GET /api/files"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", "/api/files", nil, &d); err != nil {
				return nil, err
			}
			bad, odd := listOf(d, "problems"), listOf(d, "doubts")
			x := pick(d, "total:files", "read:read_lately", "trouble", "paused:repairs_paused", "reason")
			x["broken"] = firstOf(bad, most, func(m map[string]any) any { return pick(m, "id", "title", "part", "text:what", "state", "since") })
			x["worth_checking"] = firstOf(odd, most, func(m map[string]any) any { return pick(m, "id", "title", "part", "text:why") })
			x["backups"], x["upgrades"] = pick(inner(d, "backups"), "files", "covered", "missing"), pick(inner(d, "upgrades"), "files:below_target", "done:in_last_30_days")
			return x, nil
		}},
	{"blacklist", "See the blacklist", "Releases that aren't used, and why.", []string{"GET /api/blacklist"},
		[]arg{{"query", "string", false, "Words from the release's title or the reason.", nil}, {"all", "boolean", false, "Also those a service refused for good, which can't be allowed again.", nil}}, false,
		func(c *caller, a args) (any, error) {
			kind := "open"
			if a.on("all") {
				kind = ""
			}
			var d map[string]any
			err := c.call(c.r.Context(), "GET", "/api/blacklist?kind="+kind+"&q="+url.QueryEscape(a.text("query")), nil, &d)
			f := found{"releases": firstOf(listOf(d, "items"), most, func(m map[string]any) any {
				return pick(m, "title:release", "service", "hash", "reason:why", "until", "kind")
			}), "total": d["total"]}
			return f, err
		}},
	{"allow_release", "Allow a release again", "Takes a release off the blacklist, so searches may use it again.", []string{"POST /api/blacklist/allow"},
		[]arg{{"service", "string", true, "The service from blacklist, or *.", nil}, {"hash", "string", true, "The hash from blacklist.", nil}}, false,
		func(c *caller, a args) (any, error) {
			return "It may be used again from the next search.", c.call(c.r.Context(), "POST", "/api/blacklist/allow", map[string]any{"service": a.text("service"), "hash": a.text("hash")}, nil)
		}},
	{"requests", "See requests", "Who asked for which movies and shows, and what came of it.", []string{"GET /api/requests"},
		[]arg{{"status", "string", false, "Only those with this status.", []string{"pending", "approved", "declined"}}}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			var some []map[string]any
			if err := c.call(c.r.Context(), "GET", "/api/requests", nil, &d); err != nil {
				return nil, err
			}
			for _, m := range listOf(d, "list") {
				if s := a.text("status"); s == "" || s == m["status"] {
					some = append(some, m)
				}
			}
			return capped("requests", firstOf(some, most, func(m map[string]any) any {
				return pick(m, "id", "kind", "title", "year", "get:episodes", "status", "state", "reason", "titleId:library_id", "username:asked_by", "createdAt:asked", "decidedBy:decided_by")
			}), len(some)), nil
		}},
	{"request_title", "Request a title", "Asks for a movie or a show, for someone to approve. People who manage the library can use add_title instead.", []string{"POST /api/requests"},
		[]arg{aKind, aTMDB, aGet}, false,
		func(c *caller, a args) (any, error) {
			body := map[string]any{"kind": a["kind"], "tmdbId": a.number("tmdb_id")}
			if a.text("kind") == "show" {
				if body["get"] = "all"; a.has("get") {
					body["get"] = a.text("get")
				}
			}
			var d map[string]any
			err := c.call(c.r.Context(), "POST", "/api/requests", body, &d)
			return pick(d, "id", "title", "year", "status"), err
		}},
	{"approve_request", "Approve a request", "Approves a request, which adds the title and looks for it.", []string{"POST /api/requests/{id}/approve", "GET /api/requests"},
		[]arg{{"id", "string", true, "The request's id.", nil}, aProfile, {"get", "string", false, "For a show, which episodes to get. What they asked for if left out.", aGet.of}}, false,
		func(c *caller, a args) (any, error) {
			p, err := c.usual(a.text("profile"))
			if err != nil {
				return nil, err
			}
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", "/api/requests", nil, &d); err != nil {
				return nil, err
			}
			list := listOf(d, "list")
			n := slices.IndexFunc(list, func(m map[string]any) bool { return m["id"] == a.text("id") })
			if n < 0 {
				return nil, &refusal{"There's no such request."}
			}
			body := map[string]any{"profile": p, "get": list[n]["get"]}
			if a.has("get") {
				body["get"] = a.text("get")
			}
			return "Approved. Cachearr is looking for it now.", c.call(c.r.Context(), "POST", "/api/requests/"+url.PathEscape(a.text("id"))+"/approve", body, nil)
		}},
	{"decline_request", "Decline a request", "Declines a request, with a reason for whoever asked.", []string{"POST /api/requests/{id}/decline"},
		[]arg{{"id", "string", true, "The request's id.", nil}, {"reason", "string", false, "Why.", nil}}, false,
		func(c *caller, a args) (any, error) {
			return "Declined.", c.call(c.r.Context(), "POST", "/api/requests/"+url.PathEscape(a.text("id"))+"/decline", map[string]any{"reason": a.text("reason")}, nil)
		}},
	{"notifications", "See notifications", "The latest news: what's ready, what broke, and what needs attention.", []string{"GET /api/inbox"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var d map[string]any
			err := c.call(c.r.Context(), "GET", "/api/inbox", nil, &d)
			list := listOf(d, "items")
			return capped("notifications", firstOf(list, most, func(m map[string]any) any { return pick(m, "title", "text", "kind", "at", "read") }), len(list)), err
		}},
	{"activity", "See the activity log", "What people and Cachearr have done, newest first.", []string{"GET /api/activity"},
		[]arg{{"before", "integer", false, "Only entries older than this id, for the next page.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", fmt.Sprint("/api/activity?before=", a.number("before")), nil, &list)
			return found{"entries": firstOf(list, most, func(m map[string]any) any { return pick(m, "id", "at", "actor:who", "action", "subject", "detail") })}, err
		}},
	{"quality_profiles", "See quality profiles", "The quality profiles that a title can have.", []string{"GET /api/profiles"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", "/api/profiles", nil, &list)
			return found{"profiles": firstOf(list, most, func(m map[string]any) any { return pick(m, "id", "name", "description") })}, err
		}},
}
