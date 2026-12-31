package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

// waited follows an interactive search until it has nothing left to do.
func (h *home) waited(kind, id string, f *Find, err error) *Find {
	h.t.Helper()
	for range 600 {
		if err != nil {
			h.t.Fatal(err)
		}
		if f.Working == "" {
			return f
		}
		time.Sleep(20 * time.Millisecond)
		f, err = h.SeeFind(kind, id, f.ID)
	}
	h.t.Fatal("it never ends: ", f.Progress)
	return nil
}

func (h *home) lookup(kind, id, words string) *Find {
	h.t.Helper()
	f, err := h.StartFind(h.t.Context(), kind, id, words)
	return h.waited(kind, id, f, err)
}

func (f *Find) row(t *testing.T, part string) FindResult {
	t.Helper()
	n := slices.IndexFunc(f.Results, func(r FindResult) bool { return strings.Contains(r.Title, part) })
	if n < 0 {
		t.Fatalf("no %s in %+v", part, f.Results)
	}
	return f.Results[n]
}

func TestInteractiveShow(t *testing.T) {
	h := newHome(t,
		// Its files are in another order, and only some of them say what they are.
		fake.Release{Title: "Open Show DVD Collection", Hash: hash("a"), Size: 4e9, Cached: true, Files: []string{"Disc/Part 1 - Finale.mkv", "Disc/Part 2 - Mystery.mkv", "Disc/Part 10 - Third.mkv", "Disc/info.nfo"}},
		fake.Release{Title: "Open.Show.S01.1080p.WEB-DL.H264-LATER", Hash: hash("b"), Size: 4e9},
		fake.Release{Title: "Open.Show.S01.1080p.WEB-DL.H264-HIDE", Hash: hash("c"), Size: 4e9, HideHash: true, Cached: true, Files: []string{"Open.Show.S01E02.mkv"}},
	)
	x := h.addShow("new")
	if _, err := h.StartFind(t.Context(), "shows", x.ID, " "); !errors.As(err, new(integrations.FieldErrors)) {
		t.Error(err)
	}
	f := h.lookup("shows", x.ID, "Open Show")
	if len(f.Results) != 3 || f.Error != "" {
		t.Fatalf("%+v", f)
	}
	r := f.row(t, "DVD")
	if r.State != "cached" || r.Reason == "" {
		t.Errorf("it's shown with what Cachearr has against it: %+v", r)
	}
	if later := f.row(t, "LATER"); later.State != "uncached" {
		t.Errorf("%+v", later)
	}
	o, err := h.OpenFind(t.Context(), "shows", x.ID, f.ID, r.Key, 0)
	f = h.waited("shows", x.ID, o, err)
	if f.Error != "" || f.Opened == nil || len(f.Opened.Files) != 3 {
		t.Fatalf("%+v", f)
	}
	if len(h.w.Added) != 0 {
		t.Error("TorBox tells the files without adding anything", h.w.Added)
	}
	names := []string{}
	for _, v := range f.Opened.Files {
		names = append(names, filepath.Base(v.Name))
	}
	if strings.Join(names, "|") != "Part 1 - Finale.mkv|Part 2 - Mystery.mkv|Part 10 - Third.mkv" {
		t.Error(names)
	}
	files := slices.Clone(f.Opened.Files)
	if len(files[1].Episodes) != 0 {
		t.Errorf("a doubtful file is left to the person: %+v", files)
	}
	use := func(f *Find, files []OpenFile) (*Find, error) {
		return h.UseFind(t.Context(), "sam", "shows", x.ID, f.ID, UseFind{Key: r.Key, Files: files})
	}
	files[0].Season, files[0].Episodes = 1, []int{4}
	files[1].Season, files[1].Episodes = 1, []int{4}
	files[2].Season, files[2].Episodes = 1, []int{3}
	if _, err := use(f, files); !errors.As(err, new(integrations.FieldErrors)) {
		t.Error("two files for one episode:", err)
	}
	if _, err := use(f, nil); !errors.As(err, new(integrations.FieldErrors)) {
		t.Error("nothing chosen:", err)
	}
	files[1].Episodes = []int{1}
	o, err = use(f, files)
	f = h.waited("shows", x.ID, o, err)
	if f.Error != "" || f.Done == nil || f.Done.Linked != 3 || len(f.Done.Failed) != 0 {
		t.Fatalf("%+v %+v", f, f.Done)
	}
	for number, part := range map[int]string{1: "Part 2", 3: "Part 10", 4: "Part 1 "} {
		if to := h.link(x.ID, 1, number); !strings.Contains(to, part) {
			t.Errorf("episode %d is %s", number, to)
		}
	}
	d := h.see(x.ID)
	if e := d.season(1).Episodes[0]; e.Copy == nil || !e.Copy.Manual || e.Copy.Points == nil || d.season(1).Note != "Linked 3 episodes from the release you matched." {
		t.Errorf("%+v %s", e.Copy, d.season(1).Note)
	}
	if f = h.lookup("shows", x.ID, "Open Show"); !f.row(t, "DVD").Current {
		t.Error("it's in use now")
	}
	// What was said is remembered, for backups of the same release and for repairs.
	show, _ := h.show(t.Context(), x.ID)
	all, _ := h.episodes(t.Context(), x.ID)
	_, list, _, err2 := h.openUp(t.Context(), h.finds[len(h.finds)-1], h.finds[len(h.finds)-1].list[f.row(t, "DVD").Key])
	if got := h.series(t.Context(), show, all).Files(list, "Open Show DVD Collection"); err2 != nil || len(got) != 3 {
		t.Error(got, err2)
	}
	// One that came without its details is looked up once it's chosen.
	o, err = h.OpenFind(t.Context(), "shows", x.ID, f.ID, f.row(t, "HIDE").Key, 0)
	if f = h.waited("shows", x.ID, o, err); f.Opened == nil || len(f.Opened.Files[0].Episodes) != 1 {
		t.Errorf("%+v", f)
	}
	o, err = h.OpenFind(t.Context(), "shows", x.ID, f.ID, f.row(t, "LATER").Key, 0)
	if f = h.waited("shows", x.ID, o, err); f.Opened != nil || !strings.Contains(f.Error, "isn't cached") {
		t.Errorf("%+v", f)
	}
	h.EndFind("shows", x.ID, f.ID)
	if _, err := h.SeeFind("shows", x.ID, f.ID); err == nil {
		t.Error("it should be forgotten")
	}
}

func TestInteractiveMovie(t *testing.T) {
	h := newHome(t,
		fake.Release{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-GOOD", Hash: hash("a"), Size: 3e9, Cached: true},
		fake.Release{Title: "Bunny Double Feature", Hash: hash("b"), Size: 4e9, Cached: true, Files: []string{"One.mkv", "Two.mkv"}},
	)
	m := h.add(bunny)
	h.look(m.ID, "", false)
	f := h.lookup("movies", m.ID, "whatever I like")
	if h.w.AskedMovies[len(h.w.AskedMovies)-1] != "whatever I like" || !f.row(t, "GOOD").Current {
		t.Errorf("%v %+v", h.w.AskedMovies, f)
	}
	r := f.row(t, "Double")
	o, err := h.OpenFind(t.Context(), "movies", m.ID, f.ID, r.Key, 0)
	f = h.waited("movies", m.ID, o, err)
	if f.Opened == nil || f.Opened.Files[0].Movie || f.Opened.Files[1].Movie {
		t.Fatalf("it isn't clear which: %+v", f)
	}
	h.watched(map[string]any{"path": h.details(m.ID).link})
	files := f.Opened.Files
	files[1].Movie = true
	o, err = h.UseFind(t.Context(), "sam", "movies", m.ID, f.ID, UseFind{Key: r.Key, Files: files, Anyway: true})
	f = h.waited("movies", m.ID, o, err)
	d := h.details(m.ID)
	if to, _ := os.Readlink(d.link); f.Error != "" || !strings.HasSuffix(to, "Two.mkv") || d.Copy.Hash != hash("b") || !d.Copy.Manual {
		t.Errorf("%+v %s %+v", f, to, d.Copy)
	}
	if d.Copy.Points == nil {
		t.Error("the page needs a list, also for a release that got no score")
	}
}

func TestInteractiveUsenet(t *testing.T) {
	h := newHome(t,
		fake.Release{Title: "Open.Show.S01E01.1080p.WEB-DL.H264-GONE", Hash: hash("a"), Size: 2e9, Usenet: true, Posted: "2009-05-01T10:00:00Z"},
		fake.Release{Title: "Open.Show.S01E01.1080p.WEB-DL.H264-HERE", Hash: hash("b"), Size: 2e9, Usenet: true, Own: true},
	)
	h.provider("last", "50")
	x := h.addShow("new")
	f := h.lookup("shows", x.ID, "Open Show S01E01")
	gone, here := f.row(t, "GONE"), f.row(t, "HERE")
	if gone.State != "own" || gone.Posted == 0 || here.State != "own" || h.w.NZBs != 0 {
		t.Errorf("looking costs nothing: %+v %+v %d", gone, here, h.w.NZBs)
	}
	for range 2 { // a person may try again, and that costs no second file
		o, err := h.OpenFind(t.Context(), "shows", x.ID, f.ID, gone.Key, 0)
		if f = h.waited("shows", x.ID, o, err); f.Opened != nil || f.Error != "Your Usenet provider no longer has all of this post." || h.w.NZBs != 1 {
			t.Errorf("%+v %d", f, h.w.NZBs)
		}
	}
	if gone.Tried != nil || gone.Checked || here.Tried != nil || here.Checked {
		t.Errorf("nothing was tried before: %+v %+v", gone, here)
	}
	known := func(r FindResult) bool {
		return r.State == "own" && !r.Checked && r.Tried != nil && strings.Contains(r.Tried.Why, "no longer has all") && r.Tried.At > 0 && r.Tried.Until > r.Tried.At
	}
	if r := f.row(t, "GONE"); !strings.Contains(r.Reason, "no longer has all") || !known(r) {
		t.Errorf("%+v %+v", r, r.Tried)
	}
	if again := h.lookup("shows", x.ID, "Open Show S01E01").row(t, "GONE"); !strings.Contains(again.Reason, "no longer has all") || !known(again) {
		t.Errorf("it's remembered: %+v %+v", again, again.Tried)
	}
	o, err := h.OpenFind(t.Context(), "shows", x.ID, f.ID, here.Key, 0)
	f = h.waited("shows", x.ID, o, err)
	if f.Opened == nil || !f.Opened.Added || !slices.Equal(f.Opened.Files[0].Episodes, []int{1}) {
		t.Fatalf("%+v", f)
	}
	if r := f.row(t, "HERE"); !r.Checked || r.Tried != nil {
		t.Errorf("it was just checked: %+v", r)
	}
	o, err = h.UseFind(t.Context(), "sam", "shows", x.ID, f.ID, UseFind{Key: here.Key, Files: f.Opened.Files})
	if f = h.waited("shows", x.ID, o, err); f.Done == nil || f.Done.Linked != 1 || len(h.w.Posts) != 2 && len(h.w.Posts) != 3 {
		t.Errorf("%+v %v", f, h.w.Posts)
	}
}

func TestInteractiveTriesRealDebrid(t *testing.T) {
	h := newHome(t,
		fake.Release{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-NO", Hash: hash("a"), Size: 3e9},
		fake.Release{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-YES", Hash: hash("b"), Size: 3e9, RD: true},
	)
	h.realDebrid(true)
	m := h.add(bunny)
	f := h.lookup("movies", m.ID, "Big Buck Bunny")
	if r := f.row(t, "YES"); r.State != "untried" || !strings.Contains(r.Untried, "Real-Debrid") || len(h.w.Tried) != 0 {
		t.Fatalf("%+v", r)
	}
	o, err := h.OpenFind(t.Context(), "movies", m.ID, f.ID, f.row(t, "NO").Key, 0)
	if f = h.waited("movies", m.ID, o, err); !strings.Contains(f.Error, "isn't cached") || f.row(t, "NO").State != "uncached" {
		t.Errorf("%+v", f)
	}
	o, err = h.OpenFind(t.Context(), "movies", m.ID, f.ID, f.row(t, "YES").Key, 0)
	if f = h.waited("movies", m.ID, o, err); f.Opened == nil || !f.Opened.Files[0].Movie || f.row(t, "YES").State != "cached" {
		t.Errorf("%+v", f)
	}
}

// timed follows the reading of running times.
func (h *home) timed(kind, id string, f *Find, err error) *Opened {
	h.t.Helper()
	f = h.waited(kind, id, f, err)
	for range 600 {
		if f.Error != "" || f.Opened == nil {
			h.t.Fatalf("%+v", f)
		}
		if f.Opened.Times != "reading" {
			return f.Opened
		}
		time.Sleep(10 * time.Millisecond)
		if f, err = h.SeeFind(kind, id, f.ID); err != nil {
			h.t.Fatal(err)
		}
	}
	h.t.Fatal("it never stops reading")
	return nil
}

func TestRunningTimes(t *testing.T) {
	many := []string{}
	for n := range 40 {
		many = append(many, fmt.Sprintf("Extra %02d.mkv", n+1))
	}
	h := newHome(t,
		fake.Release{Title: "Open.Show.S01.1080p.WEB-DL.H264-PACK", Hash: hash("a"), Size: 4e9, Cached: true, Files: append([]string{"Open.Show.S01E01.mkv", "Open.Show.S01E02.mkv"}, many...)},
		fake.Release{Title: "Open.Show.S01E01.1080p.WEB-DL.H264-NEWS", Hash: hash("b"), Size: 2e9, Usenet: true, Own: true},
	)
	h.provider("last", "50")
	x := h.addShow("new")
	h.says(func(path string) (float64, string) {
		if strings.Contains(path, "S01E02") {
			return 0, "eng" // can't be read
		}
		return 42.6, "eng"
	})
	f := h.lookup("shows", x.ID, "Open Show")
	pack, news := f.row(t, "PACK"), f.row(t, "NEWS")
	o, err := h.OpenFind(t.Context(), "shows", x.ID, f.ID, pack.Key, 1)
	got := h.timed("shows", x.ID, o, err)
	if got.Times != "ask" || got.Files[0].Seconds != 0 || len(h.w.Added) != 0 || got.Minutes["1/1"] == 0 {
		t.Fatalf("nothing is added before it's asked for: %+v %v", got, h.w.Added)
	}
	count := func(o *Opened) (read, bad int) {
		for _, v := range o.Files {
			if v.Seconds > 0 {
				read++
			}
			if v.Unread {
				bad++
			}
		}
		return
	}
	o, err = h.TimeFind(t.Context(), "shows", x.ID, f.ID, pack.Key, 1)
	got = h.timed("shows", x.ID, o, err)
	if read, bad := count(got); read != 1 || bad != 1 || got.Times != "ready" || !got.Added || len(h.w.Added) != 1 {
		t.Errorf("the season comes first: %d %d %+v", read, bad, got)
	}
	o, err = h.TimeFind(t.Context(), "shows", x.ID, f.ID, pack.Key, 1)
	got = h.timed("shows", x.ID, o, err)
	if read, bad := count(got); read != 41 || bad != 1 || len(h.w.Added) != 1 {
		t.Errorf("then the rest: %d %d", read, bad)
	}
	if n := slices.IndexFunc(got.Files, func(v OpenFile) bool { return strings.Contains(v.Name, "S01E01") }); got.Files[n].Seconds != 2556 {
		t.Errorf("%+v", got.Files[n])
	}
	// A post from Usenet had to be added to see it, so it's read at once.
	o, err = h.OpenFind(t.Context(), "shows", x.ID, f.ID, news.Key, 1)
	if got = h.timed("shows", x.ID, o, err); got.Files[0].Seconds != 2556 || got.Times != "ready" {
		t.Errorf("%+v", got)
	}
	if _, err := h.TimeFind(t.Context(), "shows", x.ID, f.ID, pack.Key, 1); err == nil {
		t.Error("another release is open")
	}
}
