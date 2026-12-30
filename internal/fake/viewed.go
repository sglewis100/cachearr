package fake

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Viewed is how far a profile got with an episode. Like the real one, this Silo knows episodes by number.
type Viewed struct {
	Played   bool
	Position float64
}

var numberIn = regexp.MustCompile(`S(\d+)E(\d+)`)

type siloFile struct {
	path           string
	season, number int
}

func (w *World) siloFiles() (out []siloFile) {
	filepath.WalkDir(w.ShowRoot, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !strings.HasSuffix(path, ".nfo") && !strings.Contains(path, "- pt2") {
			if m := numberIn.FindStringSubmatch(filepath.Base(path)); m != nil {
				season, _ := strconv.Atoi(m[1])
				number, _ := strconv.Atoi(m[2])
				out = append(out, siloFile{path, season, number})
			}
		}
		return nil
	})
	return out
}

func (w *World) siloViewed(on func(string, string, func(*http.Request) bool, func(http.ResponseWriter, *http.Request)), bearer func(*http.Request) bool) {
	type obj = map[string]any
	send := func(rw http.ResponseWriter, status int, v any) {
		rw.WriteHeader(status)
		json.NewEncoder(rw).Encode(v)
	}
	list := func(rw http.ResponseWriter, items []any) {
		if items == nil {
			items = []any{}
		}
		send(rw, 200, obj{"items": items, "page": obj{"has_more": false}})
	}
	on("silo", "GET /api/v2/account/me", bearer, func(rw http.ResponseWriter, r *http.Request) { send(rw, 200, obj{"id": "1"}) })
	on("silo", "GET /api/v2/admin/users", bearer, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{obj{"id": "1", "username": "sam"}}
		for n, name := range w.People {
			out = append(out, obj{"id": strconv.Itoa(n + 2), "username": name})
		}
		list(rw, out)
	})
	on("silo", "GET /api/v2/admin/users/{user}/profiles", bearer, func(rw http.ResponseWriter, r *http.Request) {
		list(rw, []any{obj{"id": "1", "name": "Living Room"}})
	})
	on("silo", "GET /api/v2/admin/users/{user}/profiles/{profile}/catalog", bearer, func(rw http.ResponseWriter, r *http.Request) { list(rw, nil) })
	on("silo", "GET /api/v2/admin/playback-history", bearer, func(rw http.ResponseWriter, r *http.Request) { list(rw, nil) })
	on("silo", "GET /api/v2/profiles", bearer, func(rw http.ResponseWriter, r *http.Request) {
		list(rw, []any{obj{"id": "1", "name": "Sam"}, obj{"id": "2", "name": "Kim"}})
	})
	on("silo", "GET /api/v2/catalog", bearer, func(rw http.ResponseWriter, r *http.Request) {
		list(rw, []any{obj{"content_id": "other", "title": "Other"}, obj{"content_id": "open", "title": "Open Show", "tmdb_id": strconv.Itoa(openShow)}})
	})
	on("silo", "GET /api/v2/admin/items/open/files", bearer, func(rw http.ResponseWriter, r *http.Request) {
		var out []any
		for _, f := range w.siloFiles() {
			out = append(out, obj{"id": f.path, "file_path": f.path})
		}
		list(rw, out)
	})
	on("silo", "GET /api/v2/catalog/series/open/seasons", bearer, func(rw http.ResponseWriter, r *http.Request) {
		var seen []int
		var out []any
		for _, f := range w.siloFiles() {
			if !slices.Contains(seen, f.season) {
				seen = append(seen, f.season)
				out = append(out, obj{"season_number": f.season})
			}
		}
		list(rw, out)
	})
	on("silo", "GET /api/v2/catalog/series/open/seasons/{n}/episodes", bearer, func(rw http.ResponseWriter, r *http.Request) {
		var out []any
		for _, f := range w.siloFiles() {
			if r.PathValue("n") != strconv.Itoa(f.season) {
				continue
			}
			e := obj{"content_id": fmt.Sprintf("%dx%d", f.season, f.number), "files": []any{obj{"file_id": f.path}}}
			if v, ok := w.Viewed[r.Header.Get("X-Profile-Id")+"|"+e["content_id"].(string)]; ok {
				e["user_data"] = obj{"played": v.Played, "position_seconds": v.Position, "duration_seconds": 1800}
			}
			out = append(out, e)
		}
		list(rw, out)
	})
	set := func(r *http.Request, id string, v Viewed) {
		if w.Viewed == nil {
			w.Viewed = map[string]Viewed{}
		}
		w.Viewed[r.Header.Get("X-Profile-Id")+"|"+id] = v
	}
	on("silo", "POST /api/v2/watched/{id}", bearer, func(rw http.ResponseWriter, r *http.Request) {
		set(r, r.PathValue("id"), Viewed{Played: true})
		rw.WriteHeader(204)
	})
	on("silo", "DELETE /api/v2/watched/{id}", bearer, func(rw http.ResponseWriter, r *http.Request) {
		set(r, r.PathValue("id"), Viewed{})
		rw.WriteHeader(204)
	})
	on("silo", "POST /api/v2/sync/progress", bearer, func(rw http.ResponseWriter, r *http.Request) {
		var b struct {
			Items []struct {
				ID string  `json:"media_item_id"`
				At float64 `json:"position_ms"`
			} `json:"items"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		for _, x := range b.Items {
			set(r, x.ID, Viewed{w.Viewed[r.Header.Get("X-Profile-Id")+"|"+x.ID].Played, x.At / 1000})
		}
		send(rw, 200, obj{"summary": obj{"failed": 0}})
	})
}
