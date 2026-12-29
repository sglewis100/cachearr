package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cachearr/internal/fake"
)

func TestKeepsLatestEpisodes(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...),
		pack("Open.Show.S02E01.1080p.WEB-DL.H264-NEW", "b", false))
	d := h.addShow("all")
	if d = h.hunt(d.ID, 1, 0, ""); d.states(1) != "rrrr" {
		t.Fatal(d.states(1))
	}
	first := d.season(1).Episodes[0].link
	keep := func(n int) error {
		_, err := h.ChangeShow(t.Context(), "sam", d.ID, ShowChange{Keep: &n})
		return err
	}
	if keep(-1) == nil || keep(1001) == nil {
		t.Error("accepted a silly number")
	}
	if err := keep(2); err != nil {
		t.Fatal(err)
	}
	// Season 2's first episode has no file yet, so the two latest that do have one stay.
	if d = h.hunt(d.ID, anySeason, 0, ""); d.states(1) != "oorr" || d.states(2) != "muu" {
		t.Error(d.states(1), d.states(2))
	}
	for _, f := range []string{first, details(first)} {
		if _, err := os.Lstat(f); !os.IsNotExist(err) {
			t.Error("still there:", f)
		}
	}
	h.link(d.ID, 1, 3)
	if err := h.SearchShow(t.Context(), "sam", d.ID, 1, 1, "", false); err == nil || !strings.Contains(err.Error(), "older") {
		t.Error(err)
	}
	// Once the new one is in, the oldest makes room.
	h.w.Set(func(w *fake.World) { w.Releases[1].Cached = true })
	h.db.Exec("UPDATE episodes SET next_at=0")
	if d = h.hunt(d.ID, anySeason, 0, ""); d.states(1) != "ooor" || d.states(2) != "ruu" {
		t.Error(d.states(1), d.states(2))
	}
	// The old ones aren't looked for, or counted as missing.
	h.w.Set(func(w *fake.World) { w.Asked = nil })
	if d = h.hunt(d.ID, anySeason, 0, ""); d.states(1) != "ooor" || len(h.w.Asked) > 0 {
		t.Error(d.states(1), h.w.Asked)
	}
	if list, _ := h.Shows(t.Context()); list[0].Missing != 0 || list[0].Ready != 2 || list[0].Keep != 2 {
		t.Errorf("%+v", list[0])
	}
	if err := keep(0); err != nil {
		t.Fatal(err)
	}
	if d = h.hunt(d.ID, anySeason, 0, ""); d.states(1) != "rrrr" || d.states(2) != "ruu" {
		t.Error(d.states(1), d.states(2))
	}
}

func TestKeepsSharedFilesAndSpecials(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01.1080p.WEB-DL.H264-SOME", "a", true, "Open.Show.S01E01.mkv", "Open.Show.S01E02E03.mkv", "Open.Show.S01E04.mkv"),
		pack("Open.Show.S00E01.Making.Of.1080p.WEB-DL.H264-EXTRA", "b", true))
	x, err := h.AddShow(t.Context(), "sam", NewShow{TMDB: openShow, Profile: "best4k", Get: "first", Keep: 2})
	if err != nil {
		t.Fatal(err)
	}
	h.Want(t.Context(), "sam", x.ID, 0, 0, true)
	h.hunt(x.ID, 0, 0, "")
	// Only what will be kept is fetched in the first place.
	d := h.hunt(x.ID, 1, 0, "")
	if d.states(1) != "oorr" || d.states(0) != "r" {
		t.Fatal(d.states(1), d.states(0))
	}
	three := d.season(1).Episodes[2].link
	h.db.Exec("UPDATE episodes SET link=? WHERE season=1 AND number=2", three) // as if it had been linked with its other half
	if d = h.hunt(x.ID, anySeason, 0, ""); d.states(1) != "oorr" || d.states(0) != "r" {
		t.Error(d.states(1), d.states(0))
	}
	if _, err := os.Stat(three); err != nil {
		t.Error("removed a file another episode uses", err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(three), "*.mkv")); len(left) != 2 {
		t.Error(left)
	}
}

func TestKeepsChosenOldEpisode(t *testing.T) {
	h := newHome(t,
		pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...),
		pack("Open.Show.S01E01.1080p.WEB-DL.H264-ONE", "b", true),
		pack("Open.Show.S02E01.1080p.WEB-DL.H264-NEW", "c", true))
	x, err := h.AddShow(t.Context(), "sam", NewShow{TMDB: openShow, Profile: "best4k", Get: "all", Keep: 2})
	if err != nil {
		t.Fatal(err)
	}
	settle := func(want string) *ShowDetails {
		t.Helper()
		d := h.hunt(x.ID, anySeason, 0, "")
		if got := d.states(1) + " " + d.states(2); got != want {
			t.Errorf("%s, want %s", got, want)
		}
		return d
	}
	choose := func(number int, on bool) {
		t.Helper()
		if err := h.Want(t.Context(), "sam", x.ID, 1, number, on); err != nil {
			t.Fatal(err)
		}
	}
	h.hunt(x.ID, 2, 0, "")
	h.hunt(x.ID, 1, 0, "")
	if d := settle("ooor ruu"); !d.season(1).Episodes[0].Aside || d.season(1).Episodes[3].Aside {
		t.Error("the wrong ones are marked as older")
	}
	// Chosen by hand, it comes on top of the two latest and stays.
	choose(1, true)
	h.hunt(x.ID, 1, 1, "")
	d := settle("roor ruu")
	if e := d.season(1).Episodes[0]; !e.Pinned || e.Aside || !e.Wanted {
		t.Errorf("%+v", e)
	}
	// Turning the season off and on leaves it alone, and an unwanted old one can be chosen too.
	choose(0, false)
	if d = settle("rssr ruu"); !d.season(1).Episodes[0].Wanted || !d.season(1).Episodes[1].Aside {
		t.Error("the season's choice changed the kept episode, or an old one isn't marked")
	}
	choose(2, true)
	h.hunt(x.ID, 1, 2, "")
	settle("rrsr ruu")
	choose(0, true)
	// Let go, they follow the rule again.
	choose(1, false)
	settle("oror ruu")
	choose(2, false)
	d = settle("ooor ruu")
	if d.season(1).Episodes[0].Pinned {
		t.Error("still kept")
	}
	// One the show would keep anyway just stops being wanted.
	choose(1, true)
	h.hunt(x.ID, 1, 1, "")
	all := 9
	if _, err := h.ChangeShow(t.Context(), "sam", x.ID, ShowChange{Keep: &all}); err != nil {
		t.Fatal(err)
	}
	choose(1, false)
	if e := settle("rrrr ruu").season(1).Episodes[0]; e.Wanted || e.Pinned {
		t.Errorf("%+v", e)
	}
	list, err := h.ShowHistory(t.Context(), x.ID, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, e := range list {
		if strings.HasSuffix(e.Action, "kept") {
			kept = append(kept, e.Action)
		}
	}
	if strings.Join(kept, " ") != "show.unkept show.kept" {
		t.Error(kept)
	}
}

// Times before 1970 are negative, which must not be read as having no air date.
func TestKeepsLatestOfAVeryOldShow(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01E03.1080p.WEB-DL.H264-GOOD", "a", true))
	d := h.addShow("all")
	if _, err := h.db.Exec("UPDATE episodes SET air_at=-40003200+number, next_at=0 WHERE season=1"); err != nil {
		t.Fatal(err)
	}
	if list, _ := h.Shows(t.Context()); list[0].Missing != 5 {
		t.Error("aired episodes aren't counted", list[0].Missing)
	}
	n := 2
	if _, err := h.ChangeShow(t.Context(), "sam", d.ID, ShowChange{Keep: &n}); err != nil {
		t.Fatal(err)
	}
	if d = h.see(d.ID); d.states(1) != "ooom" || d.states(2) != "muu" {
		t.Error(d.states(1), d.states(2))
	}
	if list, _ := h.Shows(t.Context()); list[0].Missing != 2 {
		t.Error("counts episodes that aren't kept", list[0].Missing)
	}
}
