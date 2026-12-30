package api

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Interactive searches for AI apps. A search runs in the background, so these tools wait a while for it,
// but not longer than apps wait for an answer.

const findWait = 40 * time.Second

func (a args) find() string { return a.path() + "/find/" + url.PathEscape(a.text("search")) }

// follow gives a search back once it's done with what it was doing, or as it is after a while.
func (c *caller) follow(path string) (map[string]any, error) {
	ctx := c.r.Context()
	for end := time.Now().Add(findWait); ; {
		var f map[string]any
		if err := c.call(ctx, "GET", path, nil, &f); err != nil || f["working"] == "" || time.Now().After(end) {
			return f, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// timed waits a little for the running times of the opened release.
func (c *caller) timed(path string, f map[string]any) (map[string]any, error) {
	for end := time.Now().Add(findWait / 2); ; {
		if o := inner(f, "opened"); o == nil || o["times"] != "reading" || time.Now().After(end) {
			return f, nil
		}
		select {
		case <-c.r.Context().Done():
			return nil, c.r.Context().Err()
		case <-time.After(500 * time.Millisecond):
		}
		f = nil
		if err := c.call(c.r.Context(), "GET", path, nil, &f); err != nil {
			return nil, err
		}
	}
}

// shouldRun adds up how long the episodes in a file are listed with, or gives the movie's length.
func shouldRun(file, minutes map[string]any) (sum float64) {
	if file["movie"] == true {
		sum, _ = minutes[""].(float64)
		return
	}
	list, _ := file["episodes"].([]any)
	for _, e := range list {
		m, _ := minutes[fmt.Sprintf("%v/%v", file["season"], e)].(float64)
		if m == 0 {
			return 0
		}
		sum += m
	}
	return
}

var ready = map[string]string{"cached": "cached", "own": "at your own Usenet provider", "untried": "maybe cached, known once it's opened", "unchecked": "not known", "uncached": "not cached"}

func aFind(f map[string]any, a args) any {
	if f == nil {
		return nil
	}
	x := pick(f, "id:search", "error")
	if f["working"] != "" {
		x["still_working"], x["next"] = f["progress"], "Use interactive_results in a moment."
		return x
	}
	if d := inner(f, "done"); d != nil {
		x["linked"], x["failed"] = d["linked"], listOf(d, "failed")
		if n, _ := d["wrong"].([]any); len(n) > 0 {
			x["note"] = fmt.Sprintf("%d backups may hold the same wrong thing as the files that were replaced. The show's page in Cachearr asks what to do with them.", len(n))
		}
		return x
	}
	if o := inner(f, "opened"); o != nil && !a.has("skip") && !a.has("query") {
		x["release"], x["title"], x["on"], x["added_to_the_account"] = o["key"], o["title"], o["where"], o["added"]
		other := map[any]string{}
		for _, v := range listOf(o, "byNumber") {
			other[v["name"]] = guess(v)
		}
		files := []any{}
		for n, v := range listOf(o, "files") {
			y := pick(v, "name", "size:bytes")
			if y["number"] = n + 1; guess(v) != "" {
				y["seems_to_be"] = guess(v)
			}
			if g := other[v["name"]]; g != "" && g != guess(v) {
				y["or_by_tmdb_numbers"] = g
			}
			if s, _ := v["seconds"].(float64); s > 0 {
				y["runs_minutes"] = math.Round(s / 60)
			} else if v["unread"] == true {
				y["runs_minutes"] = "couldn't be read"
			}
			if m := shouldRun(v, inner(o, "minutes")); m > 0 {
				y["should_run_minutes"] = m
			}
			files = append(files, y)
		}
		x["files"] = files
		switch o["times"] {
		case "ask":
			x["running_times"] = "Not read. That needs the release in the account: use interactive_open again with running_times."
		case "reading":
			x["running_times"] = "Still being read. Use interactive_results in a moment."
		}
		return x
	}
	var some []map[string]any
	for _, r := range listOf(f, "results") {
		if (!a.on("cached_only") || r["state"] == "cached") && matches(map[string]any{"title": r["title"]}, a.text("query")) {
			some = append(some, r)
		}
	}
	list := capped("releases", firstOf(some[min(a.number("skip"), len(some)):], most, func(r map[string]any) any {
		y := pick(r, "key:release", "title", "indexer", "size:bytes", "score", "service:on", "covers:holds", "reason:cachearr_would_not_because", "seeders")
		if y["available"] = ready[fmt.Sprint(r["state"])]; r["current"] == true {
			y["in_use_now"] = true
		}
		if t := inner(r, "tried"); t != nil {
			y["available"], y["tried"] = "tried before, and it didn't work", pick(t, "triedAt:when", "why", "until:left_alone_until")
		} else if r["checked"] == true && r["state"] == "own" {
			y["available"] = "checked"
		}
		if n, _ := r["posted"].(float64); n > 0 {
			y["posted"] = stamp(n)
		}
		return y
	}), len(some))
	for k, v := range list {
		x[k] = v
	}
	return x
}

// guess writes what a file seems to be the way interactive_use reads it, or nothing if that's not clear.
func guess(v map[string]any) string {
	if v["movie"] == true {
		return "movie"
	}
	list, _ := v["episodes"].([]any)
	if len(list) == 0 {
		return ""
	}
	s, _ := v["season"].(float64)
	text := fmt.Sprintf("S%02d", int(s))
	for _, e := range list {
		n, _ := e.(float64)
		text += fmt.Sprintf("E%02d", int(n))
	}
	if n, _ := v["part"].(float64); n > 0 {
		text += fmt.Sprintf(" part %d", int(n))
	}
	return text
}

var (
	matchRE   = regexp.MustCompile(`(?i)^(\d{1,4})\s*=\s*(movie|s(\d{1,4})((?:e\d{1,4})+)(?:\s*part\s*(\d{1,2}))?)$`)
	episodeRE = regexp.MustCompile(`\d+`)
)

// matched reads which file is what, or takes Cachearr's guesses if that's left out.
func matched(files []map[string]any, text string, movie bool) (use []map[string]any, why string) {
	if strings.TrimSpace(text) == "" {
		for _, v := range files {
			if guess(v) != "" {
				use = append(use, v)
			}
		}
		if len(use) == 0 {
			return nil, "Cachearr can't tell what these files are. Say which is what in files."
		}
		return use, ""
	}
	for _, x := range strings.Split(text, ",") {
		m := matchRE.FindStringSubmatch(strings.TrimSpace(x))
		if m == nil {
			return nil, fmt.Sprintf("%q can't be read. Write it as 1=S01E02, 2=S01E03 or, for a movie, 1=movie.", strings.TrimSpace(x))
		}
		n, _ := strconv.Atoi(m[1])
		if n < 1 || n > len(files) {
			return nil, fmt.Sprintf("There's no file %d.", n)
		}
		if strings.EqualFold(m[2], "movie") != movie {
			return nil, "A show needs seasons and episodes, as in 1=S01E02, and a movie needs 1=movie."
		}
		v := map[string]any{"name": files[n-1]["name"], "movie": movie, "episodes": []int{}}
		if !movie {
			list := []int{}
			for _, e := range episodeRE.FindAllString(m[4], -1) {
				i, _ := strconv.Atoi(e)
				list = append(list, i)
			}
			season, _ := strconv.Atoi(m[3])
			part, _ := strconv.Atoi(m[5])
			v["season"], v["episodes"], v["part"] = season, list, part
		}
		use = append(use, v)
	}
	return use, ""
}
