package library

import (
	"context"
	"io"
	"log/slog"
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
	"cachearr/internal/live"
	"cachearr/internal/prowlarr"
	"cachearr/internal/ratssearch"
	"cachearr/internal/release"
	"cachearr/internal/secret"
	"cachearr/internal/silo"
	"cachearr/internal/tmdb"
	"cachearr/internal/tvdb"
	"cachearr/internal/tvmaze"
)

type home struct {
	*Service
	t       *testing.T
	w       *fake.World
	library string
}

// finder stands in for Bazarr.
type finder bool

func (f finder) Replaces() bool                       { return bool(f) }
func (f finder) Check(context.Context) adapter.Health { return adapter.Health{State: adapter.OK} }

func hash(n string) string { return strings.Repeat(n, 40) }

func newHome(t *testing.T, releases ...fake.Release) *home {
	dir := t.TempDir()
	lib := filepath.Join(dir, "movies")
	w := &fake.World{Mount: filepath.Join(dir, "mount"), Releases: releases, Down: map[string]bool{}, LibraryRoot: lib, ShowRoot: filepath.Join(dir, "shows")}
	os.MkdirAll(filepath.Join(w.Mount, "__all__", "something else"), 0o755)
	os.MkdirAll(lib, 0o755)
	srv := httptest.NewServer(w.Handler())
	t.Cleanup(srv.Close)
	w.URL = srv.URL
	d, err := db.Open(t.Context(), filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	reg := adapter.NewRegistry()
	debrid.Register(reg, map[string]string{"torbox": srv.URL, "realdebrid": srv.URL, "alldebrid": srv.URL})
	debrid.RegisterMount(reg, map[string]string{"torbox": srv.URL})
	tmdb.Register(reg, srv.URL)
	tvdb.Register(reg, srv.URL)
	prowlarr.Register(reg)
	ratssearch.Register(reg)
	decypharr.Register(reg)
	silo.Register(reg)
	reg.Register(adapter.Definition{Kind: adapter.Subtitles, Type: "finder", Name: "Finder", Fields: []adapter.Field{{Key: "replace", Label: "Replace", Type: adapter.Bool}},
		New: func(v adapter.Values) (adapter.Service, error) { return finder(v["replace"] != "false"), nil }})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	box, _ := secret.New(make([]byte, 32))
	q, hub := jobs.New(d, log), live.New()
	conn := integrations.New(d, box, reg, q, hub)
	h := &home{New(d, conn, q, hub, log, filepath.Join(dir, "art")), t, w, lib}
	h.Times = tvmaze.New(srv.URL).Times
	h.Wait, h.Pause = 300*time.Millisecond, time.Millisecond
	if m, _ := h.Missing(t.Context()); !strings.Contains(m, "folder") {
		t.Error(m)
	}
	for typ, v := range map[string]adapter.Values{
		"torbox": {"api_key": "good"}, "tmdb": {"api_key": "good"}, "prowlarr": {"url": srv.URL, "api_key": "good"},
		"decypharr": {"url": srv.URL, "token": "good", "mount_path": w.Mount, "torbox": "torbox"}, "silo": {"url": srv.URL, "api_key": "good"}} {
		if health, err := conn.Test(t.Context(), "", integrations.Input{Type: typ, Values: v}); err != nil || health.State != adapter.OK {
			t.Fatal(typ, health, err)
		}
		if _, err := conn.Save(t.Context(), "sam", "", integrations.Input{Type: typ, Values: v}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.SaveSettings(t.Context(), "sam", Settings{Folder: lib, Shows: w.ShowRoot, Profile: "best4k", Available: "digital"}); err != nil {
		t.Fatal(err)
	}
	if m, _ := h.Missing(t.Context()); m != "" {
		t.Error(m)
	}
	return h
}

func (h *home) add(id int) *Movie {
	h.t.Helper()
	m, err := h.Add(h.t.Context(), "sam", id, "best4k")
	if err != nil {
		h.t.Fatal(err)
	}
	return m
}

func (h *home) look(id, hash string, manual bool) *Details {
	h.t.Helper()
	if err := h.search(h.t.Context(), request{ID: id, Hash: hash, Actor: "sam", Manual: manual}); err != nil {
		h.t.Fatal(err)
	}
	d, err := h.Details(h.t.Context(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return d
}

const (
	bunny  = 10378
	folder = "Big Buck Bunny (2008) {tmdb-10378}"
)

func three() []fake.Release {
	return []fake.Release{
		{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-BEST", Hash: hash("a"), Size: 2e9},
		{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-GOOD", Hash: hash("b"), Size: 6e8, Cached: true, HideHash: true},
		{Title: "Big.Buck.Bunny.2008.720p.WEB-DL.H264-OKAY", Hash: hash("c"), Size: 3e8, Cached: true},
		{Title: "Another.Film.2008.2160p.REMUX", Hash: hash("d"), Size: 3e9, Cached: true},
	}
}

// The milestone's goal: add a movie, get the best cached one linked, with the reasons kept.
func TestFirstMovie(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	if d.Status != "available" || d.Copy == nil || d.Copy.Hash != hash("b") || d.Copy.Service != "TorBox" || len(d.Copy.Points) != 7 {
		t.Fatalf("%+v %+v", d.Movie, d.Copy)
	}
	link := filepath.Join(h.library, folder, "Big Buck Bunny (2008) {tmdb-10378}.mkv")
	b, err := os.ReadFile(link)
	if err != nil || !strings.Contains(string(b), hash("b")) {
		t.Fatal("the link doesn't lead to the film", err)
	}
	if st, _ := os.Lstat(link); st.Mode()&os.ModeSymlink == 0 {
		t.Error("not a link")
	}
	n, _ := os.ReadFile(filepath.Join(h.library, folder, "movie.nfo"))
	if !strings.Contains(string(n), `<uniqueid type="tmdb" default="true">10378<`) || !strings.Contains(string(n), "summary &amp; more") {
		t.Errorf("%s", n)
	}
	for _, f := range []string{"poster.jpg", "fanart.jpg"} {
		if st, err := os.Lstat(filepath.Join(h.library, folder, f)); err != nil || !st.Mode().IsRegular() {
			t.Error(f, err)
		}
	}
	if len(h.w.Scanned) != 1 || h.w.Scanned[0] != "7:"+filepath.Join(h.library, folder) {
		t.Error(h.w.Scanned)
	}
	if len(d.Results) != 4 || d.Results[1].Hash != hash("c") || d.Results[2].Service != "" || !strings.Contains(d.Results[3].Reason, "title") {
		t.Errorf("%+v", d.Results)
	}
	if d.History[0].Action != "movie.server_told" || d.History[1].Action != "movie.linked" {
		t.Errorf("%+v", d.History)
	}

	// Searching again changes nothing, and adds nothing twice.
	if d = h.look(d.ID, "", true); d.Copy.Hash != hash("b") || len(h.w.Added) != 1 {
		t.Error(h.w.Added)
	}
	// A clearly better one replaces it, under the same name.
	h.w.Set(func(w *fake.World) { w.Releases[0].Cached = true })
	if d = h.look(d.ID, "", true); d.Copy.Hash != hash("a") {
		t.Errorf("%+v", d.Copy)
	}
	if b, _ := os.ReadFile(link); !strings.Contains(string(b), hash("a")) {
		t.Error("the link wasn't moved")
	}
	// A person's pick wins, even one the rules turned down.
	if d = h.look(d.ID, hash("d"), true); d.Copy.Hash != hash("d") || !d.Copy.Manual || d.History[1].Actor != "sam" {
		t.Errorf("%+v", d.Copy)
	}
	if d = h.look(d.ID, "", true); d.Copy.Hash != hash("d") {
		t.Error("a chosen release was replaced")
	}

	all, err := h.List(t.Context())
	if err != nil || len(all) != 1 || all[0].Added != "sam" || all[0].File == nil || all[0].File.Service == "" || all[0].File.Resolution == 0 || !all[0].File.Manual {
		t.Errorf("%+v %v", all, err)
	}

	// Removing deletes only what Cachearr made.
	mine := filepath.Join(h.library, folder, "my notes.txt")
	os.WriteFile(mine, nil, 0o644)
	if err := h.Remove(t.Context(), "sam", d.ID); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(filepath.Join(h.library, folder))
	if len(left) != 1 || left[0].Name() != "my notes.txt" {
		t.Error(left)
	}
	if _, err := os.Stat(filepath.Join(h.w.Mount, "__all__", three()[1].Title)); err != nil {
		t.Error("the debrid copy was touched")
	}
}

func TestDetailsAndRelated(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	i := d.Info
	if i.Rating != "PG" || i.Score != 6.5 || i.Budget != 150000 || i.Stage != "Released" || len(i.Directors) != 1 || i.Writers[0] != "Wri Ter" || len(i.Producers) != 1 ||
		len(i.Cast) != 2 || i.Cast[0].Role != "The Lead" || i.Cast[0].Photo != "face.jpg" || i.Keywords[0] != "open movie" || i.Collection.Name != "Open Movies" {
		t.Errorf("%+v", i)
	}
	for range 2 { // the second answer comes from memory
		r, err := h.Related(t.Context(), d.ID)
		if err != nil || r.Collection != "Open Movies" || len(r.Parts) != 3 || r.Parts[0].ID != d.ID || r.Parts[1].ID != "" || len(r.Recommended) != 2 {
			t.Fatalf("%+v %v", r, err)
		}
	}
	sintel := h.add(45745)
	h.w.Set(func(w *fake.World) { w.Down = map[string]bool{"tmdb": true} })
	if r, _ := h.Related(t.Context(), d.ID); r == nil || r.Parts[1].ID != sintel.ID {
		t.Error("a new movie isn't marked as in the library")
	}
}

func TestSearchShowsAtOnceAndRecordsWhen(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	if d.Searched == 0 {
		t.Error("the first search has no time")
	}
	h.db.Exec("UPDATE movies SET searched_at=1")
	if err := h.Search(t.Context(), "sam", d.ID, "", false); err != nil {
		t.Fatal(err)
	}
	if m, _ := h.get(t.Context(), d.ID); m.Status != "working" || m.Note == "" {
		t.Errorf("%+v", m)
	}
	if d = h.look(d.ID, "", true); d.Status != "available" || d.Searched <= 1 || d.Note == "" {
		t.Errorf("%+v", d.Movie)
	}
	// A search that couldn't run doesn't count as one.
	h.db.Exec("UPDATE movies SET searched_at=1")
	h.w.Set(func(w *fake.World) { w.Down = map[string]bool{"prowlarr": true} })
	if d = h.look(d.ID, "", true); d.Status != "available" || d.Searched != 1 {
		t.Errorf("%+v", d.Movie)
	}
}

func TestUncachedScoresBelowZero(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	n := 0
	for _, r := range d.Results {
		if r.Service == "" && r.Reason == "" {
			n++
			if last := r.Points[len(r.Points)-1]; r.Score >= 0 || last.Value != "Not cached" || last.Got != -100 {
				t.Errorf("%+v", r)
			}
		} else if r.Reason == "" && r.Score <= 0 {
			t.Errorf("%+v", r)
		}
	}
	if n == 0 {
		t.Error("the test needs a release that isn't cached")
	}
}

// Decypharr can list a new item and then forget it until its next refresh.
func TestForgottenAddIsNotBlamedOnTheRelease(t *testing.T) {
	r := three()
	for i := range r {
		r[i].Lost = true
	}
	h := newHome(t, r...)
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy != nil || d.Status != "wanted" || len(h.w.Added) != 1 || !strings.Contains(d.Note, "was added") {
		t.Fatalf("%q %+v %v", d.Note, d.Copy, h.w.Added)
	}
	first := h.w.Added[0]
	h.w.Set(func(w *fake.World) {
		for _, x := range w.Releases {
			if x.Title == first {
				w.Fill(x)
			}
		}
	})
	if d = h.look(d.ID, "", false); d.Copy == nil || d.Copy.Title != first || len(h.w.Added) != 1 {
		t.Errorf("%q %+v %v", d.Note, d.Copy, h.w.Added)
	}
}

// A release that fails to appear twice gives way to the next best.
func TestReleaseThatNeverAppears(t *testing.T) {
	r := three()
	r[1].Never = true
	h := newHome(t, r...)
	id := h.add(bunny).ID
	if d := h.look(id, "", false); d.Copy != nil || d.Status != "wanted" || d.Misses != 0 || d.Next > time.Now().Add(time.Hour).Unix() {
		t.Fatalf("%+v", d.Movie)
	}
	if d := h.look(id, "", false); d.Copy == nil || d.Copy.Title == r[1].Title {
		t.Errorf("%q %+v", d.Note, d.Copy)
	}
}

func TestUsualFolder(t *testing.T) {
	h := newHome(t)
	h.db.Exec("DELETE FROM settings WHERE key='library'")
	root := t.TempDir()
	h.Usual = filepath.Join(root, "library", "movies")
	if c, _ := h.Settings(t.Context()); c.Folder != "" {
		t.Error("used a library that isn't mapped:", c.Folder)
	}
	os.Mkdir(filepath.Join(root, "library"), 0o755)
	if c, _ := h.Settings(t.Context()); c.Folder != h.Usual {
		t.Error(c.Folder)
	}
}

// A media server can't scan a folder that's gone, so it's pointed at the one above.
func TestRemovalReachesTheMediaServer(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy == nil {
		t.Fatal(d.Note)
	}
	if err := h.Remove(t.Context(), "sam", d.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(h.library); len(left) != 0 {
		t.Error(left)
	}
	if n := len(h.w.Scanned); n != 2 || h.w.Scanned[1] != "7:"+h.library {
		t.Error(h.w.Scanned)
	}
}

func TestBadReleasesAreSkipped(t *testing.T) {
	r := three()
	r[0].Cached, r[0].AddError = true, "torbox: DMCA takedown"
	r[1].Broken = true
	h := newHome(t, append(r, fake.Release{Title: "Big.Buck.Bunny.2008.1080p.BluRay.REMUX.H264-RAR", Hash: hash("e"), Size: 9e8, Cached: true, Files: []string{"film.rar"}})...)
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy == nil || d.Copy.Hash != hash("c") || len(h.w.Added) != 3 {
		t.Fatalf("%+v %v", d.Copy, h.w.Added)
	}
	reasons := map[string]string{}
	for _, x := range d.Results {
		reasons[x.Hash] = x.Reason
	}
	if !strings.Contains(reasons[hash("a")], "allow") || !strings.Contains(reasons[hash("b")], "read") || !strings.Contains(reasons[hash("e")], "archive") {
		t.Error(reasons)
	}
	var lines int // the archive was never tried, so only the other two count
	var detail string
	h.db.QueryRow("SELECT COUNT(*),MAX(detail) FROM events WHERE action IN ('movie.release_failed','movie.releases_failed')").Scan(&lines, &detail)
	if lines != 1 || !strings.HasPrefix(detail, "2\n") || strings.Count(detail, "(1)") != 2 {
		t.Errorf("one search should log one line for what it skipped: %d, %q", lines, detail)
	}
	// Refused for policy reasons: never offered to that service again, however long passes or whoever asks.
	h.Now = func() time.Time { return time.Now().AddDate(5, 0, 0) }
	h.w.Set(func(w *fake.World) { w.Releases[0].AddError = "" })
	h.look(d.ID, "", true)
	if err := h.Search(t.Context(), "sam", d.ID, hash("a"), false); err == nil {
		t.Error("a refused release could be picked by hand")
	}
	for _, x := range h.w.Added[3:] {
		if x == r[0].Title {
			t.Error("re-added a release refused for policy reasons")
		}
	}
}

func TestTroubleIsNotBlamedOnReleases(t *testing.T) {
	h := newHome(t, three()...)
	id := h.add(bunny).ID
	check := func(what string) {
		t.Helper()
		d := h.look(id, "", false)
		var avoid int
		h.db.QueryRow("SELECT COUNT(*) FROM avoid").Scan(&avoid)
		if d.Status != "wanted" || d.Misses != 0 || avoid != 0 || !strings.Contains(d.Note, "try again") || d.Next > time.Now().Add(time.Hour).Unix() {
			t.Errorf("%s: %+v, %d avoided", what, d.Movie, avoid)
		}
	}
	for _, s := range []string{"prowlarr", "torbox", "decypharr"} {
		h.w.Set(func(w *fake.World) { w.Down = map[string]bool{s: true} })
		check(s)
	}
	h.w.Set(func(w *fake.World) { w.Down = nil; w.Releases[1].AddError = "torbox API error: Status: 429" })
	check("rate limit")
	h.w.Set(func(w *fake.World) {
		w.Releases[1].AddError = ""
		w.Releases[1].Never = true
		w.Down = map[string]bool{}
	})
	os.RemoveAll(filepath.Join(h.w.Mount, "__all__", "something else"))
	check("empty mount")
	// Silo or artwork being down doesn't stop the movie.
	h.w.Set(func(w *fake.World) { w.Releases[1].Never = false; w.Down = map[string]bool{"silo": true, "tmdb": true} })
	if d := h.look(id, "", false); d.Status != "available" || d.History[0].Action != "movie.server_failed" {
		t.Errorf("%+v", d.Movie)
	}
}

func TestNothingCachedIsAMiss(t *testing.T) {
	r := three()
	r[1].Cached, r[2].Cached = false, false
	h := newHome(t, r...)
	id := h.add(bunny).ID
	h.look(id, "", false)
	if d := h.look(id, "", false); d.Misses != 2 || d.Status != "wanted" || !strings.Contains(d.Note, "none are cached") || d.Next < time.Now().Add(20*time.Hour).Unix() || len(h.w.Added) != 0 {
		t.Errorf("%+v %v", d.Movie, h.w.Added)
	}
}

func TestReleaseDates(t *testing.T) {
	h := newHome(t)
	for id, want := range map[int]string{999001: "May 1, 2099", 999002: "No release date"} {
		m := h.add(id)
		if m.Status != "waiting" || !strings.Contains(m.Note, want) {
			t.Errorf("%+v", m)
		}
		if d := h.look(m.ID, "", false); d.Status != "waiting" || d.Searched != 0 {
			t.Errorf("searched early: %+v", d.Movie)
		}
	}
	if _, err := h.Add(t.Context(), "sam", 999001, "best4k"); err == nil {
		t.Error("added twice")
	}
}

func TestRealFilesAreSafe(t *testing.T) {
	h := newHome(t, three()...)
	mine := filepath.Join(h.library, folder, "Big Buck Bunny (2008) {tmdb-10378}.mkv")
	os.MkdirAll(filepath.Dir(mine), 0o755)
	os.WriteFile(mine, []byte("mine"), 0o644)
	d := h.look(h.add(bunny).ID, "", false)
	if b, _ := os.ReadFile(mine); string(b) != "mine" || d.Status == "available" || !strings.Contains(d.Note, "real file") {
		t.Errorf("%+v", d.Movie)
	}
	for _, bad := range []string{"", "movies", h.library + "/missing", filepath.Join(h.w.Mount, "__all__")} {
		if _, err := h.SaveSettings(t.Context(), "sam", Settings{Folder: bad, Profile: "best4k", Available: "digital"}); err == nil {
			t.Error("accepted folder", bad)
		}
	}
}

func TestRemovingStopsASearch(t *testing.T) {
	r := three()
	r[1].Never = true
	h := newHome(t, r...)
	h.Wait = time.Minute
	id := h.add(bunny).ID
	done := make(chan struct{})
	go func() { h.search(context.Background(), request{ID: id}); close(done) }()
	for m, _ := h.get(t.Context(), id); m != nil && !strings.Contains(m.Note, "Getting"); m, _ = h.get(t.Context(), id) {
		time.Sleep(5 * time.Millisecond)
	}
	if err := h.Remove(t.Context(), "sam", id); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the search kept going")
	}
	if left, _ := os.ReadDir(h.library); len(left) != 0 {
		t.Error(left)
	}
}

func TestKeepsDetailsFresh(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	h.db.Exec("UPDATE movies SET data=json_set(data,'$.overview','stale')")
	h.refresh(t.Context())
	if d = h.look(d.ID, "", false); d.Info.Overview != "stale" {
		t.Error("renewed too early")
	}
	h.Now = func() time.Time { return time.Now().AddDate(0, 0, 31) }
	if err := h.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if d = h.look(d.ID, "", false); d.Info.Overview == "stale" {
		t.Error("not renewed after a month")
	}
	if _, err := h.Art(t.Context(), "w342", "../secret.jpg"); err == nil {
		t.Error("odd picture name accepted")
	}
}

func TestProfileRules(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	first := d.Copy.Title
	save := func(id string, p release.Profile) *release.Profile {
		t.Helper()
		out, err := h.SaveProfile(t.Context(), "sam", id, p)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	p := release.BuiltIn()[0]
	group := release.Parse(first).Group
	// A penalty makes way for the next best, and a file that's in use is judged the same way.
	p.Rules = append(p.Rules, release.Rule{Kind: "group", Value: group, Points: 60})
	save("best4k", p)
	if d = h.look(d.ID, "", true); d.Copy.Title == first {
		t.Fatalf("%q kept %s", d.Note, first)
	}
	// With everything blocked, the current file stays and the page says why.
	p.Rules = []release.Rule{{Kind: "source", Value: "WEB-DL", Block: true}}
	save("best4k", p)
	kept := d.Copy.Title
	if d = h.look(d.ID, "", true); d.Copy.Title != kept || !strings.Contains(d.Note, "blocked by") {
		t.Errorf("%q %s", d.Note, d.Copy.Title)
	}
	blocked := 0
	for _, r := range d.Results {
		if strings.HasPrefix(r.Reason, "Blocked by 4K - Best") {
			blocked++
		}
	}
	if blocked == 0 {
		t.Errorf("%+v", d.Results)
	}
	// A person can still choose a blocked release themselves.
	for _, r := range d.Results {
		if r.Title == first {
			d = h.look(d.ID, r.Hash, true)
			break
		}
	}
	if d.Copy.Title != first || !d.Copy.Manual {
		t.Errorf("%q %+v %+v", d.Note, d.Copy, d.Results)
	}
	ctx := t.Context()
	if err := h.RestoreProfiles(ctx, "sam", "best4k"); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.Profiles(ctx); len(list) != 4 || list[0].Changed || len(list[0].Rules) != 1 || list[0].Rules[0].Value != "CAM" || list[0].Movies != 1 || !list[0].Default {
		t.Errorf("%+v", list)
	}
	mine := save("", release.Profile{Name: "Travel", Base: "small", MaxGB: 5})
	if _, err := h.SaveProfile(ctx, "sam", "", release.Profile{Name: "travel", Base: "small", MaxGB: 5}); err == nil {
		t.Error("two profiles with one name")
	}
	// Deleting one that's in use needs somewhere for its movies to go.
	for _, to := range []string{"", "best4k", "nope"} {
		if h.DeleteProfile(ctx, "sam", "best4k", to) == nil {
			t.Errorf("deleted with movies going to %q", to)
		}
	}
	for _, x := range [][2]string{{"best4k", mine.ID}, {"moderate4k", ""}, {"balanced", ""}, {"small", ""}} {
		if err := h.DeleteProfile(ctx, "sam", x[0], x[1]); err != nil {
			t.Fatal(x, err)
		}
	}
	if list, _ := h.Profiles(ctx); len(list) != 1 || list[0].ID != mine.ID || list[0].Movies != 1 || !list[0].Default {
		t.Errorf("%+v", list)
	}
	if h.DeleteProfile(ctx, "sam", mine.ID, "") == nil {
		t.Error("deleted the last profile")
	}
	if d = h.look(d.ID, "", true); d.Status != "available" || d.Profile != mine.ID {
		t.Errorf("%+v", d.Movie)
	}
	// Restoring brings back the original ones and leaves people's own alone.
	save(mine.ID, release.Profile{Name: "4k - best", Base: "small", MaxGB: 5})
	if h.RestoreProfiles(ctx, "sam", "") == nil {
		t.Error("two profiles with one name after restoring")
	}
	save(mine.ID, release.Profile{Name: "Trips", Base: "small", MaxGB: 5})
	if err := h.RestoreProfiles(ctx, "sam", ""); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.Profiles(ctx); len(list) != 5 || list[0].ID != "best4k" || list[4].Name != "Trips" || list[4].Movies != 1 {
		t.Errorf("%+v", list)
	}
	if h.RestoreProfiles(ctx, "sam", mine.ID) == nil {
		t.Error("reset a profile that isn't built in")
	}
	if err := h.DeleteProfile(ctx, "sam", mine.ID, "small"); err != nil {
		t.Error(err)
	}
	if set, _ := h.Settings(ctx); set.Profile != "small" || set.Folder != h.library {
		t.Errorf("%+v", set)
	}
}

// Between releases that score about the same, the one that's in the account already is used.
func TestUsesWhatIsThere(t *testing.T) {
	h := newHome(t,
		film("2160p.WEB-DL.H265-ONE", "a", true, false),
		film("2160p.WEB-DL.H265-TWO", "b", true, false),
		film("1080p.WEB-DL.H264-LOW", "c", true, false))
	again := func(there string) *Details {
		t.Helper()
		id := h.add(bunny).ID
		h.look(id, "", false)
		if there != "" {
			h.look(id, hash(there), true)
		}
		d, err := h.Details(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.Remove(t.Context(), "sam", id); err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := again("c"); d.Copy.Hash != hash("c") {
		t.Fatal(d.Copy.Title)
	}
	// The best is there from before, and so is a much worse one, which doesn't win for that.
	added := len(h.w.Added)
	if d := again(""); d.Copy.Hash != hash("a") || len(h.w.Added) != added {
		t.Fatal(d.Copy.Title, h.w.Added)
	}
	os.RemoveAll(filepath.Join(h.w.Mount, "__all__", "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-ONE"))
	if d := again("b"); d.Copy.Hash != hash("b") {
		t.Fatal(d.Copy.Title)
	}
	os.RemoveAll(filepath.Join(h.w.Mount, "__all__", "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-ONE"))
	added = len(h.w.Added)
	if d := again(""); d.Copy.Hash != hash("b") || d.Copy.Score != d.Results[0].Score || len(h.w.Added) != added {
		t.Error(d.Copy.Title, h.w.Added[added:])
	}
}

// A service can say it has a release and then show an empty folder. That's no reason to stop looking.
func TestEmptyFolderInTheMount(t *testing.T) {
	r := three()
	r[1].Bare = true
	h := newHome(t, r...)
	d := h.look(h.add(bunny).ID, "", false)
	if d.Status != "available" || d.Copy == nil || d.Copy.Hash != hash("c") {
		t.Fatalf("%+v %+v", d.Movie, d.Copy)
	}
	var why string
	h.db.QueryRow("SELECT reason FROM results WHERE movie_id=? AND hash=?", d.ID, hash("b")).Scan(&why)
	if why != "TorBox has it, but its folder is empty." {
		t.Error(why)
	}
}
