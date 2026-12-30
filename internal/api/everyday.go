package api

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"cachearr/internal/notify"
)

// Tools for looking after files and folders, and for what a person would otherwise do on a title's page.

const settleMost = 20 // files in one go, so an app doesn't give up waiting

var (
	aShow   = arg{"id", "string", true, "The show's id in the library, from search_library.", nil}
	aFolder = arg{"folder", "string", false, "A folder in a mount, from find_in_mounts. Left out, it's the title's own folder.", nil}
)

var everyday = []*tool{
	{"title_details", "Look at a title before adding it", "Everything about a movie or show that may not be in the library yet, with its scores if OMDb is connected.", []string{"GET /api/describe/{kind}/{tmdb}"},
		[]arg{aKind, aTMDB}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", fmt.Sprintf("/api/describe/%ss/%d", a.text("kind"), a.number("tmdb_id")), nil, &d); err != nil {
				return nil, err
			}
			x := about(inner(d, "info"))
			if d["id"] != "" {
				x["library_id"] = d["id"]
			}
			addScores(x, inner(d, "scores"))
			return x, nil
		}},
	{"episode_details", "Look at an episode", "Everything about one episode: plot, director, writers, guest cast and scores. get_title has the show's regular cast.", []string{"GET /api/shows/{id}/episodes/{season}/{episode}"},
		[]arg{aShow, must1(aSeason), must1(anEp)}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", fmt.Sprintf("/api/shows/%s/episodes/%d/%d", url.PathEscape(a.text("id")), a.number("season"), a.number("episode")), nil, &d); err != nil {
				return nil, err
			}
			x, more := pick(d, "season", "number", "title", "overview", "aired", "runtime:minutes"), inner(d, "more")
			for k, v := range pick(more, "directors", "writers", "imdbId:imdb_id", "score:tmdb_score_of_10", "votes:tmdb_votes") {
				x[k] = v
			}
			x["guest_cast"] = firstOf(listOf(more, "guests"), 20, aPerson)
			addScores(x, inner(d, "scores"))
			return x, nil
		}},
	{"file_details", "Look inside a file", "The picture, audio tracks and subtitles in a movie's or episode's file. It's read from the mount, so it can take a few seconds.", []string{"GET /api/movies/{id}/preview", "GET /api/shows/{id}/preview"},
		[]arg{aKind, anID, aSeason, anEp}, false,
		func(c *caller, a args) (any, error) {
			path := a.path() + "/preview"
			if a.text("kind") == "show" {
				path += fmt.Sprintf("?season=%d&episode=%d", a.number("season"), a.number("episode"))
			}
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", path, nil, &d); err != nil {
				return nil, err
			}
			x := pick(d, "title:release", "width", "height", "codec", "range:hdr")
			if n, ok := d["seconds"].(float64); ok {
				x["minutes"] = int(n/60 + 0.5)
			}
			for _, k := range []string{"audio", "subtitles"} {
				l := listOf(d, k)
				x[k] = firstOf(l, len(l), func(t map[string]any) any { return pick(t, "language", "title", "codec", "channels") })
			}
			return x, nil
		}},
	{"rename_title", "List a title under another name", "Shows a movie or show under another of the names TMDB has for it, and searches for that one first. get_title lists them. Folders and files keep their names.", []string{"PUT /api/movies/{id}/title", "PUT /api/shows/{id}/title"},
		[]arg{aKind, anID, {"title", "string", true, "One of its other titles, or TMDB's own, exactly as written there.", nil}}, false,
		func(c *caller, a args) (any, error) {
			return "Saved.", c.call(c.r.Context(), "PUT", a.path()+"/title", map[string]any{"title": a["title"]}, nil)
		}},
	{"check_library", "Check every folder", "Compares every title's folder with what's on record, and lists those with files Cachearr doesn't know or that are missing. Nothing changes. Next, use check_folder on one.", []string{"GET /api/files/folders"}, nil, false,
		func(c *caller, _ args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", "/api/files/folders", nil, &d); err != nil {
				return nil, err
			}
			l, s := listOf(d, "titles"), listOf(d, "strays")
			x := capped("differ", firstOf(l, most, func(m map[string]any) any {
				y := pick(m, "id", "title", "year", "found:unknown_files", "gone:missing_files")
				y["kind"] = strings.TrimSuffix(fmt.Sprint(m["kind"]), "s")
				return y
			}), len(l))
			x["checked"], x["trouble"] = d["checked"], d["trouble"]
			x["belong_to_no_title"] = firstOf(s, most, func(m map[string]any) any { return pick(m, "kind:in", "name:folder", "files") })
			return x, nil
		}},
	{"find_in_mounts", "Find files in a mount", "Finds release folders in the debrid mounts by the words in their names, to link files from. Next, use check_folder with a folder's path.", []string{"GET /api/mounts/folders"},
		[]arg{{"query", "string", true, "Words from the folder's name.", nil}}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			err := c.call(c.r.Context(), "GET", "/api/mounts/folders?q="+url.QueryEscape(a.text("query")), nil, &d)
			return pick(d, "total", "list:folders", "trouble"), err
		}},
	{"check_folder", "Check a folder", "Compares a title's folder with what's on record, or looks at what a folder in a mount has for it. Nothing changes. Next, use settle_folder.", []string{"GET /api/movies/{id}/folder", "GET /api/shows/{id}/folder"},
		[]arg{aKind, anID, aFolder}, false,
		func(c *caller, a args) (any, error) {
			d, err := c.folder(a)
			if err != nil {
				return nil, err
			}
			movie, files := a.text("kind") == "movie", []any{}
			for n, v := range listOf(d, "found") {
				y := pick(v, "path", "size:bytes", "state", "quality", "score", "service:on")
				if y["number"] = n + 1; guess(asFile(v, movie)) != "" {
					y["seems_to_be"] = guess(asFile(v, movie))
				}
				if h := inner(v, "has"); h != nil {
					y["there_already"] = pick(h, "path", "quality", "score", "same:same_file")
				}
				files = append(files, y)
			}
			gone := []any{}
			for _, v := range listOf(d, "gone") {
				y := pick(v, "path", "real:cannot_be_put_back")
				y["what"] = guess(asFile(v, movie))
				gone = append(gone, y)
			}
			x := pick(d, "folder", "known:files_in_order")
			x["unknown_files"], x["missing"], x["check"] = files, gone, checkOf(d)
			return x, nil
		}},
	{"settle_folder", "Settle a folder", "Uses files that check_folder found, and settles those that are missing. A file takes the place of what's there. Tell the person which files go where, and let them agree first.", []string{"POST /api/movies/{id}/folder/apply", "POST /api/shows/{id}/folder/apply", "GET /api/movies/{id}/folder", "GET /api/shows/{id}/folder"},
		[]arg{aKind, anID, aFolder, {"check", "string", true, "The check code from check_folder.", nil},
			{"files", "string", false, "Which file is what, by the numbers from check_folder: 1=S01E02, 2=S01E03E04, 3=S01E05 part 1. For a movie, 1=movie. Or clear, for every file that plays, whose place is empty and that Cachearr recognizes.", nil},
			{"missing", "string", false, "What to do about missing files: S01E03=restore, S01E04=search, S01E05=stop. For a movie, movie=search. restore puts the link back, search looks for another release, and stop no longer wants it.", nil},
			{"keep_names", "boolean", false, "Leave the files' names as they are, rather than give them Cachearr's.", nil}}, true,
		func(c *caller, a args) (any, error) {
			d, err := c.folder(a)
			if err != nil {
				return nil, err
			}
			if a.text("check") != checkOf(d) {
				return nil, &refusal{"The folder has changed since then. Use check_folder again."}
			}
			movie := a.text("kind") == "movie"
			add, left, why := chosen(listOf(d, "found"), a.text("files"), movie, !a.on("keep_names"))
			if why != "" {
				return nil, &refusal{why}
			}
			gone, why := missing(a.text("missing"), movie)
			if why != "" {
				return nil, &refusal{why}
			}
			if len(add)+len(gone) == 0 {
				return nil, &refusal{"There's nothing to settle. Say which file is what, or what to do about missing ones."}
			}
			if len(add)+len(gone) > settleMost {
				return nil, &refusal{fmt.Sprintf("Settle at most %d at once.", settleMost)}
			}
			var out map[string]any
			if err := c.call(c.r.Context(), "POST", a.path()+"/folder/apply", map[string]any{"add": add, "gone": gone, "from": a.text("folder"), "last": true}, &out); err != nil {
				return nil, err
			}
			x := pick(out, "done", "bad:not_done")
			if left > 0 {
				x["left"], x["next"] = left, "Use check_folder and settle_folder again for the rest."
			}
			if n, _ := out["wrong"].([]any); len(n) > 0 {
				x["note"] = "Some backups may hold the same wrong thing as the files that were replaced. get_title lists them, and settle_backups settles them once the person has said what to do."
			}
			return x, nil
		}},
	{"confirm_file", "Say it's the right one", "Tells Cachearr that an episode's file is the right one, where it has doubts. Only the person can know, so ask them.", []string{"POST /api/shows/{id}/confirm"},
		[]arg{aShow, must1(aSeason), must1(anEp)}, false,
		func(c *caller, a args) (any, error) {
			return "Saved.", c.call(c.r.Context(), "POST", "/api/shows/"+url.PathEscape(a.text("id"))+"/confirm", map[string]any{"season": a["season"], "number": a["episode"]}, nil)
		}},
	{"fix_order", "Sort a season's files", "Puts a season's files with the right episodes, where Cachearr knows which they are. It runs in the background.", []string{"POST /api/shows/{id}/order"},
		[]arg{aShow, must1(aSeason), anyway}, true,
		func(c *caller, a args) (any, error) {
			return "Cachearr is sorting them. Use get_title in a minute to see how it went.", c.call(c.r.Context(), "POST", "/api/shows/"+url.PathEscape(a.text("id"))+"/order", map[string]any{"season": a["season"], "anyway": a.on("anyway")}, nil)
		}},
	{"settle_backups", "Settle backups in question", "Forgets or keeps a show's backups that likely hold the wrong episode, as get_title lists them. Nothing is deleted from the debrid accounts.", []string{"POST /api/shows/{id}/backups/forget", "POST /api/shows/{id}/backups/keep", "GET /api/shows/{id}"},
		[]arg{aShow, {"answer", "string", true, "Whether to forget or keep them.", []string{"forget", "keep"}}, aSeason, anEp}, true,
		func(c *caller, a args) (any, error) {
			path := "/api/shows/" + url.PathEscape(a.text("id"))
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", path, nil, &d); err != nil {
				return nil, err
			}
			ids := []any{}
			for _, m := range listOf(d, "suspects") {
				if (!a.has("season") || m["season"] == a["season"]) && (!a.has("episode") || m["number"] == a["episode"]) {
					ids = append(ids, m["id"])
				}
			}
			if len(ids) == 0 {
				return nil, &refusal{"There are no such backups in question."}
			}
			said := map[string]string{"forget": "Forgotten: %d. Cachearr looks for new ones by itself.", "keep": "Kept: %d."}[a.text("answer")]
			return fmt.Sprintf(said, len(ids)), c.call(c.r.Context(), "POST", path+"/backups/"+a.text("answer"), map[string]any{"ids": ids}, nil)
		}},
	{"mark_read", "Mark notifications as read", "Marks one notification as read, or all of the latest ones.", []string{"POST /api/inbox/read", "GET /api/inbox"},
		[]arg{{"id", "integer", false, "The notification's id. Left out, it's all of them.", nil}}, false,
		func(c *caller, a args) (any, error) {
			ids := []any{}
			if a.has("id") {
				ids = append(ids, a["id"])
			} else {
				var d map[string]any
				if err := c.call(c.r.Context(), "GET", "/api/inbox", nil, &d); err != nil {
					return nil, err
				}
				for _, m := range listOf(d, "items") {
					ids = append(ids, m["id"])
				}
			}
			return "Marked as read.", c.call(c.r.Context(), "POST", "/api/inbox/read", map[string]any{"ids": ids}, nil)
		}},
	{"watch_history", "See what you watched", "What this person watched on their media servers, newest first, with when, where and how long. Only if they keep a watch history in Cachearr.", []string{"GET /api/me/viewings"},
		[]arg{{"query", "string", false, "Words from the title.", nil}, {"kind", "string", false, "Only movies or only episodes.", []string{"movie", "episode"}}, {"from", "string", false, "The first day, as in 2026-12-29.", nil}, {"to", "string", false, "The last day.", nil}, {"skip", "integer", false, "How many to skip, for the next page.", nil}}, false,
		func(c *caller, a args) (any, error) {
			q := url.Values{}
			for from, to := range map[string]string{"query": "q", "kind": "kind", "from": "from", "to": "to"} {
				if v := a.text(from); v != "" {
					q.Set(to, v)
				}
			}
			q.Set("skip", strconv.Itoa(max(0, a.number("skip"))))
			var h struct {
				On       bool             `json:"on"`
				Items    []map[string]any `json:"items"`
				Movies   int              `json:"movies"`
				Episodes int              `json:"episodes"`
				Seconds  int              `json:"seconds"`
			}
			if err := c.call(c.r.Context(), "GET", "/api/me/viewings?"+q.Encode(), nil, &h); err != nil {
				return nil, err
			}
			if !h.On && len(h.Items) == 0 {
				return "This person doesn't keep a watch history. They can turn it on in Cachearr under My Profile, Tracking.", nil
			}
			out := firstOf(h.Items, most, func(m map[string]any) any {
				x := pick(m, "kind", "title", "year", "server", "device", "finished", "byHand:marked_by_hand", "again:watched_before")
				if m["kind"] == "episode" {
					x["season"], x["episode"] = m["season"], m["number"]
				}
				if at, _ := m["at"].(float64); at > 0 {
					x["at"] = time.Unix(int64(at), 0).Format(time.RFC3339)
				}
				if s, _ := m["seconds"].(float64); s > 0 {
					x["minutes"] = int(s) / 60
				}
				return x
			})
			return found{"viewings": out, "movies_finished": h.Movies, "episodes_finished": h.Episodes, "minutes": h.Seconds / 60}, nil
		}},
	{"viewing_stats", "See how much you watched", "Hours watched and titles finished for each day, week or month, with the most watched shows. Only if this person keeps a watch history in Cachearr.", []string{"GET /api/me/viewing"},
		[]arg{{"span", "string", false, "The last 7 days, 4 weeks or 12 months. Days if left out.", []string{"days", "weeks", "months"}}}, false,
		func(c *caller, a args) (any, error) {
			var d map[string]any
			if err := c.call(c.r.Context(), "GET", "/api/me/viewing?span="+url.QueryEscape(a.text("span")), nil, &d); err != nil {
				return nil, err
			}
			bars := []any{}
			for _, m := range listOf(d, "bars") {
				x := pick(m, "from", "to", "movies", "episodes")
				for k, name := range map[string]string{"movieTime": "movie_minutes", "episodeTime": "episode_minutes"} {
					n, _ := m[k].(float64)
					x[name] = int(n) / 60
				}
				bars = append(bars, x)
			}
			return found{"periods": bars, "most_watched_shows": d["shows"], "servers": d["servers"]}, nil
		}},
	{"search_activity", "Search the activity log", "Searches everything people and Cachearr have done, newest first, by words, person and days.", []string{"POST /api/activity/search"},
		[]arg{{"query", "string", false, "Words that must all be there, such as a title or a release's name.", nil}, {"who", "string", false, "The username of who did it. Cachearr's own work is by Cachearr.", nil}, {"from", "string", false, "The first day, as in 2026-12-29.", nil}, {"to", "string", false, "The last day.", nil}, {"before", "integer", false, "Only entries older than this id, for the next page.", nil}}, false,
		func(c *caller, a args) (any, error) {
			body, words := map[string]any{"actor": a.text("who"), "before": a.number("before")}, []any{}
			for _, w := range strings.Fields(a.text("query")) {
				words = append(words, map[string]any{"text": w, "actions": notify.Actions(w)})
			}
			body["words"] = words
			for _, k := range []string{"from", "to"} {
				if a.text(k) == "" {
					continue
				}
				day, err := time.ParseInLocation(time.DateOnly, a.text(k), time.Local)
				if err != nil {
					return nil, &refusal{"Write the day as in 2026-12-29."}
				}
				if body[k] = day.Unix(); k == "to" {
					body[k] = day.AddDate(0, 0, 1).Unix() - 1
				}
			}
			var list []map[string]any
			err := c.call(c.r.Context(), "POST", "/api/activity/search", body, &list)
			return found{"entries": firstOf(list, most, anEvent)}, err
		}},
}

func must1(a arg) arg { a.must = true; return a }

func (c *caller) folder(a args) (map[string]any, error) {
	path := a.path() + "/folder"
	if f := a.text("folder"); f != "" {
		path += "?from=" + url.QueryEscape(f)
	}
	var d map[string]any
	if err := c.call(c.r.Context(), "GET", path, nil, &d); err != nil {
		return nil, err
	}
	if why, _ := d["trouble"].(string); why != "" {
		return nil, &refusal{why}
	}
	return d, nil
}

// checkOf stands for what a check found, so numbers never point to other files than the person saw.
func checkOf(d map[string]any) string {
	h := fnv.New64a()
	for _, k := range []string{"found", "gone"} {
		for _, v := range listOf(d, k) {
			fmt.Fprintf(h, "%s %v\n", k, v["path"])
		}
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

// asFile gives a file from a folder check the fields of one from an interactive search.
func asFile(v map[string]any, movie bool) map[string]any {
	return map[string]any{"name": v["path"], "season": v["season"], "episodes": v["episodes"], "part": v["part"], "movie": movie}
}

// chosen turns "1=S01E02" into files to add, with the parts of an episode together. left is how many
// more there would be.
func chosen(all []map[string]any, text string, movie, rename bool) (add []map[string]any, left int, why string) {
	if text == "" {
		return nil, 0, ""
	}
	files := make([]map[string]any, len(all))
	for n, v := range all {
		files[n] = asFile(v, movie)
	}
	var use []map[string]any
	if strings.EqualFold(strings.TrimSpace(text), "clear") {
		times := map[string]int{}
		for _, f := range files {
			times[guess(f)]++
		}
		for n, f := range files { // parts and doubles are for a person to match
			if g := guess(f); g != "" && times[g] == 1 && !strings.Contains(g, "part") && all[n]["state"] == "plays" && inner(all[n], "has") == nil {
				use = append(use, f)
			}
		}
		if len(use) == 0 {
			return nil, 0, "None of the files is clear enough. Say which is what in files."
		}
		left = max(0, len(use)-settleMost)
		use = use[:len(use)-left]
	} else if use, why = matched(files, text, movie); why != "" {
		return nil, 0, why
	}
	if movie && len(use) > 1 {
		return nil, 0, "A movie has one file. Choose which."
	}
	part := func(f map[string]any) int { n, _ := f["part"].(int); return n }
	slices.SortStableFunc(use, func(a, b map[string]any) int { return cmp.Compare(part(a), part(b)) })
	at := map[string]map[string]any{}
	for _, f := range use {
		place := fmt.Sprint(f["season"], f["episodes"])
		if x := at[place]; x != nil && !movie {
			if part(f) == 0 || part(x["file"].(map[string]any)) == 0 {
				return nil, 0, "Two files are for the same episode. Choose one, or say which part each is."
			}
			x["more"] = append(x["more"].([]any), f["name"])
			continue
		}
		at[place] = map[string]any{"file": f, "more": []any{}}
	}
	for _, f := range use {
		place := fmt.Sprint(f["season"], f["episodes"])
		x := at[place]
		if x == nil {
			continue
		}
		delete(at, place)
		y := map[string]any{"path": f["name"], "more": x["more"], "rename": rename, "replace": true}
		if !movie {
			y["season"], y["episodes"] = f["season"], f["episodes"]
		}
		add = append(add, y)
	}
	return add, left, ""
}

var missingRE = regexp.MustCompile(`(?i)^(movie|s(\d{1,4})((?:e\d{1,4})+))\s*=\s*(restore|search|stop)$`)

func missing(text string, movie bool) (out []map[string]any, why string) {
	out = []map[string]any{}
	if strings.TrimSpace(text) == "" {
		return out, ""
	}
	for _, x := range strings.Split(text, ",") {
		m := missingRE.FindStringSubmatch(strings.TrimSpace(x))
		if m == nil || strings.EqualFold(m[1], "movie") != movie {
			return nil, fmt.Sprintf("%q can't be read. Write it as S01E03=search or, for a movie, movie=search.", strings.TrimSpace(x))
		}
		season, _ := strconv.Atoi(m[2])
		list := []int{}
		for _, e := range episodeRE.FindAllString(m[3], -1) {
			n, _ := strconv.Atoi(e)
			list = append(list, n)
		}
		out = append(out, map[string]any{"season": season, "episodes": list, "do": strings.ToLower(m[4])})
	}
	return out, ""
}
