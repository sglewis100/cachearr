package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/events"
	"cachearr/internal/fake"
)

func (h *home) round() {
	h.t.Helper()
	if err := h.inspect(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) later(d time.Duration) {
	at := h.Now().Add(d)
	h.Now = func() time.Time { return at }
}

func (h *home) health() *Health {
	h.t.Helper()
	x, err := h.Health(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return x
}

func (h *home) folderOf(title string) string { return filepath.Join(h.w.Mount, "__all__", title) }

// lose makes releases vanish, as when the debrid service drops them.
func (h *home) lose(titles ...string) {
	h.w.Set(func(w *fake.World) {
		if w.Gone == nil {
			w.Gone = map[string]bool{}
		}
		for _, x := range w.Releases {
			if slices.Contains(titles, x.Title) {
				w.Gone[x.Hash] = true
				os.RemoveAll(filepath.Join(w.Mount, "__all__", x.Title))
			}
		}
	})
}

func (h *home) queued(kind string) (n int) {
	h.db.QueryRow("SELECT COUNT(*) FROM jobs WHERE status='queued' AND type=? AND payload LIKE '%\"Repair\":true%'", kind).Scan(&n)
	return
}

func (h *home) mend(id string) *Details {
	h.t.Helper()
	if err := h.search(h.t.Context(), request{ID: id, Repair: true}); err != nil {
		h.t.Fatal(err)
	}
	d, err := h.Details(h.t.Context(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return d
}

// The milestone's goal: a file that disappears is noticed, believed only after a second look, and replaced.
func TestBrokenMovieIsReplaced(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	h.lose(d.Copy.Title)
	h.round()
	if x := h.health(); len(x.Problems) != 1 || x.Problems[0].State != suspect || len(x.Avoided) != 0 || h.queued(jobSearch) != 0 {
		t.Fatalf("%+v", x)
	}
	h.later(5 * time.Minute)
	h.round()
	if h.health().Problems[0].State != suspect {
		t.Error("believed too soon")
	}
	h.later(6 * time.Minute)
	h.round()
	x := h.health()
	if x.Problems[0].State != broken || len(x.Avoided) != 1 || x.Avoided[0].Until != 0 || x.Avoided[0].Service != "torbox" || h.queued(jobSearch) != 1 {
		t.Fatalf("%+v", x)
	}
	if l, _ := h.List(t.Context()); !l[0].File.Broken {
		t.Error("not listed as broken")
	}
	d = h.mend(d.ID)
	if d.Copy.Hash != hash("c") || d.Copy.Health != "" || d.Status != "available" || len(h.health().Problems) != 0 {
		t.Fatalf("%+v %+v", d.Movie, d.Copy)
	}
	if n := slices.IndexFunc(d.History, func(e events.Event) bool { return e.Action == "movie.broken" }); n < 0 || !strings.Contains(d.History[n].Detail, "no longer has it") {
		t.Errorf("%+v", d.History)
	}
	// What TorBox dropped is never added there again, even when picked by hand or allowed.
	if err := h.Allow(t.Context(), "sam", "torbox", hash("b")); err == nil {
		t.Error("allowed")
	}
	if d = h.look(d.ID, hash("b"), true); d.Copy.Hash != hash("c") || strings.Count(strings.Join(h.w.Added, " "), "GOOD") != 1 {
		t.Error("added again", h.w.Added)
	}
}

func TestNothingToReplaceItWith(t *testing.T) {
	h := newHome(t, three()[1])
	d := h.look(h.add(bunny).ID, "", false)
	h.lose(d.Copy.Title)
	h.round()
	h.later(11 * time.Minute)
	h.round()
	d = h.mend(d.ID)
	if d.Status != "available" || d.Copy.Health != broken || !strings.Contains(d.Note, "keep looking") {
		t.Fatalf("%+v %+v", d.Movie, d.Copy)
	}
	h.db.Exec("DELETE FROM jobs")
	h.later(time.Minute)
	h.round()
	if h.queued(jobSearch) != 0 {
		t.Error("tried again at once")
	}
	h.later(2 * time.Hour)
	h.round()
	if h.queued(jobSearch) != 1 {
		t.Error("gave up")
	}
	// It comes back by itself.
	h.w.Fill(h.w.Releases[0])
	h.later(3 * time.Hour)
	h.round()
	if d = h.mend(d.ID); d.Copy.Health != "" || d.History[0].Action != "movie.recovered" {
		t.Errorf("%+v %+v", d.Copy, d.History[0])
	}
}

func TestOutagesBlameNoFile(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	all := h.folderOf("")
	fine := func(what string) {
		t.Helper()
		for range 4 {
			h.round()
			h.later(11 * time.Minute)
		}
		x := h.health()
		if len(x.Avoided) != 0 || h.queued(jobSearch) != 0 || x.Trouble == "" || slices.ContainsFunc(x.Problems, func(p Problem) bool { return p.State != suspect }) {
			t.Errorf("%s: %+v", what, x)
		}
	}
	os.Rename(all, all+"-away")
	os.Mkdir(all, 0o755)
	fine("empty mount")
	os.Remove(all)
	fine("no mount")
	os.Rename(all+"-away", all)
	os.Rename(h.folderOf(d.Copy.Title), h.folderOf("hidden"))
	h.w.Set(func(w *fake.World) { w.Down = map[string]bool{"torbox": true} })
	h.db.Exec("UPDATE copies SET check_at=0")
	// The fake service's account page stays up, so this is about its list of torrents.
	fine("TorBox down")
	os.Rename(h.folderOf("hidden"), h.folderOf(d.Copy.Title))
	h.round()
	if x := h.health(); len(x.Problems) != 0 || x.Trouble != "" {
		t.Errorf("%+v", x)
	}
}

func singlesOf() []fake.Release {
	return []fake.Release{pack("Open.Show.S01E01.1080p.WEB-DL.H264-A", "a", true), pack("Open.Show.S01E02.1080p.WEB-DL.H264-B", "b", true),
		pack("Open.Show.S01E03.1080p.WEB-DL.H264-C", "c", true), pack("Open.Show.S01E04.1080p.WEB-DL.H264-D", "d", true), pack("Open.Show.S02E01.1080p.WEB-DL.H264-E", "e", true)}
}

func TestManyFailuresStopRepairs(t *testing.T) {
	h := newHome(t, singlesOf()...)
	d := h.addShow("all")
	h.hunt(d.ID, 1, 0, "")
	d = h.hunt(d.ID, 2, 0, "")
	if d.states(1) != "rrrr" || d.states(2) != "ruu" {
		t.Fatal(d.states(1), d.states(2))
	}
	h.w.Set(func(w *fake.World) {
		for _, x := range w.Releases {
			os.RemoveAll(filepath.Join(w.Mount, "__all__", x.Title))
		}
	})
	for range 3 {
		h.round()
		h.later(11 * time.Minute)
	}
	x := h.health()
	if !x.Paused || !strings.Contains(x.Reason, "5 of 5") || len(x.Avoided) != 0 || h.queued(jobShowSearch) != 0 {
		t.Fatalf("%+v", x)
	}
	// It ends by itself once the files are back.
	h.w.Set(func(w *fake.World) {
		for _, x := range w.Releases {
			w.Fill(x)
		}
	})
	h.round()
	if x = h.health(); x.Paused || len(x.Problems) != 0 {
		t.Fatalf("%+v", x)
	}
	// Or when a person says so, and then the files count as broken.
	h.w.Set(func(w *fake.World) {
		for _, x := range w.Releases {
			os.RemoveAll(filepath.Join(w.Mount, "__all__", x.Title))
		}
	})
	h.round()
	if !h.health().Paused {
		t.Fatal("not paused")
	}
	h.later(11 * time.Minute)
	if err := h.Resume(t.Context(), "sam"); err != nil {
		t.Fatal(err)
	}
	h.round()
	if x = h.health(); x.Paused || x.Problems[0].State != broken || h.queued(jobShowSearch) != 2 { // one per season
		t.Fatalf("%+v %d", x, h.queued(jobShowSearch))
	}
}

// An hour after a pause every failed file is read again. Few that still fail are replaced, and with many a
// person has to look.
func TestPauseEndsByItself(t *testing.T) {
	setup := func() *home {
		h := newHome(t, singlesOf()...)
		d := h.addShow("all")
		h.hunt(d.ID, 1, 0, "")
		h.hunt(d.ID, 2, 0, "")
		h.w.Set(func(w *fake.World) {
			for _, x := range w.Releases {
				os.RemoveAll(filepath.Join(w.Mount, "__all__", x.Title))
			}
		})
		for range 3 {
			h.round()
			h.later(11 * time.Minute)
		}
		if x := h.health(); !x.Paused || x.Again <= h.Now().Unix() {
			t.Fatalf("%+v", x)
		}
		return h
	}
	back := func(h *home, from, to int) {
		h.w.Set(func(w *fake.World) {
			for _, x := range w.Releases[from:to] {
				w.Fill(x)
			}
		})
	}
	h := setup()
	back(h, 0, 3)
	h.round()
	if x := h.health(); !x.Paused || len(x.Avoided) != 0 { // not before its time
		t.Fatalf("%+v", x)
	}
	h.later(time.Hour)
	h.round()
	if x := h.health(); x.Paused || len(x.Problems) != 2 || x.Problems[0].State != broken || len(x.Avoided) != 2 || h.queued(jobShowSearch) == 0 {
		t.Fatalf("%+v", x)
	}

	h = setup()
	h.later(time.Hour)
	h.round()
	if x := h.health(); !x.Paused || x.Again != 0 || !strings.Contains(x.Reason, "5 files") || len(x.Avoided) != 0 {
		t.Fatalf("%+v", x)
	}
	h.later(5 * time.Hour)
	h.round()
	if x := h.health(); !x.Paused || len(x.Avoided) != 0 { // it waits for as long as it takes
		t.Fatalf("%+v", x)
	}
	var told int
	h.db.QueryRow("SELECT COUNT(*) FROM events WHERE action='health.help'").Scan(&told)
	if told != 1 {
		t.Fatal(told)
	}
	// A person who doesn't want to wait gets all of them read at once, also what failed a minute ago.
	h.db.Exec("UPDATE episode_copies SET health='suspect',since=?1,check_at=?1+600 WHERE current=1", h.Now().Unix()-60)
	back(h, 0, 2)
	if err := h.Resume(t.Context(), "sam"); err != nil {
		t.Fatal(err)
	}
	h.round()
	if x := h.health(); x.Paused || len(x.Problems) != 3 || x.Problems[0].State != broken || len(x.Avoided) != 3 || h.queued(jobShowSearch) == 0 {
		t.Fatalf("%+v", x)
	}
	back(h, 0, 5)
	h.later(2 * time.Hour)
	h.round()
	if x := h.health(); x.Paused || len(x.Problems) != 0 {
		t.Fatalf("%+v", x)
	}
}

func TestBrokenEpisodeIsReplaced(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...),
		pack("Open.Show.S01E02.720p.WEB-DL.H264-SPARE", "b", true))
	d := h.addShow("first")
	d = h.hunt(d.ID, 1, 0, "")
	os.WriteFile(filepath.Join(h.folderOf("Open.Show.S01.1080p.WEB-DL.H264-GOOD"), "Open.Show.S01E02.mkv"), make([]byte, 1<<17), 0o644) // no longer a video
	h.db.Exec("UPDATE episode_copies SET check_at=0")
	h.round()
	h.later(11 * time.Minute)
	h.round()
	x := h.health()
	if len(x.Problems) != 1 || x.Problems[0].State != broken || x.Avoided[0].Service != "*" || x.Avoided[0].Strikes != 1 || h.queued(jobShowSearch) != 1 {
		t.Fatalf("%+v", x)
	}
	if l, _ := h.Shows(t.Context()); l[0].Broken != 1 || l[0].Ready != 4 {
		t.Errorf("%+v", l[0])
	}
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Repair: true}); err != nil {
		t.Fatal(err)
	}
	d = h.see(d.ID)
	for _, e := range d.season(1).Episodes {
		want := hash("a")
		if e.Number == 2 {
			want = hash("b")
		}
		if e.Copy.Hash != want || e.Copy.Health != "" {
			t.Errorf("%d %+v", e.Number, e.Copy)
		}
	}
	if d.season(1).Note != "Replaced the broken files." {
		t.Error(d.season(1).Note)
	}
}

func TestExpiredItemIsAddedAgain(t *testing.T) {
	h := newHome(t, three()[1])
	d := h.look(h.add(bunny).ID, "", false)
	h.lose(d.Copy.Title)
	h.db.Exec("UPDATE copies SET ok_at=?", h.Now().AddDate(0, 0, -40).Unix())
	h.round()
	h.later(11 * time.Minute)
	h.round()
	if x := h.health(); len(x.Avoided) != 0 || x.Problems[0].State != broken {
		t.Fatalf("%+v", x)
	}
	h.w.Set(func(w *fake.World) { w.Gone = nil })
	if d = h.mend(d.ID); d.Copy.Hash != hash("b") || d.Copy.Health != "" || len(h.w.Added) != 2 {
		t.Errorf("%+v %v", d.Copy, h.w.Added)
	}
}

func TestFixByHand(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	fix := func(how string) {
		t.Helper()
		if err := h.search(t.Context(), request{ID: d.ID, Actor: "sam", Manual: true, Fix: how}); err != nil {
			t.Fatal(err)
		}
		d, _ = h.Details(t.Context(), d.ID)
	}
	if fix("check"); d.Copy.Hash != hash("b") || !strings.Contains(d.Note, "nothing changed") || len(h.health().Avoided) != 0 {
		t.Fatalf("%+v", d.Movie)
	}
	if fix("wrong"); d.Copy.Hash != hash("c") || h.health().Avoided[0].Service != "*" {
		t.Fatalf("%+v %+v", d.Copy, h.health())
	}
	if err := h.Allow(t.Context(), "sam", "*", hash("b")); err != nil || len(h.health().Avoided) != 0 {
		t.Error(err)
	}
	os.Remove(filepath.Join(h.folderOf(d.Copy.Title), d.Copy.Title+".mkv"))
	if fix("check"); d.Copy.Hash != hash("b") { // believed at once, since a person saw it too
		t.Fatalf("%+v %+v", d.Movie, d.Copy)
	}
	if err := h.Fix(t.Context(), "sam", d.ID, 0, 0, false); err != nil {
		t.Error(err)
	}

	h = newHome(t, singlesOf()...)
	s := h.addShow("first")
	h.hunt(s.ID, 1, 0, "")
	if err := h.searchShow(t.Context(), showRequest{ID: s.ID, Season: 1, Episode: 2, Actor: "sam", Fix: "check"}); err != nil {
		t.Fatal(err)
	}
	if e := h.see(s.ID).season(1); !strings.Contains(e.Episodes[1].Note, "nothing changed") || strings.Contains(e.Episodes[1].Note, "stays") || e.Working != -1 {
		t.Errorf("%+v", e.Episodes[1])
	}
	if err := h.searchShow(t.Context(), showRequest{ID: s.ID, Season: 1, Episode: 2, Actor: "sam", Fix: "wrong"}); err != nil {
		t.Fatal(err)
	}
	if e := h.see(s.ID).season(1).Episodes[1]; e.Copy.Health != wrong || !strings.Contains(e.Note, "keep looking") {
		t.Errorf("%+v %+v", e, e.Copy)
	}
	h.later(2 * time.Hour)
	h.round()
	if e := h.see(s.ID).season(1).Episodes[1]; e.Copy.Health != wrong || h.queued(jobShowSearch) != 1 {
		t.Errorf("%+v", e.Copy)
	}
}

func TestDeletedLinkIsPutBack(t *testing.T) {
	h := newHome(t, three()...)
	m := h.add(bunny)
	h.look(m.ID, "", false)
	os.WriteFile(filepath.Join(h.library, "something"), nil, 0o644)
	link := filepath.Join(h.library, folder, "Big Buck Bunny (2008) {tmdb-10378}.mkv")
	os.Remove(link)
	h.db.Exec("UPDATE copies SET check_at=0")
	h.round()
	if _, err := os.Stat(link); err != nil || len(h.health().Problems) != 0 {
		t.Error(err)
	}
}

func TestStrikes(t *testing.T) {
	h := newHome(t)
	at := time.Unix(1_800_000_000, 0)
	h.Now = func() time.Time { return at }
	days := func() int64 {
		var until int64
		h.db.QueryRow("SELECT until FROM avoid WHERE hash='x'").Scan(&until)
		return (until - at.Unix()) / 86400
	}
	hit := func() {
		if err := h.strike(t.Context(), h.db, "torbox", "x", "Title", "why", false, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []int64{1, 3, 180, 180} {
		hit()
		hit() // the same incident
		if got := days(); got != want {
			t.Errorf("got %d days, want %d", got, want)
		}
		at = at.AddDate(0, 0, int(want)).Add(time.Hour)
	}
	hit()
	if err := forgive(t.Context(), h.db, "torbox", "x", at); err != nil || days() != 0 {
		t.Error(err, days())
	}
}
