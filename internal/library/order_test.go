package library

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
)

// namedOnes are releases that number the season their own way, and say which episode each one is.
func namedOnes(titles ...string) (out []fake.Release) {
	for n, title := range titles {
		out = append(out, fake.Release{Title: fmt.Sprintf("Open.Show.S01E%02d.%s.720p.DSNP.WEB-DL.H264-NAMED", n+1, title), Hash: hash(fmt.Sprint(n + 1)), Size: 5e8})
	}
	return
}

func dsnpPack() fake.Release {
	var names []string
	for n := range 4 {
		names = append(names, fmt.Sprintf("Open.Show.S01E%02d.1080p.DSNP.WEB-DL.H264-PACK.mkv", n+1))
	}
	return pack("Open.Show.S01.1080p.DSNP.WEB-DL.H264-PACK", "b", true, names...)
}

func (h *home) inOrder(id string, want ...int) {
	h.t.Helper()
	for n, at := range want {
		if got := h.link(id, 1, n+1); !strings.Contains(got, fmt.Sprintf("S01E%02d", at)) {
			h.t.Errorf("episode %d is %s, not %d", n+1, got, at)
		}
	}
}

func TestSearchLearnsTheOrder(t *testing.T) {
	h := newHome(t, append(namedOnes("Finale", "Pilot", "Third"), dsnpPack())...)
	d := h.addShow("first")
	h.lookup("shows", d.ID, "Open Show") // what it shows is remembered
	d = h.hunt(d.ID, 1, 0, "")
	if d.states(1) != "rmrr" { // nothing names episode 2, whose number means another one there
		t.Fatal(d.states(1), d.season(1).Note)
	}
	for number, at := range map[int]int{1: 2, 3: 3, 4: 1} {
		if got := h.link(d.ID, 1, number); !strings.Contains(got, fmt.Sprintf("S01E%02d", at)) {
			t.Error(number, got)
		}
	}
	if d.season(1).Order != nil {
		t.Errorf("%+v", d.season(1).Order)
	}
}

func TestFixOrder(t *testing.T) {
	h := newHome(t, dsnpPack())
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	if d.states(1) != "rrrr" || d.season(1).Order != nil {
		t.Fatal(d.states(1), d.season(1).Order)
	}
	h.inOrder(d.ID, 1, 2, 3, 4)
	// A person's search turns up releases that name the episodes.
	h.w.Releases = append(h.w.Releases, namedOnes("Finale", "Pilot", "Third", "Second Part Two")...)
	h.lookup("shows", d.ID, "Open Show")
	if o := h.see(d.ID).season(1).Order; o == nil || len(o.Wrong) != 3 || len(o.Doubt) != 0 || o.Wrong[0] != (Mixup{1, "Season 1, episode 4, Finale"}) {
		t.Fatalf("%+v", o)
	}
	before := map[int]string{}
	for _, e := range h.see(d.ID).season(1).Episodes {
		before[e.Number] = e.link
	}
	added := len(h.w.Added)
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Actor: "sam", Order: true}); err != nil {
		t.Fatal(err)
	}
	h.inOrder(d.ID, 2, 4, 3, 1)
	d = h.see(d.ID)
	if x := d.season(1); x.Order != nil || x.Working != -1 || x.Note != "Put 3 episodes in the right place." {
		t.Errorf("%+v", x)
	}
	for _, e := range d.season(1).Episodes {
		if e.link != before[e.Number] || e.Copy.Manual {
			t.Errorf("%d: %s was %s", e.Number, e.link, before[e.Number])
		}
	}
	if len(h.w.Added) != added {
		t.Error("nothing should be added for this", h.w.Added)
	}
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Actor: "sam", Order: true}); err != nil {
		t.Fatal(err)
	}
	if note := h.see(d.ID).season(1).Note; !strings.Contains(note, "already in the right order") {
		t.Error(note)
	}
	// Matching by hand starts from the same order, with the plain numbers at hand.
	f := h.lookup("shows", d.ID, "Open Show")
	o, err := h.OpenFind(t.Context(), "shows", d.ID, f.ID, f.row(t, "PACK").Key, 0)
	f = h.waited("shows", d.ID, o, err)
	if f.Opened == nil || f.Opened.Files[0].Episodes[0] != 4 || len(f.Opened.Plain) != 4 || f.Opened.Plain[0].Episodes[0] != 1 {
		t.Errorf("%+v", f.Opened)
	}
}

func TestTryNextServiceAfterRefusal(t *testing.T) {
	h := newHome(t,
		fake.Release{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-AD", Hash: hash("a"), Size: 3e9, RDError: "infringing_file", AD: true},
		fake.Release{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-NONE", Hash: hash("b"), Size: 3e9, RDError: "infringing_file"},
	)
	h.realDebrid(false)
	list, err := h.conn.Ready(t.Context(), adapter.Mount)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		id string
		integrations.Input
	}{{list[0].ID, integrations.Input{Values: adapter.Values{"alldebrid": "ad"}}}, {"", integrations.Input{Type: "alldebrid", Values: adapter.Values{"api_key": "good"}}}} {
		if _, err := h.conn.Save(t.Context(), "sam", x.id, x.Input); err != nil {
			t.Fatal(err)
		}
	}
	m := h.add(bunny)
	f := h.lookup("movies", m.ID, "Big Buck Bunny")
	o, err := h.OpenFind(t.Context(), "movies", m.ID, f.ID, f.row(t, "NONE").Key, 0)
	f = h.waited("movies", m.ID, o, err)
	if f.Error != "It isn't cached on TorBox or AllDebrid. Real-Debrid doesn't allow this release." || f.row(t, "NONE").State != "uncached" || f.row(t, "NONE").Reason != f.Error {
		t.Errorf("%s %+v", f.Error, f.row(t, "NONE"))
	}
	if d := h.look(m.ID, "", false); d.Copy == nil || d.Copy.Service != "AllDebrid" {
		t.Errorf("%+v %s", d.Copy, d.Note)
	}
}

// Files that came one by one and say which episode they are, linked by number before that was looked at.
func TestFixOrderOfSingleReleases(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01E01.1080p.WEB-DL.H264-ONE", "a", true, "Open.Show.S01E01.Third.mkv"),
		pack("Open.Show.S01E03.1080p.WEB-DL.H264-TWO", "b", true, "Open.Show.S01E03.Pilot.mkv"),
		pack("Open.Show.S01E04.1080p.WEB-DL.H264-THREE", "c", true, "Open.Show.S01E04.Second.Part.Two.mkv"))
	d := h.addShow("first")
	x, _ := h.show(t.Context(), d.ID)
	// As an older version did it.
	all, _ := h.episodes(t.Context(), d.ID)
	h1 := &hunt{Service: h.Service, x: x, season: all[slices.IndexFunc(all, func(x *Season) bool { return x.Number == 1 })], left: map[release.Ref]*Episode{}, series: h.series(t.Context(), x, all)}
	var err error
	if h1.t, err = h.toolsFor(t.Context(), h.MissingShows); err != nil {
		t.Fatal(err)
	}
	for n, r := range map[int]fake.Release{1: h.w.Releases[0], 3: h.w.Releases[1], 4: h.w.Releases[2]} {
		c := &candidate{r: adapter.Release{Title: r.Title, Hash: r.Hash}, service: &h1.t.debrids[0]}
		dir, _, added, err := h.obtain(t.Context(), h1.t, c)
		if err != nil {
			t.Fatal(err)
		}
		if err := h1.place(t.Context(), c, dir, r.Files, map[string][]*Episode{r.Files[0]: {h1.season.Episodes[n-1]}}, map[string]held{r.Files[0]: {size: 5}}, added, "show.linked"); err != nil {
			t.Fatal(err)
		}
	}
	if o := h.see(d.ID).season(1).Order; o == nil || len(o.Wrong) != 3 {
		t.Fatalf("%+v", o)
	}
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Actor: "sam", Order: true}); err != nil {
		t.Fatal(err)
	}
	d = h.see(d.ID)
	if d.states(1) != "rrrm" || d.season(1).Note != "Put 3 episodes in the right place. 1 had another episode's file, so Cachearr is looking for the right one." || d.season(1).Order != nil {
		t.Error(d.states(1), d.season(1).Note, d.season(1).Order)
	}
	for n, want := range map[int]string{1: "Pilot", 2: "Second", 3: "Third"} {
		if got := h.link(d.ID, 1, n); !strings.HasSuffix(got, want+".mkv") && !strings.Contains(got, "."+want+".") {
			t.Error(n, got)
		}
	}
}
