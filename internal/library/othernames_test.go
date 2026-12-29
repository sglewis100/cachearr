package library

import (
	"slices"
	"testing"

	"cachearr/internal/fake"
)

// Sites may only know an episode by the show's short name.
func TestOtherNames(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01E01.1080p.WEB-DL.H264-ONE", "a", true),
		pack("Open.Show.S01E04.1080p.WEB-DL.H264-FOUR", "b", false),
		pack("Open.S01E02.1080p.WEB-DL.H264-TWO", "c", true),
		pack("Open.S01E02.720p.WEB-DL.H264-PICK", "d", true))
	h.w.Set(func(w *fake.World) { w.Aliases = []string{"Open", "Ouvert"} })
	d := h.addShow("first")
	d = h.hunt(d.ID, 1, 1, "")
	if d.states(1) != "rmmm" || slices.Contains(h.w.Asked, "Open S01E01") {
		t.Fatal(d.states(1), h.w.Asked)
	}
	d = h.hunt(d.ID, 1, 2, "")
	if d.states(1) != "rrmm" || slices.Contains(h.w.Asked, "Ouvert S01E02") {
		t.Fatal(d.states(1), h.w.Asked)
	}
	// Its list has nothing about other episodes.
	list, err := h.ShowResults(t.Context(), d.ID, 1, 2)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, r := range list {
		if r.Covers != "Season 1, episode 2" {
			t.Errorf("%+v", r)
		}
	}
	// One found that way can be picked, which searches again.
	if err := h.SearchShow(t.Context(), "sam", d.ID, 1, 2, hash("d"), false); err != nil {
		t.Fatal(err)
	}
	if e := h.hunt(d.ID, 1, 2, hash("d")).season(1).Episodes[1]; e.Copy == nil || e.Copy.Hash != hash("d") {
		t.Errorf("%+v %s", e.Copy, e.Note)
	}
	if list, _ := h.ShowResults(t.Context(), d.ID, 1, 3); len(list) != 0 {
		t.Errorf("%+v", list)
	}
}

// A movie's other names are only searched for when its title finds nothing suitable that's ready.
func TestOtherMovieNames(t *testing.T) {
	for _, cached := range []bool{true, false} {
		h := newHome(t, fake.Release{Title: "Big.Buck.Bunny.2008.1080p.BluRay.x264-GOOD", Hash: hash("a"), Size: 5e8, Cached: cached})
		h.w.Set(func(w *fake.World) { w.Aliases = []string{"Le Gros Lapin", "Big Bunny"} })
		m := h.add(10378)
		h.w.Set(func(w *fake.World) { w.AskedMovies = nil })
		h.look(m.ID, "", true)
		want := []string{"Big Buck Bunny 2008"}
		if !cached {
			want = append(want, "Big Bunny 2008")
		}
		if !slices.Equal(h.w.AskedMovies, want) {
			t.Error(cached, h.w.AskedMovies)
		}
	}
}
