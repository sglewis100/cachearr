package mediaserver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"cachearr/internal/adapter"
)

type server struct {
	mu    sync.Mutex
	calls []string
	url   string
}

// start answers as told, by "METHOD /path", and notes everything that changes something.
func start(t *testing.T, header, value string, replies map[string]any) *server {
	s := &server{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(header) != value {
			w.WriteHeader(401)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if r.Method != "GET" || strings.HasSuffix(r.URL.Path, "/refresh") {
			s.mu.Lock()
			s.calls = append(s.calls, r.Method+" "+r.URL.RequestURI()+" "+string(b))
			s.mu.Unlock()
		}
		x, ok := replies[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			return
		}
		if x == nil {
			w.WriteHeader(204)
			return
		}
		if text, ok := x.(string); ok {
			io.WriteString(w, text)
			return
		}
		json.NewEncoder(w).Encode(x)
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func open(t *testing.T, kind string, v adapter.Values) adapter.Service {
	reg := adapter.NewRegistry()
	Register(reg)
	d, ok := reg.Get(kind)
	if !ok {
		t.Fatal(kind, "isn't registered")
	}
	svc, err := d.New(v)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

type o = map[string]any

func TestPlex(t *testing.T) {
	root := t.TempDir()
	film := filepath.Join(root, "A & B (2020) {tmdb-5}")
	os.Mkdir(film, 0o755)
	prefs := o{"MediaContainer": o{"Setting": []o{{"id": "autoEmptyTrash", "value": true}}}}
	replies := map[string]any{
		"GET /library/sections":           o{"MediaContainer": o{"Directory": []o{{"key": "3", "Location": []o{{"path": root + "/"}}}}}},
		"GET /:/prefs":                    prefs,
		"GET /library/sections/3/refresh": "",
		"GET /status/sessions": o{"MediaContainer": o{"Metadata": []o{
			{"type": "movie", "title": "A & B", "Guid": []o{{"id": "imdb://tt1"}, {"id": "tmdb://5"}}},
			{"type": "movie", "title": "C", "Media": []o{{"Part": []o{{"file": "/m/C {tmdb-9}/C.mkv"}}}}},
			{"type": "episode", "title": "Pilot", "grandparentTitle": "Show", "parentIndex": 2, "index": 4}, {"type": "track", "title": "Song"}}}},
	}
	s := start(t, "X-Plex-Token", "good", replies)
	p := open(t, "plex", adapter.Values{"url": s.url, "token": "good"})
	if h := p.Check(t.Context()); h.State != adapter.Warning || !strings.Contains(h.Fix, "Empty trash") {
		t.Errorf("trash emptying: %+v", h)
	}
	prefs["MediaContainer"] = o{"Setting": []o{{"id": "autoEmptyTrash", "value": false}}}
	if h := p.Check(t.Context()); h.State != adapter.OK {
		t.Errorf("check: %+v", h)
	}
	if h := open(t, "plex", adapter.Values{"url": s.url, "token": "bad"}).Check(t.Context()); h.State != adapter.Failed || !strings.Contains(h.Message, "token") {
		t.Errorf("bad token: %+v", h)
	}
	r := p.(adapter.LibraryRefresher)
	if err := r.Refresh(t.Context(), film); err != nil {
		t.Fatal(err)
	}
	os.Remove(film)
	if err := r.Refresh(t.Context(), film); err != nil { // its folder is gone, so the library's own is scanned
		t.Fatal(err)
	}
	if err := r.Refresh(t.Context(), "/elsewhere/x"); err == nil || !strings.Contains(err.Error(), "No Plex library covers") {
		t.Errorf("uncovered: %v", err)
	}
	if len(s.calls) != 2 || !strings.Contains(s.calls[0], "A+%26+B") || strings.Contains(s.calls[1], "A+%26+B") {
		t.Errorf("scans: %q", s.calls)
	}
	list, err := p.(adapter.Watcher).Playing(t.Context())
	want := []adapter.Playing{{TMDB: 5, Title: "A & B"}, {TMDB: 9, Title: "C"}, {Episode: true, Title: "Show", Season: 2, Number: 4}}
	if err != nil || len(list) != 3 || list[0] != want[0] || list[1] != want[1] || list[2] != want[2] {
		t.Errorf("playing: %v %+v", err, list)
	}
	replies["GET /status/sessions"] = o{"hello": 1}
	if _, err := p.(adapter.Watcher).Playing(t.Context()); err == nil {
		t.Error("an unknown reply must not count as nothing playing")
	}
}

func TestEmbyAndJellyfin(t *testing.T) {
	root := t.TempDir()
	film, fresh := filepath.Join(root, "Old (2020) {tmdb-5}"), filepath.Join(root, "New (2021) {tmdb-6}")
	os.Mkdir(film, 0o755)
	os.Mkdir(fresh, 0o755)
	replies := map[string]any{
		"GET /Library/VirtualFolders": []o{{"Name": "Movies", "ItemId": "lib", "Locations": []string{root}}},
		"POST /Library/Media/Updated": nil, "POST /Items/lib/Refresh": nil, "POST /Items/one/Refresh": nil,
		"GET /Items": o{"Items": []o{{"Id": "two", "Path": "/other/Old/Old.mkv"}, {"Id": "one", "Path": film + "/Old.mkv"}}},
		"GET /Sessions": []o{{"UserName": "idle"}, {"NowPlayingItem": o{"Type": "Movie", "Name": "Old", "ProviderIds": o{"Tmdb": "5"}}},
			{"NowPlayingItem": o{"Type": "Episode", "Name": "Two at once", "SeriesName": "Show", "ParentIndexNumber": 1, "IndexNumber": 3, "IndexNumberEnd": 4}}},
	}
	e := start(t, "X-Emby-Token", "good", replies)
	j := start(t, "Authorization", `MediaBrowser Token="good"`, replies)
	emby, jelly := open(t, "emby", adapter.Values{"url": e.url, "api_key": "good"}), open(t, "jellyfin", adapter.Values{"url": j.url, "api_key": "good"})
	for _, x := range []adapter.Service{emby, jelly} {
		if h := x.Check(t.Context()); h.State != adapter.OK {
			t.Errorf("check: %+v", h)
		}
		list, err := x.(adapter.Watcher).Playing(t.Context())
		if err != nil || len(list) != 3 || list[0] != (adapter.Playing{TMDB: 5, Title: "Old"}) || list[2] != (adapter.Playing{Episode: true, Title: "Show", Season: 1, Number: 4}) {
			t.Errorf("playing: %v %+v", err, list)
		}
		if err := x.(adapter.LibraryRefresher).Refresh(t.Context(), "/elsewhere"); err == nil {
			t.Error("a folder outside every library was accepted")
		}
		for _, f := range []string{film, fresh} {
			if err := x.(adapter.LibraryRefresher).Refresh(t.Context(), f); err != nil {
				t.Error(err)
			}
		}
	}
	os.Remove(film)
	emby.(adapter.LibraryRefresher).Refresh(t.Context(), film)
	jelly.(adapter.LibraryRefresher).Refresh(t.Context(), film)
	if len(e.calls) != 3 || !strings.Contains(e.calls[0], `"Modified"`) || !strings.Contains(e.calls[2], `"Deleted"`) {
		t.Errorf("Emby was told %q", e.calls)
	}
	if len(j.calls) != 3 || !strings.Contains(j.calls[0], "/Items/one/") || !strings.Contains(j.calls[1], "/Items/lib/") || !strings.Contains(j.calls[2], "/Items/lib/") {
		t.Errorf("Jellyfin was told %q", j.calls)
	}
}
