package library

import (
	"os"
	"strings"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

// TheTVDB splits the finale, and so does a release whose names don't say more than numbers. In the library it's one
// episode in two parts, as on TMDB.
func TestAnotherSitesNumbers(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-FIVE", "a", true, episodeFiles(1, 1, 2, 3, 4, 5)...))
	h.w.TVDB = map[int][]string{1: {"Pilot", "Second / Part: Two", "Third", "Finale (1)", "Finale (2)"}}
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	if e := h.finale(d.ID); e.Copy == nil || e.Copy.Files > 1 || h.w.AskedTVDB != 0 {
		t.Fatalf("without a key: %+v", e.Copy)
	}
	in := integrations.Input{Type: "tvdb", Values: adapter.Values{"api_key": "good"}}
	if _, err := h.conn.Save(t.Context(), "sam", "", in); err != nil {
		t.Fatal(err)
	}
	d = h.hunt(d.ID, 1, 0, hash("a"))
	e := h.finale(d.ID)
	if e.Copy.Files != 2 || !strings.Contains(e.link, "S01E04 - Finale - pt1") {
		t.Fatalf("%q %+v", e.link, e.Copy)
	}
	for part, file := range map[string]string{"pt1": "E04", "pt2": "E05"} {
		if to, _ := os.Readlink(strings.Replace(e.link, "pt1", part, 1)); !strings.Contains(to, "S01"+file) {
			t.Error(part, to)
		}
	}
	if d := h.see(d.ID); len(d.season(1).Episodes) != 4 || d.season(1).Episodes[3].Title != "Finale" {
		t.Error("TMDB's list changed")
	}
	// It's kept, so not asked for again with each search, and TheTVDB being away does no harm.
	asked := h.w.AskedTVDB
	h.w.Set(func(w *fake.World) { w.Down["tvdb"] = true })
	h.hunt(d.ID, 1, 0, hash("a"))
	if h.w.AskedTVDB != asked || h.finale(d.ID).Copy.Files != 2 {
		t.Error(asked, h.w.AskedTVDB)
	}
	h.db.Exec("DELETE FROM other_orders")
	h.hunt(d.ID, 1, 0, hash("a"))
	if s := h.see(d.ID).states(1); s != "rrrr" {
		t.Error(s)
	}
	if err := h.RemoveShow(t.Context(), "sam", d.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if h.db.QueryRow("SELECT count(*) FROM other_orders").Scan(&n); n != 0 {
		t.Error("kept after the show was removed")
	}
}

func TestReadings(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-FOUR", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	h.w.TVDB = map[int][]string{1: {"Pilot", "Third", "Second / Part: Two", "Finale"}}
	if _, err := h.conn.Save(t.Context(), "sam", "", integrations.Input{Type: "tvdb", Values: adapter.Values{"api_key": "good"}}); err != nil {
		t.Fatal(err)
	}
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	eps := d.season(1).Episodes
	if d.states(1) != "rrrr" || eps[0].Copy.Doubt != "" || eps[1].Copy.Doubt == "" {
		t.Fatalf("%s %+v %+v", d.states(1), eps[0].Copy, eps[1].Copy)
	}
	list := eps[1].Copy.Readings
	if len(list) != 2 || list[0].From[0] != "TMDB" || list[0].Number != 2 || list[1].From[0] != "TheTVDB" || list[1].Title != "Third" || !strings.Contains(eps[1].Copy.File, "S01E02") {
		t.Errorf("%q %+v", eps[1].Copy.File, list)
	}
}
