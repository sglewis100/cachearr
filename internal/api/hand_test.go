package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cachearr/internal/decypharr"
	"cachearr/internal/fake"
	"cachearr/internal/prowlarr"
)

func TestInteractiveSearchForApps(t *testing.T) {
	a := newApp(t)
	prowlarr.Register(a.s.Registry)
	decypharr.Register(a.s.Registry)
	lib, shows, mount := t.TempDir(), t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(mount, "__all__", "Something"), 0o755)
	h := func(c string) string { return strings.Repeat(c, 40) }
	a.w.Set(func(w *fake.World) {
		w.Mount, w.LibraryRoot, w.ShowRoot = mount, lib, shows
		w.Releases = []fake.Release{
			{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-GOOD", Hash: h("a"), Size: 3e9, Cached: true},
			{Title: "Bunny Double Feature", Hash: h("b"), Size: 4e9, Cached: true, Files: []string{"One.mkv", "Two.mkv"}},
			{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-LATER", Hash: h("c"), Size: 9e9},
		}
	})
	admin := a.admin()
	for typ, v := range map[string]o{"torbox": {"api_key": "good"}, "tmdb": {"api_key": "good"}, "prowlarr": {"url": a.svc, "api_key": "good"}, "decypharr": {"url": a.svc, "token": "good", "mount_path": mount, "torbox": "torbox"}} {
		admin.want(200, "POST", "/api/integrations", o{"type": typ, "values": v})
	}
	admin.want(200, "PUT", "/api/settings/library", o{"folder": lib, "shows": shows, "profile": "best4k", "available": "digital"})
	admin.want(200, "PUT", "/api/settings/reach", o{"api": "off", "mcp": "lan"})
	m := admin.want(200, "POST", "/api/movies", o{"tmdbId": 10378, "profile": "best4k", "later": true})["id"].(string)
	ai := &aiApp{&browser{a, &http.Client{}}, admin.key("AI", true), true}

	x := must(ai, "interactive_search", o{"kind": "movie", "id": m, "words": "bunny"}, `"GOOD`[1:])
	if !strings.Contains(x, "Double") || !strings.Contains(x, `"available":"not cached"`) || !strings.Contains(x, "cachearr_would_not_because") {
		t.Fatal(x)
	}
	id := between(x, `"search":"`, `"`)
	x = must(ai, "interactive_results", o{"kind": "movie", "id": m, "search": id, "query": "double"}, "Double")
	if strings.Contains(x, "GOOD") {
		t.Error("the words didn't narrow it down:", x)
	}
	if x := must(ai, "interactive_results", o{"kind": "movie", "id": m, "search": id, "cached_only": true}, "GOOD"); strings.Contains(x, "LATER") {
		t.Error(x)
	}
	n := 0
	for _, c := range between(x, `"release":`, ",") {
		n = n*10 + int(c-'0')
	}
	if x, bad := ai.tool("interactive_use", o{"kind": "movie", "id": m, "search": id, "release": n}); !bad || !strings.Contains(x, "interactive_open") {
		t.Error(x)
	}
	must(ai, "interactive_open", o{"kind": "movie", "id": m, "search": id, "release": n}, "Two.mkv")
	if x := must(ai, "interactive_open", o{"kind": "movie", "id": m, "search": id, "release": n, "running_times": true}, "runs_minutes"); !strings.Contains(x, `"added_to_the_account":true`) {
		t.Error(x)
	}
	for _, files := range []string{"", "3=movie", "1=S01E01", "Two.mkv", "0=movie"} {
		if x, bad := ai.tool("interactive_use", o{"kind": "movie", "id": m, "search": id, "release": n, "files": files}); !bad {
			t.Error(files, x)
		}
	}
	must(ai, "interactive_use", o{"kind": "movie", "id": m, "search": id, "release": n, "files": "2 = movie"}, `"linked":1`)
	if _, x := admin.do("GET", "/api/movies/"+m, nil); !strings.Contains(x, "Bunny Double Feature") || !strings.Contains(x, `"available"`) {
		t.Error("it isn't linked:", x)
	}
	must(ai, "interactive_end", o{"kind": "movie", "id": m, "search": id}, "Ended")
	if x, bad := ai.tool("interactive_results", o{"kind": "movie", "id": m, "search": id}); !bad {
		t.Error(x)
	}
	little := &aiApp{ai.browser, admin.key("Reads", false), true}
	if x, bad := little.tool("interactive_search", o{"kind": "movie", "id": m, "words": "bunny"}); !bad {
		t.Error(x)
	}
}

func TestMatchingFiles(t *testing.T) {
	files := []map[string]any{{"name": "a", "season": 1.0, "episodes": []any{2.0}}, {"name": "b"}, {"name": "c", "season": 0.0, "episodes": []any{3.0, 4.0}, "part": 1.0}}
	if use, why := matched(files, "", false); why != "" || len(use) != 2 {
		t.Error(use, why)
	}
	use, why := matched(files, "2=s01e05E06, 3=S00E07 part 2", false)
	if why != "" || use[0]["name"] != "b" || len(use[0]["episodes"].([]int)) != 2 || use[1]["season"] != 0 || use[1]["part"] != 2 {
		t.Error(use, why)
	}
	if g := guess(files[2]); g != "S00E03E04 part 1" {
		t.Error(g)
	}
	if _, why := matched(files, guess(files[2]), false); why == "" {
		t.Error("it needs a number")
	}
}

func between(s, from, to string) string {
	_, s, _ = strings.Cut(s, from)
	s, _, _ = strings.Cut(s, to)
	return s
}
