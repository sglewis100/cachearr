package imports

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/db"
	"cachearr/internal/debrid"
	"cachearr/internal/decypharr"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
	"cachearr/internal/jobs"
	"cachearr/internal/library"
	"cachearr/internal/live"
	"cachearr/internal/prowlarr"
	"cachearr/internal/secret"
	"cachearr/internal/servarr"
	"cachearr/internal/tmdb"
	"cachearr/internal/tvmaze"
)

type rig struct {
	*Service
	t              *testing.T
	w              *fake.World
	lib            *library.Service
	now            time.Time
	radarr, sonarr string
	wrote          bool // whether anything but reading was asked of Sonarr or Radarr
}

// apps stands in for Sonarr and Radarr.
func (r *rig) apps() string {
	answers := map[string]string{
		"/radarr/api/v3/system/status":  `{"appName":"Radarr","version":"6.0"}`,
		"/sonarr/api/v3/system/status":  `{"appName":"Sonarr","version":"4.0"}`,
		"/radarr/api/v3/tag":            `[{"id":1,"label":"kids"}]`,
		"/sonarr/api/v3/tag":            `[]`,
		"/radarr/api/v3/qualityprofile": `[{"id":4,"name":"HD"}]`,
		"/sonarr/api/v3/qualityprofile": `[{"id":4,"name":"HD"}]`,
		"/radarr/api/v3/movie": `[
			{"id":1,"title":"Big Buck Bunny","year":2008,"tmdbId":10378,"monitored":true,"hasFile":true,"sizeOnDisk":5000,"qualityProfileId":4,"tags":[1],"genres":["Comedy"],"added":"2024-01-02T03:04:05Z","movieFile":{"quality":{"quality":{"resolution":1080}}}},
			{"id":2,"title":"Sintel","year":2010,"tmdbId":45745,"monitored":false,"qualityProfileId":4,"added":"0001-01-01T00:00:00Z"},
			{"id":3,"title":"Home Video","year":2020,"tmdbId":0},
			{"id":4,"title":"Gone From TMDB","year":2020,"tmdbId":5}]`,
		"/sonarr/api/v3/series": `[{"id":9,"title":"Open Show","year":2020,"tvdbId":7777,"monitored":true,"monitorNewItems":"all","qualityProfileId":4,"statistics":{"episodeFileCount":2,"episodeCount":4,"sizeOnDisk":900}}]`,
		"/sonarr/api/v3/episode": `[
			{"seasonNumber":1,"episodeNumber":1,"airDate":"2020-01-06","monitored":false,"hasFile":true},
			{"seasonNumber":1,"episodeNumber":2,"airDate":"2020-01-13","monitored":false,"hasFile":false},
			{"seasonNumber":1,"episodeNumber":3,"airDate":"2020-01-27","monitored":true,"hasFile":false},
			{"seasonNumber":1,"episodeNumber":4,"airDate":"2020-01-20","monitored":false,"hasFile":false}]`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, q *http.Request) {
		r.wrote = r.wrote || q.Method != "GET"
		a, ok := answers[q.URL.Path]
		if q.Header.Get("X-Api-Key") != "good" {
			rw.WriteHeader(401)
			return
		} else if !ok {
			rw.WriteHeader(404)
		}
		rw.Header().Set("Content-Type", "application/json")
		io.WriteString(rw, a)
	}))
	r.t.Cleanup(srv.Close)
	return srv.URL
}

func setup(t *testing.T) *rig {
	dir := t.TempDir()
	r := &rig{t: t, now: time.Now()}
	r.w = &fake.World{Mount: filepath.Join(dir, "mount"), Down: map[string]bool{}, LibraryRoot: filepath.Join(dir, "movies"), ShowRoot: filepath.Join(dir, "shows"),
		Releases: []fake.Release{{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-ONE", Hash: strings.Repeat("a", 40), Size: 9e9, Cached: true}}}
	for _, p := range []string{filepath.Join(r.w.Mount, "__all__", "x"), r.w.LibraryRoot, r.w.ShowRoot} {
		os.MkdirAll(p, 0o755)
	}
	srv := httptest.NewServer(r.w.Handler())
	t.Cleanup(srv.Close)
	r.w.URL = srv.URL
	d, err := db.Open(t.Context(), filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	reg := adapter.NewRegistry()
	debrid.Register(reg, map[string]string{"torbox": srv.URL})
	tmdb.Register(reg, srv.URL)
	prowlarr.Register(reg)
	decypharr.Register(reg)
	servarr.Register(reg)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	box, _ := secret.New(make([]byte, 32))
	q, hub := jobs.New(d, log), live.New()
	q.Poll = 10 * time.Millisecond
	conn := integrations.New(d, box, reg, q, hub)
	r.lib = library.New(d, conn, q, hub, log, filepath.Join(dir, "art"))
	r.lib.Times = tvmaze.New(srv.URL).Times
	r.lib.Wait = 300 * time.Millisecond
	apps := r.apps()
	save := func(typ string, v adapter.Values) string {
		i, err := conn.Save(t.Context(), "sam", "", integrations.Input{Type: typ, Values: v})
		if err != nil {
			t.Fatal(typ, err)
		}
		return i.ID
	}
	save("torbox", adapter.Values{"api_key": "good"})
	save("tmdb", adapter.Values{"api_key": "good"})
	save("prowlarr", adapter.Values{"url": srv.URL, "api_key": "good"})
	save("decypharr", adapter.Values{"url": srv.URL, "token": "good", "mount_path": r.w.Mount, "torbox": "torbox"})
	r.radarr = save("radarr", adapter.Values{"url": apps + "/radarr", "api_key": "good"})
	r.sonarr = save("sonarr", adapter.Values{"url": apps + "/sonarr", "api_key": "good"})
	if h, err := conn.Test(t.Context(), "", integrations.Input{Type: "sonarr", Values: adapter.Values{"url": apps + "/radarr", "api_key": "good"}}); err != nil || h.State != adapter.Failed || !strings.Contains(h.Message, "Radarr") {
		t.Error(h, err)
	}
	if _, err := r.lib.SaveSettings(t.Context(), "sam", library.Settings{Folder: r.w.LibraryRoot, Shows: r.w.ShowRoot, Profile: "best4k", Available: "digital"}); err != nil {
		t.Fatal(err)
	}
	r.Service = New(d, conn, r.lib, hub, log)
	r.Now = func() time.Time { return r.now }
	ctx, stop := context.WithCancel(t.Context())
	ran := make(chan struct{})
	go func() { q.Run(ctx, 2); close(ran) }()
	t.Cleanup(func() { stop(); <-ran })
	return r
}

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

// go on until the queue stands still, for up to ten seconds.
func (r *rig) finish() []Item {
	r.t.Helper()
	for range 1000 {
		r.must(r.Round(r.t.Context()))
		x, err := r.State(r.t.Context())
		r.must(err)
		busy := false
		for _, i := range x.Items {
			busy = busy || i.Status == "working" || i.Status == "waiting"
		}
		if !busy {
			return x.Items
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatal("it never ended")
	return nil
}

func (r *rig) status() (s string) {
	x, err := r.State(r.t.Context())
	r.must(err)
	for _, i := range x.Items {
		s += i.Status[:1]
	}
	return
}

func TestMovies(t *testing.T) {
	r := setup(t)
	list, err := r.Titles(t.Context(), r.radarr)
	r.must(err)
	if len(list) != 4 || list[0].Resolution != 1080 || list[0].Quality != "HD" || list[0].Tags[0] != "kids" || list[0].Files != 1 || list[0].Added == 0 || list[1].Added != 0 || !list[2].Unknown || list[0].InLibrary != "" {
		b, _ := json.Marshal(list)
		t.Fatalf("%s", b)
	}
	if _, err := r.Add(t.Context(), "sam", Choice{Source: r.radarr, IDs: []int{1}, Profile: "nope"}); err == nil {
		t.Error("took an unknown profile")
	}
	n, err := r.Add(t.Context(), "sam", Choice{Source: r.radarr, IDs: []int{1, 2, 3, 4, 99}, Profile: "best4k"})
	r.must(err)
	if n != 3 {
		t.Fatal(n)
	}
	if _, err := r.Add(t.Context(), "sam", Choice{Source: r.radarr, IDs: []int{1}, Profile: "best4k"}); err == nil {
		t.Error("queued it twice")
	}
	if _, err := r.lib.Add(t.Context(), "kim", 45745, "best4k"); err != nil { // someone adds it meanwhile
		t.Fatal(err)
	}
	items := r.finish()
	if items[0].Status != "done" || items[0].Note != "Ready to watch." || items[1].Status != "skipped" || items[1].TitleID == "" || items[2].Status != "failed" || !strings.Contains(items[2].Note, "TMDB") {
		t.Fatalf("%+v", items)
	}
	var detail string
	r.must(r.db.QueryRow("SELECT group_concat(detail,'|') FROM events WHERE action='import.finished'").Scan(&detail))
	if detail != "1 added, 1 already in Cachearr, 1 couldn't be imported." {
		t.Error(detail)
	}
	all, err := r.lib.List(t.Context())
	r.must(err)
	for _, m := range all {
		if m.Info.TMDB == 10378 && m.Added != "sam" {
			t.Errorf("added by %q", m.Added)
		}
	}
	if r.wrote {
		t.Error("changed something in Radarr")
	}
}

func TestPace(t *testing.T) {
	r := setup(t)
	r.must(r.SaveSettings(t.Context(), Settings{Paused: true, PerHour: 1}))
	_, err := r.Titles(t.Context(), r.radarr)
	r.must(err)
	_, err = r.Add(t.Context(), "sam", Choice{Source: r.radarr, IDs: []int{1, 2}, Profile: "best4k"})
	r.must(err)
	r.must(r.Round(t.Context()))
	if r.status() != "ww" {
		t.Fatal(r.status())
	}
	var first string
	rows := func() { r.must(r.db.QueryRow("SELECT group_concat(status) FROM imports").Scan(&first)) }
	if rows(); first != "waiting,waiting" {
		t.Fatal(first) // paused
	}
	r.must(r.SaveSettings(t.Context(), Settings{PerHour: 1}))
	for range 200 {
		r.must(r.Round(t.Context()))
		if rows(); first == "done,waiting" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.must(r.Round(t.Context()))
	x, err := r.State(t.Context())
	r.must(err)
	if rows(); first != "done,waiting" || x.NextAt != r.now.Unix()+3600 {
		t.Fatal(first, x.NextAt)
	}
	r.now = r.now.Add(61 * time.Minute)
	r.finish()
}

func TestTriesAgain(t *testing.T) {
	r := setup(t)
	_, err := r.Titles(t.Context(), r.radarr)
	r.must(err)
	_, err = r.Add(t.Context(), "sam", Choice{Source: r.radarr, IDs: []int{1}, Profile: "best4k"})
	r.must(err)
	r.w.Set(func(w *fake.World) { w.Down["tmdb"] = true })
	r.must(r.Round(t.Context()))
	x, err := r.State(t.Context())
	r.must(err)
	if x.Items[0].Status != "waiting" || !strings.Contains(x.Items[0].Note, "try again") {
		t.Fatalf("%+v", x.Items[0])
	}
	r.w.Set(func(w *fake.World) { w.Down["tmdb"] = false })
	// As if the app stopped while adding it.
	_, err = r.db.Exec("UPDATE imports SET status='working',next_at=0")
	r.must(err)
	if items := r.finish(); items[0].Status != "done" {
		t.Fatalf("%+v", items)
	}
	r.must(r.Remove(t.Context(), []int64{x.Items[0].ID}))
	if r.status() != "" {
		t.Error("still listed")
	}
}

// The show is known by its TVDB number only, and the same episodes are wanted as in Sonarr. Its last
// two are numbered the other way around there, so their dates decide.
func TestSameEpisodes(t *testing.T) {
	r := setup(t)
	_, err := r.Titles(t.Context(), r.sonarr)
	r.must(err)
	_, err = r.Add(t.Context(), "sam", Choice{Source: r.sonarr, IDs: []int{9}, Profile: "best4k", Get: "same"})
	r.must(err)
	items := r.finish()
	if items[0].Status != "done" || items[0].TitleID == "" {
		t.Fatalf("%+v", items)
	}
	var wanted string
	r.must(r.db.QueryRow("SELECT group_concat(season||'x'||number,' ') FROM (SELECT * FROM episodes WHERE wanted=1 ORDER BY season,number)").Scan(&wanted))
	if wanted != "1x1 1x4 2x1 2x2 2x3" {
		t.Error(wanted)
	}
	var follow bool
	r.must(r.db.QueryRow("SELECT follow FROM shows").Scan(&follow))
	list, err := r.Titles(t.Context(), r.sonarr)
	r.must(err)
	if !follow || list[0].InLibrary != items[0].TitleID {
		t.Error(follow, list[0].InLibrary)
	}
}
