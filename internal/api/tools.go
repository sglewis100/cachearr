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
	aKind      = arg{"kind", "string", true, "Whether it's a movie or a TV show.", []string{"movie", "show"}}
	anID       = arg{"id", "string", true, "The title's id in the library, from search_library.", nil}
	aTMDB      = arg{"tmdb_id", "integer", true, "The title's number on TMDB, from find_title.", nil}
	aProfile   = arg{"profile", "string", false, "The id of a quality profile, from quality_profiles. Leave it out for the usual one.", nil}
	aSeason    = arg{"season", "integer", false, "The season. Specials are season 0.", nil}
	aGetAny    = arg{"get", "string", false, "For a show, which episodes: all, latest (the latest season), new (only as they air), first (the first season) or none.", []string{"all", "latest", "new", "first", "none"}}
	aLater     = arg{"later", "boolean", false, "For a movie, only add it, without a search.", nil}
	aKeep      = arg{"keep", "integer", false, "For a show, keep only this many of the latest episodes. 0 keeps them all.", nil}
	aSearch    = arg{"search", "string", true, "The search's id, from interactive_search.", nil}
	aNumber    = arg{"release", "integer", true, "The release's number in the search.", nil}
	aFilter    = arg{"query", "string", false, "Only releases with these words in their name.", nil}
	onlyCached = arg{"cached_only", "boolean", false, "Only releases that are ready to stream.", nil}
	anyway     = arg{"anyway", "boolean", false, "Replace a file even while someone is playing it. Ask the person first.", nil}
	anEp       = arg{"episode", "integer", false, "The episode in that season.", nil}
	aGet       = arg{"get", "string", false, "For a show, which episodes: all, latest (the latest season), new (only as they air) or first (the first season). all if left out.", []string{"all", "latest", "new", "first"}}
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

func aLookup(m map[string]any) any {
	return pick(m, "tmdbId:tmdb_id", "title", "year", "overview", "id")
}

func anEvent(m map[string]any) any {
	return pick(m, "id", "at", "actor:who", "action", "subject", "detail")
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

var tools = slices.Concat(basic, everyday)

var basic = []*tool{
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
	{"get_title", "Look at a title", "Everything about one movie or show in the library: plot, cast, people behind it, scores, its file or episodes, what's missing and why, and when it's searched for next. For a show, name a season to see its episodes. Next, use episode_details for one episode, and file_details for audio and subtitles.", []string{"GET /api/movies/{id}", "GET /api/shows/{id}", "GET /api/movies/{id}/scores", "GET /api/shows/{id}/scores"},
		[]arg{aKind, anID, aSeason}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", a.path(), nil, &d); err != nil {
				return nil, err
			}
			i := inner(d, "info")
			x := about(i)
			x["kind"], x["id"], x["profile"] = a["kind"], d["id"], d["profile"]
			if !a.has("season") {
				var more map[string]any
				if err := c.call(c.r.Context(), "GET", a.path()+"/scores", nil, &more); err == nil { // the rest is worth having without
					addScores(x, inner(more, "scores"))
				}
			}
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
						x["season"] = pick(s, "number", "note", "progress", "searchedAt:last_searched", "order:files_in_doubt")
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
				o := pick(s, "number", "note", "progress", "order:files_in_doubt")
				o["episodes"], o["by_status"] = len(es), n
				seasons = append(seasons, o)
			}
			if a.has("season") {
				return nil, &refusal{"That show has no such season."}
			}
			x["seasons"], x["gets_new_episodes"] = seasons, d["follow"]
			if l := listOf(d, "suspects"); len(l) > 0 {
				x["backups_in_question"] = firstOf(l, most, func(m map[string]any) any { return pick(m, "season", "number:episode", "service", "file") })
			}
			return x, nil
		}},
	{"find_title", "Find a title on TMDB", "Finds movies or TV shows on TMDB, for adding or requesting one. Those with an id are in the library already.", []string{"GET /api/lookup/movies", "GET /api/lookup/shows"},
		[]arg{aKind, {"query", "string", true, "The title. A year narrows it down.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", "/api/lookup/"+a.text("kind")+"s?q="+url.QueryEscape(a.text("query")), nil, &list)
			return capped("titles", firstOf(list, 20, aLookup), len(list)), err
		}},
	{"add_title", "Add a title", "Adds a movie or a show to the library and starts looking for it.", []string{"POST /api/movies", "POST /api/shows", "GET /api/profiles"},
		[]arg{aKind, aTMDB, aProfile, aGetAny, aLater, aKeep}, false,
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
				if a.has("keep") {
					body["keep"] = a["keep"]
				}
			} else if a.has("later") {
				body["later"] = a["later"]
			}
			var d map[string]any
			if err := c.call(c.r.Context(), "POST", "/api/"+a.text("kind")+"s", body, &d); err != nil {
				return nil, err
			}
			x := pick(inner(d, "info"), "title", "year")
			x["id"], x["kind"], x["note"] = d["id"], a["kind"], "Added. Cachearr is looking for it now, so use get_title in a minute to see how that went."
			if a.on("later") && a.text("kind") == "movie" || a.text("get") == "none" {
				x["note"] = "Added, without a search."
			}
			return x, nil
		}},
	{"search_now", "Search for a file", "Searches right away for a movie, an episode, a season, or everything a show is missing. It runs in the background.", []string{"POST /api/movies/{id}/search", "POST /api/shows/{id}/search"},
		[]arg{aKind, anID, aSeason, anEp, {"hash", "string", false, "Use this release from search_results, rather than the best one.", nil}, anyway}, false,
		func(c *caller, a args) (any, error) {
			body := map[string]any{}
			for _, k := range []string{"season", "episode", "hash", "anyway"} {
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
	{"interactive_search", "Search interactively", "Asks every indexer and lists everything they have, so the person can choose. Nothing is linked. Next, use interactive_open with a release's number.", []string{"POST /api/movies/{id}/find", "POST /api/shows/{id}/find", "GET /api/movies/{id}/find/{find}", "GET /api/shows/{id}/find/{find}"},
		[]arg{aKind, anID, {"words", "string", true, "What to ask the indexers for: the title with the year, or with a season or episode, as in S01 or S01E02.", nil}, aFilter, onlyCached}, false,
		func(c *caller, a args) (any, error) {
			var f map[string]any
			if err := c.call(c.r.Context(), "POST", a.path()+"/find", map[string]any{"words": a["words"]}, &f); err != nil {
				return nil, err
			}
			id, _ := f["id"].(string)
			f, err := c.follow(a.path() + "/find/" + url.PathEscape(id))
			return aFind(f, a), err
		}},
	{"interactive_results", "See an interactive search", "The results of an interactive search again, or the next ones, or how it's getting on.", []string{"GET /api/movies/{id}/find/{find}", "GET /api/shows/{id}/find/{find}"},
		[]arg{aKind, anID, aSearch, aFilter, onlyCached, {"skip", "integer", false, "How many to skip.", nil}}, false,
		func(c *caller, a args) (any, error) {
			f, err := c.follow(a.find())
			return aFind(f, a), err
		}},
	{"interactive_open", "Look inside a release", "Shows the files of a release from an interactive search, and what Cachearr thinks each one is. A release may have to be added to the debrid account for that. How long the files run shows whether they hold what they say.", []string{"POST /api/movies/{id}/find/{find}/open", "POST /api/shows/{id}/find/{find}/open", "POST /api/movies/{id}/find/{find}/times", "POST /api/shows/{id}/find/{find}/times", "GET /api/movies/{id}/find/{find}", "GET /api/shows/{id}/find/{find}"},
		[]arg{aKind, anID, aSearch, aNumber, {"running_times", "boolean", false, "Read how long the files run, even if the release has to be added to the account for that. Ask again for the rest of a big pack.", nil}}, false,
		func(c *caller, a args) (any, error) {
			f, err := c.follow(a.find())
			if o := inner(f, "opened"); err == nil && f["working"] == "" && (o == nil || o["key"] != a["release"] || !a.on("running_times")) {
				if err = c.call(c.r.Context(), "POST", a.find()+"/open", map[string]any{"key": a["release"]}, nil); err == nil {
					f, err = c.follow(a.find())
				}
			}
			if o := inner(f, "opened"); err == nil && a.on("running_times") && o != nil && o["times"] != "reading" {
				if err = c.call(c.r.Context(), "POST", a.find()+"/times", map[string]any{"key": a["release"]}, nil); err == nil {
					f, err = c.follow(a.find())
				}
			}
			if err == nil {
				f, err = c.timed(a.find(), f)
			}
			return aFind(f, a), err
		}},
	{"interactive_use", "Use a release", "Links files of the release that interactive_open showed, in place of what's there. Tell the person which files go where, and let them agree first.", []string{"POST /api/movies/{id}/find/{find}/use", "POST /api/shows/{id}/find/{find}/use", "GET /api/movies/{id}/find/{find}", "GET /api/shows/{id}/find/{find}"},
		[]arg{aKind, anID, aSearch, aNumber, {"files", "string", false, "Which file is what, by the numbers from interactive_open: 1=S01E02, 2=S01E03E04, 3=S01E05 part 1. For a movie, 1=movie. Left out, Cachearr goes by its own guesses.", nil}, anyway}, true,
		func(c *caller, a args) (any, error) {
			f, err := c.follow(a.find())
			if err != nil {
				return nil, err
			}
			o := inner(f, "opened")
			if o == nil || f["working"] != "" || o["key"] != a["release"] {
				return nil, &refusal{"Look inside that release first, with interactive_open."}
			}
			use, why := matched(listOf(o, "files"), a.text("files"), a.text("kind") == "movie")
			if why != "" {
				return nil, &refusal{why}
			}
			if err = c.call(c.r.Context(), "POST", a.find()+"/use", map[string]any{"key": a["release"], "files": use, "anyway": a.on("anyway")}, nil); err != nil {
				return nil, err
			}
			f, err = c.follow(a.find())
			return aFind(f, a), err
		}},
	{"interactive_end", "End an interactive search", "Ends an interactive search that's no longer needed. Otherwise it's forgotten after two hours.", []string{"DELETE /api/movies/{id}/find/{find}", "DELETE /api/shows/{id}/find/{find}"},
		[]arg{aKind, anID, aSearch}, false,
		func(c *caller, a args) (any, error) {
			return "Ended.", c.call(c.r.Context(), "DELETE", a.find(), nil, nil)
		}},
	{"change_title", "Change a title", "Changes the quality profile of a movie or a show, and for a show whether it's followed, how many episodes it keeps and how they're numbered. Send only what should change.", []string{"PATCH /api/movies/{id}", "PATCH /api/shows/{id}"},
		[]arg{aKind, anID, {"profile", "string", false, "The id of a quality profile, from quality_profiles.", nil}, {"follow", "boolean", false, "For a show, get new episodes as they air.", nil}, aKeep, {"numbering", "string", false, "For a show, how releases number its episodes.", []string{"standard", "daily", "anime"}}}, false,
		func(c *caller, a args) (any, error) {
			body := map[string]any{}
			for k, to := range map[string]string{"profile": "profile", "follow": "follow", "keep": "keep", "numbering": "kind"} {
				if a.has(k) {
					body[to] = a[k]
				}
			}
			if len(body) == 0 {
				return nil, &refusal{"Say what should change."}
			}
			if a.text("kind") == "movie" && (len(body) > 1 || body["profile"] == nil) {
				return nil, &refusal{"Only the quality profile of a movie can change."}
			}
			return "Saved.", c.call(c.r.Context(), "PATCH", a.path(), body, nil)
		}},
	{"refresh_title", "Refresh a title's details", "Fetches a title's details from TMDB again, and a show's episodes with them. Searches do this by themselves now and then.", []string{"POST /api/movies/{id}/refresh", "POST /api/shows/{id}/refresh"},
		[]arg{aKind, anID}, false,
		func(c *caller, a args) (any, error) {
			return "Refreshed.", c.call(c.r.Context(), "POST", a.path()+"/refresh", nil, nil)
		}},
	{"related_titles", "Find similar titles", "The rest of a movie's collection, and titles like this one. Those with an id are in the library already.", []string{"GET /api/movies/{id}/related", "GET /api/shows/{id}/related"},
		[]arg{aKind, anID}, false,
		func(c *caller, a args) (any, error) {
			if a.text("kind") == "show" {
				var list []map[string]any
				err := c.call(c.r.Context(), "GET", a.path()+"/related", nil, &list)
				return found{"similar": firstOf(list, 20, aLookup)}, err
			}
			var d map[string]any
			err := c.call(c.r.Context(), "GET", a.path()+"/related", nil, &d)
			x := pick(d, "collection")
			x["in_collection"], x["similar"] = firstOf(listOf(d, "parts"), most, aLookup), firstOf(listOf(d, "recommended"), 20, aLookup)
			return x, err
		}},
	{"scores", "See what people thought of it", "A title's score on IMDb, of 10, and its Rotten Tomatoes percentage, if OMDb is connected.", []string{"GET /api/movies/{id}/scores", "GET /api/shows/{id}/scores"},
		[]arg{aKind, anID}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", a.path()+"/scores", nil, &d); err != nil {
				return nil, err
			}
			x := inner(d, "scores")
			if x == nil {
				return "There are no scores for it. They need OMDb, which an admin can connect in Settings.", nil
			}
			return pick(x, "imdb", "votes:imdb_votes", "critics:rotten_tomatoes_percent"), nil
		}},
	{"show_history", "See a show's history", "What happened to a show, or to one of its episodes, newest first. For a movie, get_title has it.", []string{"GET /api/shows/{id}/history"},
		[]arg{{"id", "string", true, "The show's id.", nil}, aSeason, anEp}, false,
		func(c *caller, a args) (any, error) {
			if a.has("season") != a.has("episode") {
				return nil, &refusal{"Name both the season and the episode, or neither."}
			}
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", fmt.Sprintf("/api/shows/%s/history?season=%d&episode=%d", url.PathEscape(a.text("id")), a.number("season"), a.number("episode")), nil, &list)
			return capped("entries", firstOf(list, most, anEvent), len(list)), err
		}},
	{"this_week", "See the last seven days", "How many files arrived and were replaced on each of the last seven days.", []string{"GET /api/library/week"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", "/api/library/week", nil, &list)
			return found{"days": list}, err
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
		[]arg{{"id", "string", true, "The request's id.", nil}, aProfile, {"get", "string", false, "For a show, which episodes to get. What they asked for if left out.", aGetAny.of}, aLater}, false,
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
			if a.on("later") && list[n]["kind"] == "movie" {
				body["later"] = true
			}
			return "Approved.", c.call(c.r.Context(), "POST", "/api/requests/"+url.PathEscape(a.text("id"))+"/approve", body, nil)
		}},
	{"decline_request", "Decline a request", "Declines a request, with a reason for whoever asked.", []string{"POST /api/requests/{id}/decline"},
		[]arg{{"id", "string", true, "The request's id.", nil}, {"reason", "string", false, "Why.", nil}}, false,
		func(c *caller, a args) (any, error) {
			return "Declined.", c.call(c.r.Context(), "POST", "/api/requests/"+url.PathEscape(a.text("id"))+"/decline", map[string]any{"reason": a.text("reason")}, nil)
		}},
	{"request_details", "Look at a request's title", "What a requested title is about, to help decide. Use requests for who asked and what came of it.", []string{"GET /api/requests/{id}"},
		[]arg{{"id", "string", true, "The request's id.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			err := c.call(c.r.Context(), "GET", "/api/requests/"+url.PathEscape(a.text("id")), nil, &d)
			return pick(d, "title", "year", "tmdbId:tmdb_id", "imdbId:imdb_id", "overview", "genres", "rating", "runtime:minutes", "directors", "creators", "networks", "stage"), err
		}},
	{"withdraw_request", "Take back a request", "Takes back a request of this person's own.", []string{"DELETE /api/requests/{id}"},
		[]arg{{"id", "string", true, "The request's id.", nil}}, true,
		func(c *caller, a args) (any, error) {
			return "Taken back.", c.call(c.r.Context(), "DELETE", "/api/requests/"+url.PathEscape(a.text("id")), nil, nil)
		}},
	{"whoami", "See whose key this is", "Who the API key belongs to, and what they may do.", []string{"GET /api/me"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var d map[string]any
			err := c.call(c.r.Context(), "GET", "/api/me", nil, &d)
			x := pick(d, "username", "name", "role", "permissions")
			x["key_can_change_things"] = c.write
			return x, err
		}},
	{"notifications", "See notifications", "The latest news: what's ready, what broke, and what needs attention.", []string{"GET /api/inbox", "GET /api/inbox/unread"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var d map[string]any
			err := c.call(c.r.Context(), "GET", "/api/inbox", nil, &d)
			if err != nil {
				return nil, err
			}
			var n map[string]any
			err = c.call(c.r.Context(), "GET", "/api/inbox/unread", nil, &n)
			list := listOf(d, "items")
			x := capped("notifications", firstOf(list, most, func(m map[string]any) any { return pick(m, "id", "title", "text", "kind", "at", "read") }), len(list))
			x["unread"] = n["count"]
			return x, err
		}},
	{"activity", "See the activity log", "What people and Cachearr have done, newest first.", []string{"GET /api/activity"},
		[]arg{{"before", "integer", false, "Only entries older than this id, for the next page.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", fmt.Sprint("/api/activity?before=", a.number("before")), nil, &list)
			return found{"entries": firstOf(list, most, anEvent)}, err
		}},
	{"quality_profiles", "See quality profiles", "The quality profiles that a title can have.", []string{"GET /api/profiles"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var list []map[string]any
			err := c.call(c.r.Context(), "GET", "/api/profiles", nil, &list)
			return found{"profiles": firstOf(list, most, func(m map[string]any) any { return pick(m, "id", "name", "description") })}, err
		}},
}

// about is what's known about a movie or show itself.
func about(i map[string]any) map[string]any {
	x := pick(i, "title", "year", "tmdbId:tmdb_id", "imdbId:imdb_id", "tagline", "overview", "genres", "rating", "runtime:minutes", "directors", "writers", "producers", "creators", "networks", "language", "countries", "keywords", "budget:budget_in_dollars",
		"cinema", "digital", "physical", "first:first_aired", "stage", "score:tmdb_score_of_10", "votes:tmdb_votes", "originalTitle:original_title", "listedTitle:tmdb_title", "aliases:other_titles")
	if l := listOf(i, "cast"); len(l) > 0 {
		x["cast"] = firstOf(l, 15, aPerson)
	}
	if c := inner(i, "collection"); c != nil {
		x["collection"] = c["name"]
	}
	return x
}

func aPerson(p map[string]any) any { return pick(p, "name", "role") }

func addScores(x, s map[string]any) {
	if s != nil {
		x["scores"] = pick(s, "imdb", "votes:imdb_votes", "critics:rotten_tomatoes_percent")
	}
}
