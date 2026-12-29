package library

import "testing"

func TestAddWithoutLooking(t *testing.T) {
	h := newHome(t, append(three(), pack("Open.Show.S01.1080p.WEB-DL.H264-SOME", "d", true, episodeFiles(1, 1, 2, 3, 4)...))...)
	m, err := h.AddOnly(t.Context(), "sam", bunny, "best4k")
	if err != nil || m.Status != "skipped" || h.lined(jobSearch) != 0 {
		t.Fatalf("%+v %v", m, err)
	}
	if err := h.due(t.Context()); err != nil || h.lined(jobSearch) != 0 {
		t.Error("it's looked for", err)
	}
	if err := h.search(t.Context(), request{ID: m.ID}); err != nil || h.details(m.ID).Status != "skipped" {
		t.Error(err, h.details(m.ID).Status)
	}
	if m, err = h.SetProfile(t.Context(), "sam", m.ID, "small"); err != nil {
		t.Log(err)
	}
	if h.lined(jobSearch) != 0 {
		t.Error("a new quality isn't a reason to look")
	}
	if m, err = h.WantMovie(t.Context(), "sam", h.details(m.ID).ID, true); err != nil || m.Status != "wanted" || h.lined(jobSearch) != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	if m, err = h.WantMovie(t.Context(), "sam", m.ID, false); err != nil || m.Status != "skipped" {
		t.Fatalf("%+v %v", m, err)
	}
	// A release picked by hand is linked, and from then on it's looked after like any other.
	f := h.lookup("movies", m.ID, "Big Buck Bunny")
	if len(f.Results) == 0 || h.details(m.ID).Status != "skipped" {
		t.Fatalf("%+v", f)
	}
	if d := h.look(m.ID, hash("c"), true); d.Status != "available" {
		t.Errorf("%+v", d.Movie)
	}

	x := h.addShow("none")
	if x.states(1) != "ssss" || x.Follow || h.lined(jobShowSearch) != 0 {
		t.Errorf("%s %v", x.states(1), x.Follow)
	}
}

func (h *home) lined(kind string) (n int) {
	h.db.QueryRow("SELECT COUNT(*) FROM jobs WHERE status='queued' AND type=?", kind).Scan(&n)
	return
}
