package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/fake"
	"cachearr/internal/release"
)

const openShow = 777

func (h *home) addShow(get string) *ShowDetails {
	h.t.Helper()
	x, err := h.AddShow(h.t.Context(), "sam", NewShow{TMDB: openShow, Profile: "best4k", Get: get})
	if err != nil {
		h.t.Fatal(err)
	}
	return h.see(x.ID)
}

func (h *home) see(id string) *ShowDetails {
	h.t.Helper()
	d, err := h.ShowDetails(h.t.Context(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return d
}

func (h *home) hunt(id string, season, number int, hash string) *ShowDetails {
	h.t.Helper()
	if err := h.searchShow(h.t.Context(), showRequest{ID: id, Season: season, Episode: number, Hash: hash, Actor: "sam"}); err != nil {
		h.t.Fatal(err)
	}
	return h.see(id)
}

func (d *ShowDetails) season(n int) *Season {
	return d.Seasons[slices.IndexFunc(d.Seasons, func(s *Season) bool { return s.Number == n })]
}

// states lists a season's episodes as r(eady), m(issing), u(naired) or s(kipped).
func (d *ShowDetails) states(n int) string {
	out := ""
	for _, e := range d.season(n).Episodes {
		out += e.Status[:1]
	}
	return out
}

func pack(title, h string, cached bool, files ...string) fake.Release {
	return fake.Release{Title: title, Hash: hash(h), Size: 5e8, Cached: cached, Files: files}
}

func episodeFiles(season int, numbers ...int) (out []string) {
	for _, n := range numbers {
		out = append(out, fmt.Sprintf("Open.Show.S%02dE%02d.mkv", season, n))
	}
	return
}

func (h *home) link(id string, season, number int) string {
	h.t.Helper()
	e := h.see(id).season(season).Episodes[number-1]
	b, err := os.Readlink(e.link)
	if err != nil {
		h.t.Fatal(season, number, err)
	}
	return b
}

func TestShowSeason(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01.2160p.WEB-DL.H265-BEST", "a", false, episodeFiles(1, 1, 2, 3, 4)...),
		pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "b", true, episodeFiles(1, 1, 2, 3)...), // lacks the finale
		pack("Open.Show.S01E04.720p.WEB-DL.H264-LAST", "c", true),
		pack("Open.Show.S01E01.1080p.BluRay.H264-ONE", "d", true),
		pack("Open.Show.S02E01.1080p.WEB-DL.H264-NEW", "e", true),
		pack("Open.Show.S02E02.1080p.WEB-DL.H264-EARLY", "f", true))
	d := h.addShow("all")
	if d.states(0) != "s" || d.states(1) != "mmmm" || d.states(2) != "muu" || d.Seasons[2].Number != 0 {
		t.Fatal(d.states(0), d.states(1), d.states(2))
	}
	d = h.hunt(d.ID, anySeason, 0, "")
	if d.states(1) != "rrrr" || d.states(2) != "muu" || d.season(1).Note != "Linked all 4 episodes." || d.season(1).Working != -1 {
		t.Fatalf("%s %s %+v", d.states(1), d.states(2), d.season(1))
	}
	// One season release is used for as much as possible, so the episodes match.
	for n, want := range map[int]string{1: "S01E01.mkv", 2: "S01E02.mkv", 3: "S01E03.mkv", 4: "LAST.mkv"} {
		if got := h.link(d.ID, 1, n); !strings.HasSuffix(got, want) {
			t.Error(n, got)
		}
	}
	if !slices.Contains(h.w.Asked, "Open Show S01") || !slices.Contains(h.w.Asked, "Open Show S01E04") || slices.Contains(h.w.Asked, "Open Show S01E02") {
		t.Error(h.w.Asked)
	}
	folder := filepath.Join(h.w.ShowRoot, "Open Show (2020) {tmdb-777}")
	for _, f := range []string{"tvshow.nfo", "poster.jpg", "fanart.jpg", "Season 01/Open Show (2020) - S01E01 - Pilot.mkv", "Season 01/Open Show (2020) - S01E01 - Pilot.nfo", "Season 01/Open Show (2020) - S01E02 - Second - Part - Two.mkv"} {
		if _, err := os.Stat(filepath.Join(folder, f)); err != nil {
			t.Error(err)
		}
	}
	if !slices.Contains(h.w.Scanned, "8:"+folder) {
		t.Error(h.w.Scanned)
	}
	d = h.hunt(d.ID, anySeason, 0, "")
	if d.states(2) != "ruu" {
		t.Error(d.states(2))
	}
	list, err := h.Shows(t.Context())
	if err != nil || len(list) != 1 || list[0].Ready != 5 || list[0].Missing != 0 || list[0].Next == nil || list[0].Next.Number != 2 || list[0].Added != "sam" || list[0].Working || list[0].Searching != 0 || list[0].Unaired == 0 || len(list[0].Files) == 0 || list[0].Files[0].Resolution != 1080 {
		t.Errorf("%+v %v", list[0], err)
	}
	rs, _ := h.ShowResults(t.Context(), d.ID, 1, 0)
	if len(rs) < 3 || !slices.ContainsFunc(rs, func(r ShowResult) bool { return r.Covers == "Season 1, episodes 1 to 3" && r.Service == "TorBox" }) {
		t.Errorf("%+v", rs)
	}
	// Nothing but Cachearr's own files goes when it's removed.
	os.WriteFile(filepath.Join(folder, "mine.txt"), nil, 0o644)
	if err := h.RemoveShow(t.Context(), "sam", d.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(folder + "/*"); len(left) != 1 {
		t.Error(left)
	}
}

// The milestone's goal: a running show is picked up after it airs, and never searched for early.
func TestShowAirs(t *testing.T) {
	h := newHome(t, pack("Open.Show.S02E02.1080p.WEB-DL.H264-NEW", "a", true))
	d := h.addShow("new")
	if d.states(1) != "ssss" || d.states(2) != "suu" {
		t.Fatal(d.states(1), d.states(2))
	}
	at := h.w.Start
	tick := func(after time.Duration) *ShowDetails {
		h.Now = func() time.Time { return at.Add(after) }
		h.w.Set(func(w *fake.World) { w.Asked = nil })
		return h.hunt(d.ID, anySeason, 0, "")
	}
	for _, x := range []time.Duration{0, time.Hour, 2*time.Hour + 20*time.Minute} { // still on air at the last one
		if d = tick(x); len(h.w.Asked) > 0 || d.states(2) != "suu" && d.states(2) != "smu" {
			t.Error(x, "searched early", h.w.Asked, d.states(2))
		}
	}
	h.w.Set(func(w *fake.World) { w.Releases[0].Cached = false })
	if d = tick(2*time.Hour + 31*time.Minute); d.states(2) != "smu" || !strings.Contains(d.season(2).Note, "none are cached") {
		t.Errorf("%s %+v", d.states(2), d.season(2))
	}
	if tick(2*time.Hour + 45*time.Minute); len(h.w.Asked) > 0 {
		t.Error("searched again too soon")
	}
	h.w.Set(func(w *fake.World) { w.Releases[0].Cached = true })
	if d = tick(3*time.Hour + 5*time.Minute); d.states(2) != "sru" || len(h.w.Asked) != 1 {
		t.Error(d.states(2), h.w.Asked)
	}
	// "TBA" isn't put in a file name.
	if e := d.season(2).Episodes[1]; filepath.Base(e.link) != "Open Show (2020) - S02E02.mkv" {
		t.Error(e.link)
	}
	if err := h.SearchShow(t.Context(), "sam", d.ID, 2, 3, "", false); err == nil || !strings.Contains(err.Error(), "aired") {
		t.Error(err)
	}
}

func TestShowByHand(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01.720p.WEB-DL.H264-ALL", "b", true, episodeFiles(1, 1, 2, 3, 4)...),
		pack("Open.Show.S01E01.2160p.WEB-DL.H265-GREAT", "c", false))
	d := h.addShow("first")
	d = h.hunt(d.ID, 1, 0, "")
	if d.states(1) != "rrrr" {
		t.Fatal(d.states(1), d.season(1).Note)
	}
	// A better copy replaces the current one only when it's clearly better.
	h.w.Set(func(w *fake.World) { w.Releases[1].Cached = true })
	d = h.hunt(d.ID, 1, 1, "")
	if !strings.HasSuffix(h.link(d.ID, 1, 1), "GREAT.mkv") {
		t.Error(h.link(d.ID, 1, 1))
	}
	before := h.link(d.ID, 1, 1)
	if d = h.hunt(d.ID, 1, 1, ""); h.link(d.ID, 1, 1) != before || !strings.Contains(d.season(1).Episodes[0].Note, "clearly better") {
		t.Errorf("%+v", d.season(1).Episodes[0])
	}
	// Nor does a season release's small share per episode count against the file it gave.
	if d = h.hunt(d.ID, 1, 2, ""); !strings.Contains(d.season(1).Episodes[1].Note, "clearly better") {
		t.Errorf("%+v", d.season(1).Episodes[1])
	}
	// Picking a season release by hand replaces every episode it holds.
	d = h.hunt(d.ID, 1, 0, hash("b"))
	if d.season(1).Note != "Linked 4 episodes from that release." {
		t.Error(d.season(1).Note)
	}
	for n := 1; n <= 4; n++ {
		if !strings.Contains(h.link(d.ID, 1, n), "-ALL/") || !d.season(1).Episodes[n-1].Copy.Manual {
			t.Error(n, h.link(d.ID, 1, n))
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(d.season(1).Episodes[0].link), "*.mkv")); len(left) != 4 {
		t.Error(left)
	}
}

func TestDoubleEpisode(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01E01E02.1080p.WEB-DL.H264-TWO", "a", true), pack("Open.Show.S01E02.2160p.WEB-DL.H265-GREAT", "b", true), pack("Open.Show.S01.1080p.WEB-DL.H264-SOME", "c", true, "Open.Show.S01E01E02.mkv", "Open.Show.S01E03.mkv"))
	d := h.addShow("first")
	h.w.Set(func(w *fake.World) { w.Releases[1].Cached = false })
	d = h.hunt(d.ID, 1, 0, "")
	one, two := d.season(1).Episodes[0], d.season(1).Episodes[1]
	if d.states(1) != "rrrm" || one.link != two.link || !strings.Contains(one.link, "S01E01-E02") {
		t.Fatal(d.states(1), one.link, two.link)
	}
	// The shared link stays for as long as one of its episodes needs it.
	h.w.Set(func(w *fake.World) { w.Releases[1].Cached = true })
	d = h.hunt(d.ID, 1, 2, "")
	if two = d.season(1).Episodes[1]; !strings.HasSuffix(h.link(d.ID, 1, 2), "GREAT.mkv") || two.link == one.link {
		t.Error(two.link)
	}
	h.link(d.ID, 1, 1)
}

func TestShowTrouble(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	d := h.addShow("all")
	h.w.Set(func(w *fake.World) { w.Down["prowlarr"] = true })
	d = h.hunt(d.ID, anySeason, 0, "")
	if d.states(1) != "mmmm" || d.season(1).Episodes[0].misses != 0 || !strings.Contains(d.season(1).Note, "Prowlarr") || d.season(1).Working != -1 {
		t.Errorf("%+v", d.season(1))
	}
	for _, s := range d.Seasons {
		for _, e := range s.Episodes {
			if e.Status == "missing" && e.Next <= time.Now().Unix() {
				t.Error("an outage would be met again at once", s.Number, e.Number)
			}
		}
	}
	h.w.Set(func(w *fake.World) { w.Down["prowlarr"] = false })
	// Turning a season off and on again, and profiles that are in use.
	if err := h.Want(t.Context(), "sam", d.ID, 1, 0, false); err != nil {
		t.Fatal(err)
	}
	if d = h.see(d.ID); d.states(1) != "ssss" {
		t.Error(d.states(1))
	}
	h.Want(t.Context(), "sam", d.ID, 1, 0, true)
	if d = h.hunt(d.ID, anySeason, 0, ""); d.states(1) != "rrrr" {
		t.Error(d.states(1), d.season(1).Note)
	}
	if list, _ := h.Profiles(t.Context()); list[0].Shows != 1 || list[0].Movies != 0 {
		t.Errorf("%+v", list[0])
	}
	if h.DeleteProfile(t.Context(), "sam", "best4k", "") == nil {
		t.Error("deleted a profile a show uses")
	}
	if err := h.DeleteProfile(t.Context(), "sam", "best4k", "small"); err != nil || h.see(d.ID).Profile != "small" {
		t.Error(err)
	}
	// A block explains itself.
	if _, err := h.SaveProfile(t.Context(), "sam", "small", release.Profile{Name: "Small files", MaxGB: 40, Rules: []release.Rule{{Kind: "source", Value: "WEB-DL", Block: true}}}); err != nil {
		t.Fatal(err)
	}
	h.w.Set(func(w *fake.World) { w.Releases = append(w.Releases, pack("Open.Show.S02E01.1080p.WEB-DL", "b", true)) })
	if d = h.hunt(d.ID, 2, 0, ""); !strings.Contains(d.season(2).Note, "blocked") {
		t.Error(d.season(2).Note)
	}
}

func TestShowRenews(t *testing.T) {
	h := newHome(t)
	d := h.addShow("all")
	h.db.Exec("INSERT INTO episodes(show_id,season,number,title,overview,aired,air_at,runtime,wanted) VALUES(?,1,9,'Gone','','',0,0,1)", d.ID)
	h.db.Exec("UPDATE episodes SET title='Old', wanted=0 WHERE season=1 AND number=1")
	h.db.Exec("DELETE FROM episodes WHERE season=2 AND number=3")
	h.refreshShows(t.Context(), false)
	if d = h.see(d.ID); len(d.season(1).Episodes) != 5 {
		t.Error("renewed too early")
	}
	h.Now = func() time.Time { return time.Now().Add(13 * time.Hour) }
	if err := h.refreshShows(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	d = h.see(d.ID)
	if len(d.season(1).Episodes) != 4 || d.season(1).Episodes[0].Title != "Pilot" || d.season(1).Episodes[0].Wanted || len(d.season(2).Episodes) != 3 || !d.season(2).Episodes[2].Wanted {
		t.Errorf("%s %s", d.states(1), d.states(2))
	}
}

func TestShowsFolder(t *testing.T) {
	h := newHome(t)
	movies := filepath.Dir(h.w.LibraryRoot)
	save := func(shows string) error {
		_, err := h.SaveSettings(t.Context(), "sam", Settings{Folder: h.w.LibraryRoot, Shows: shows, Profile: "best4k", Available: "digital"})
		return err
	}
	for _, bad := range []string{h.w.LibraryRoot, filepath.Join(h.w.LibraryRoot, "shows"), movies, "shows", "/nowhere/at/all"} {
		if save(bad) == nil {
			t.Error("accepted", bad)
		}
	}
	// One right beside the movies is made, but no other.
	beside := filepath.Join(movies, "tv")
	if err := save(beside); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(beside); err != nil {
		t.Error(err)
	}
	// Movies work without one, and shows say what's missing.
	h.UsualShows = "/nowhere/shows"
	if err := save(""); err != nil {
		t.Error(err)
	}
	if a, _ := h.Missing(t.Context()); a != "" {
		t.Error(a)
	}
	if b, _ := h.MissingShows(t.Context()); !strings.Contains(b, "shows folder") {
		t.Error(b)
	}
}

// Daily shows are searched by date and by number, since releases use either, and anime by its running number.
func TestShowNumbering(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.2020.01.06.1080p.WEB.H264-DAY", "a", true),
		pack("[Fans] Open Show - 05 (1080p) [ABCD1234]", "b", true))
	h.w.Set(func(w *fake.World) {
		w.Releases = append(w.Releases, pack("Open.Show.S01E03.1080p.WEB.H264-NUM", "c", true), pack("Open.Show.S01E04.2020.01.13.1080p.WEB.H264-BOTH", "d", true))
	})
	d := h.addShow("all")
	kind := "daily"
	if _, err := h.ChangeShow(t.Context(), "sam", d.ID, ShowChange{Kind: &kind}); err != nil {
		t.Fatal(err)
	}
	if d = h.hunt(d.ID, 1, 0, ""); d.states(1) != "rrrm" || !slices.Contains(h.w.Asked, "Open Show 2020 01 06") {
		t.Error(d.states(1), h.w.Asked)
	}
	kind = "anime"
	h.ChangeShow(t.Context(), "sam", d.ID, ShowChange{Kind: &kind})
	if d = h.hunt(d.ID, 2, 0, ""); d.states(2) != "ruu" || !slices.Contains(h.w.Asked, "Open Show 05") {
		t.Error(d.states(2), h.w.Asked, d.season(2).Note)
	}
}

func TestSearchWholeShow(t *testing.T) {
	h := newHome(t)
	d := h.addShow("all")
	h.db.Exec("DELETE FROM jobs")
	h.db.Exec("UPDATE episodes SET next_at=?", h.Now().Add(24*time.Hour).Unix()) // not due by themselves
	h.w.Set(func(w *fake.World) {
		w.Releases = []fake.Release{pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...), pack("Open.Show.S02E01.1080p.WEB-DL.H264-NEW", "b", true)}
	})
	if err := h.SearchWholeShow(t.Context(), "sam", d.ID); err != nil {
		t.Fatal(err)
	}
	if d = h.see(d.ID); !d.Searching {
		t.Error("not shown as searching")
	}
	runs := 0
	for ; d.Searching && runs < 5; runs++ { // as the queue would
		var payload string
		if err := h.db.QueryRow("UPDATE jobs SET status='done' WHERE status='queued' AND type=? RETURNING payload", jobShowSearch).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		var q showRequest
		json.Unmarshal([]byte(payload), &q)
		if err := h.searchShow(t.Context(), q); err != nil || !q.Eager {
			t.Fatal(err, q)
		}
		d = h.see(d.ID)
	}
	if runs != 2 || d.states(1) != "rrrr" || d.states(2) != "ruu" {
		t.Error(runs, d.states(1), d.states(2))
	}
	var stop *Stop
	if err := h.SearchWholeShow(t.Context(), "sam", d.ID); !errors.As(err, &stop) {
		t.Error(err)
	}
	if err := h.SearchWholeShow(t.Context(), "sam", "nope"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
}

// An episode that came with its season points to the season's results, and can pick from them for itself.
func TestSeasonResultsForAnEpisode(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01.2160p.WEB-DL.H265-BEST", "a", true, episodeFiles(1, 1, 2, 3, 4)...),
		pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "b", true, episodeFiles(1, 1, 2, 3, 4)...),
		pack("Open.Show.S01E03.1080p.WEB-DL.H264-ONE", "c", true))
	d := h.addShow("first")
	d = h.hunt(d.ID, 1, 0, "")
	if own, err := h.ShowResults(t.Context(), d.ID, 1, 2); err != nil || len(own) != 0 {
		t.Error(own, err)
	}
	list, err := h.SeasonResultsFor(t.Context(), d.ID, 1, 2)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if err := h.SearchShow(t.Context(), "sam", d.ID, 1, 2, hash("b"), false); err != nil {
		t.Fatal(err)
	}
	d = h.hunt(d.ID, 1, 2, hash("b"))
	for _, e := range d.season(1).Episodes {
		want := hash("a")
		if e.Number == 2 {
			want = hash("b")
		}
		if e.Copy == nil || e.Copy.Hash != want {
			t.Errorf("episode %d: %+v %s", e.Number, e.Copy, e.Note)
		}
	}
	if err := h.SearchShow(t.Context(), "sam", d.ID, 1, 2, hash("f"), false); err == nil {
		t.Error("took an unknown release")
	}
}

// The overview tells what's being searched for from what's only missing.
func TestShowListCountsSearching(t *testing.T) {
	h := newHome(t)
	x := h.addShow("all")
	list := func() *ListedShow {
		t.Helper()
		l, err := h.Shows(t.Context())
		if err != nil || len(l) != 1 {
			t.Fatal(err)
		}
		return l[0]
	}
	if l := list(); l.Working || l.Searching != 0 || l.Missing < 5 {
		t.Fatalf("%+v", l)
	}
	for _, c := range []struct{ season, number, want int }{{1, 0, 4}, {1, 3, 1}, {2, 0, 1}} {
		h.seasonNote(t.Context(), x.ID, c.season, c.number, "Searching.")
		if l := list(); !l.Working || l.Searching != c.want {
			t.Errorf("%+v: %d searching of %d", c, l.Searching, l.Missing)
		}
		h.db.Exec("UPDATE seasons SET working=-1")
	}
}
