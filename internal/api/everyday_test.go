package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cachearr/internal/decypharr"
	"cachearr/internal/fake"
)

func TestEverydayForApps(t *testing.T) {
	a := newApp(t)
	decypharr.Register(a.s.Registry)
	lib, shows, mount := t.TempDir(), t.TempDir(), t.TempDir()
	pack := filepath.Join(mount, "__all__", "Open.Show.S01.1080p.WEB-DL.H264-PACK")
	video := func(path string) {
		os.MkdirAll(filepath.Dir(path), 0o755)
		b := make([]byte, 200<<10)
		copy(b, []byte{0x1a, 0x45, 0xdf, 0xa3})
		copy(b[1000:], path)
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"Open.Show.S01E01.mkv", "Open.Show.S01E02.mkv", "holiday.mkv"} {
		video(filepath.Join(pack, n))
	}
	a.w.Set(func(w *fake.World) { w.Mount, w.LibraryRoot, w.ShowRoot = mount, lib, shows })
	admin := a.admin()
	for typ, v := range map[string]o{"torbox": {"api_key": "good"}, "tmdb": {"api_key": "good"}, "decypharr": {"url": a.svc, "token": "good", "mount_path": mount, "torbox": "torbox"}} {
		admin.want(200, "POST", "/api/integrations", o{"type": typ, "values": v})
	}
	admin.want(200, "PUT", "/api/settings/library", o{"folder": lib, "shows": shows, "profile": "best4k", "available": "digital"})
	admin.want(200, "PUT", "/api/settings/reach", o{"api": "lan", "mcp": "lan"})
	ai := &aiApp{&browser{a, &http.Client{}}, admin.key("AI", true), true}

	must(ai, "title_details", o{"kind": "show", "tmdb_id": 777}, `"title":"Open Show"`)
	id := admin.want(200, "POST", "/api/shows", o{"tmdbId": 777, "profile": "best4k", "get": "none"})["id"].(string)
	must(ai, "title_details", o{"kind": "show", "tmdb_id": 777}, id)

	must(ai, "episode_details", o{"id": id, "season": 1, "episode": 1}, `"directors":["Dee Rector"]`)
	if x := must(ai, "episode_details", o{"id": id, "season": 1, "episode": 1}, `"writers":["Wry Ter"]`); !strings.Contains(x, `"role":"The Visitor"`) || !strings.Contains(x, `"tmdb_score_of_10":7.5`) {
		t.Error(x)
	}
	if x, bad := ai.tool("episode_details", o{"id": id, "season": 1, "episode": 99}); !bad {
		t.Error("there's no such episode:", x)
	}
	if x, bad := ai.tool("file_details", o{"kind": "show", "id": id, "season": 1, "episode": 1}); !bad {
		t.Error("there's no file yet:", x)
	}
	must(ai, "get_title", o{"kind": "show", "id": id}, `"cast"`)

	x := must(ai, "find_in_mounts", o{"query": "open show pack"}, pack)
	x = must(ai, "check_folder", o{"kind": "show", "id": id, "folder": pack}, `"seems_to_be":"S01E02"`)
	code := between(x, `"check":"`, `"`)
	if x, bad := ai.tool("check_folder", o{"kind": "show", "id": id, "folder": "/etc"}); !bad {
		t.Error("only folders in a mount:", x)
	}
	settle := func(more o) o {
		out := o{"kind": "show", "id": id, "folder": pack, "check": code}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	for _, wrong := range []o{{}, {"files": "9=S01E01"}, {"files": "1=movie"}, {"files": "1=S01E01, 2=S01E01"}, {"files": "clear", "check": "old"}, {"missing": "S01E01=burn"}} {
		if x, bad := ai.tool("settle_folder", settle(wrong)); !bad {
			t.Error(wrong, x)
		}
	}
	must(ai, "settle_folder", settle(o{"files": "clear"}), `"done":2`)
	links, _ := filepath.Glob(filepath.Join(shows, "*", "*", "*S01E0*.mkv"))
	if len(links) != 2 {
		t.Fatal(links)
	}
	for _, n := range []string{"tvshow.nfo", "poster.jpg", "fanart.jpg"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(links[0])), n)); err != nil {
			t.Error("its first files bring its details too:", err)
		}
		if _, err := os.Stat(n); err == nil {
			t.Error("this was written outside the library:", n)
		}
	}

	// People who can't manage the library see what's ready, but not where it comes from.
	for _, role := range []string{"admin", "full", "limited", "readonly"} {
		b, _ := a.user(admin, "who-"+role, role)
		may := role == "admin" || role == "full"
		app := &aiApp{&browser{a, &http.Client{}}, b.key("AI", false), true}
		seen := ""
		for _, path := range []string{"/api/shows", "/api/shows/" + id, "/api/movies", "/api/wanted", "/api/calendar?from=2020-01-01&to=2020-02-01", "/api/library/week", "/api/shows/" + id + "/related", "/api/shows/" + id + "/episodes/1/1", "/api/inbox"} {
			code, text := b.do("GET", path, nil)
			if code != 200 {
				t.Error(role, path, code, text)
			}
			seen += text
		}
		text, _ := app.tool("get_title", o{"kind": "show", "id": id, "season": 1})
		if !strings.Contains(text, `"ready"`) {
			t.Error(role, text)
		}
		seen += text
		text, _ = app.tool("search_library", o{})
		seen += text
		for _, path := range []string{"/results?season=1&episode=0", "/history?season=0&episode=0"} {
			if code, _ := b.do("GET", "/api/shows/"+id+path, nil); (code == 200) != may {
				t.Error(role, path, code)
			}
		}
		if _, bad := app.tool("show_history", o{"id": id}); bad == may {
			t.Error(role, "show_history", bad)
		}
		for _, private := range []string{"PACK", "WEB-DL", "TorBox", "torbox", `"addedBy":"B`, `"hash":"0`} {
			if strings.Contains(seen, private) && !may {
				n := strings.Index(seen, private)
				t.Errorf("%s sees %s: …%s…", role, private, seen[max(0, n-150):min(len(seen), n+80)])
			}
		}
		if may != strings.Contains(seen, "PACK") {
			t.Error(role, "sees the release:", !may)
		}
	}

	// A link goes missing, and a file nobody knows turns up.
	os.Remove(links[0])
	video(filepath.Join(filepath.Dir(links[0]), "Open.Show.S01E03.1080p.mkv"))
	must(ai, "check_library", o{}, `"missing_files":1`)
	x = must(ai, "check_folder", o{"kind": "show", "id": id}, `"what":"S01E01"`)
	must(ai, "settle_folder", o{"kind": "show", "id": id, "check": between(x, `"check":"`, `"`), "files": "1=S01E03", "missing": "S01E01=restore"}, `"done":2`)
	if _, err := os.Stat(links[0]); err != nil {
		t.Error("it wasn't put back:", err)
	}
	if x := must(ai, "check_library", o{}, `"checked":1`); strings.Contains(x, "missing_files") {
		t.Error(x)
	}

	must(ai, "confirm_file", o{"id": id, "season": 1, "episode": 2}, "Saved")
	must(ai, "fix_order", o{"id": id, "season": 1}, "sorting")
	if x, bad := ai.tool("settle_backups", o{"id": id, "answer": "forget"}); !bad {
		t.Error("none are in question:", x)
	}
	if x, bad := ai.tool("rename_title", o{"kind": "show", "id": id, "title": "Something Else Entirely"}); !bad {
		t.Error(x)
	}
	must(ai, "rename_title", o{"kind": "show", "id": id, "title": "Open Show"}, "Saved")
	must(ai, "mark_read", o{}, "Marked")
	if x := must(ai, "notifications", o{}, `"unread":0`); x == "" {
		t.Error(x)
	}
	must(ai, "search_activity", o{"query": "open added", "from": "2020-01-01"}, "Open Show")
	if x := must(ai, "search_activity", o{"query": "nothing-has-this"}, "entries"); strings.Contains(x, "Open Show") {
		t.Error(x)
	}
	if x := must(ai, "search_activity", o{"to": "2020-01-01"}, "entries"); strings.Contains(x, "Open Show") {
		t.Error(x)
	}
	if x, bad := ai.tool("search_activity", o{"from": "yesterday"}); !bad {
		t.Error(x)
	}

	// Looking needs no key that writes, but searching everyone's activity takes an admin.
	little := &aiApp{ai.browser, admin.key("Reads", false), true}
	must(little, "check_folder", o{"kind": "show", "id": id}, "files_in_order")
	must(little, "search_activity", o{"query": "open"}, "entries")
	if x, bad := little.tool("settle_folder", settle(o{"files": "clear"})); !bad {
		t.Error(x)
	}
	full, _ := a.user(admin, "ann", "full")
	little.key = full.key("AI", true)
	if x, bad := little.tool("search_activity", o{"query": "open"}); !bad {
		t.Error(x)
	}
}

func TestChoosingFiles(t *testing.T) {
	file := func(path string, episode, part float64, has bool) map[string]any {
		x := map[string]any{"path": path, "season": 1.0, "episodes": []any{episode}, "part": part, "state": "plays"}
		if has {
			x["has"] = map[string]any{"path": "old"}
		}
		return x
	}
	all := []map[string]any{file("a", 1, 0, false), file("b", 2, 0, true), file("c", 3, 0, false), file("d", 3, 0, false), file("e", 4, 1, false)}
	if add, left, why := chosen(all, "clear", false, true); len(add) != 1 || add[0]["path"] != "a" || left != 0 || why != "" {
		t.Error("only what's beyond doubt:", add, left, why)
	}
	add, _, why := chosen(all, "4=S01E05 part 2, 1=S01E06, 3=S01E05 part 1", false, false)
	if why != "" || len(add) != 2 {
		t.Fatal(add, why)
	}
	for _, x := range add {
		if x["path"] == "c" && (len(x["more"].([]any)) != 1 || x["more"].([]any)[0] != "d") || x["path"] == "d" || x["rename"] != false {
			t.Error("the parts belong together, in order:", x)
		}
	}
	if _, _, why := chosen(all, "1=movie, 2=movie", true, true); why == "" {
		t.Error("a movie has one file")
	}
}
