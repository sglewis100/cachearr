package library

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/fake"
	"cachearr/internal/naming"
	"cachearr/internal/preview"
)

// halves is a season whose finale runs twice as long as the rest, and comes in two files.
func halves(group, h string) fake.Release {
	return pack("Open.Show.S01.1080p.BluRay.x264-"+group, h, true, "Open.Show.S01E01.Pilot.mkv", "Open.Show.S01E02.mkv", "Open.Show.S01E03.Third.mkv", "Open.Show.S01E04.Finale.Part.1.mkv", "Open.Show.S01E05.Finale.Part.2.mkv")
}

func (h *home) finale(id string) *Episode { return h.see(id).season(1).Episodes[3] }

// says makes files report how long they run and what languages they have.
func (h *home) says(f func(path string) (minutes float64, languages string)) {
	h.Probe = func(_ context.Context, path string) (*preview.Info, error) {
		m, l := f(path)
		x := &preview.Info{Seconds: m * 60}
		for _, t := range strings.Fields(l) {
			x.Audio = append(x.Audio, preview.Track{Language: t})
		}
		return x, nil
	}
}

func (h *home) both(id string) (one, two string) {
	h.t.Helper()
	e := h.finale(id)
	if e.link == "" || !strings.Contains(e.link, " - pt1") {
		h.t.Fatalf("%q isn't a first part", e.link)
	}
	two = strings.Replace(e.link, " - pt1", " - pt2", 1)
	a, _ := os.Readlink(e.link)
	b, _ := os.Readlink(two)
	if !strings.Contains(a, "Finale.Part.1") || !strings.Contains(b, "Finale.Part.2") {
		h.t.Fatalf("%q and %q", a, b)
	}
	return e.link, two
}

func TestEpisodeInTwoFiles(t *testing.T) {
	h := newHome(t, halves("HALF", "a"))
	h.w.Long = map[int]int{4: 60}
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	if d.states(1) != "rrrr" {
		t.Fatal(d.states(1), d.season(1).Note)
	}
	one, two := h.both(d.ID)
	if e := h.finale(d.ID); e.Copy.Files != 2 || e.Copy.Doubt != "" || e.Copy.Size < 4e5/5 {
		t.Errorf("%+v", e.Copy)
	}
	h.exists(details(one), true)
	h.exists(details(two), false)
	if c := h.checkFolder("shows", d.ID); c.Known != 4 || len(c.Found)+len(c.Gone) != 0 {
		t.Errorf("%+v", c)
	}
	// A link that's gone is put back.
	os.Remove(two)
	if c := h.checkFolder("shows", d.ID); len(c.Gone) != 1 || len(c.Found) != 0 {
		t.Errorf("%+v", c)
	}
	h.db.Exec("UPDATE episode_copies SET check_at=0")
	h.round()
	h.both(d.ID)
	// Renaming takes both along.
	p := naming.BuiltIn("shows")[0]
	p.ID, p.Name, p.File = "", "Mine", "{season}x{episode:00} {Episode Title}"
	mine, err := h.SaveNaming(t.Context(), "sam", p)
	if err != nil {
		t.Fatal(err)
	}
	h.UseNaming(t.Context(), "sam", "shows", mine.ID)
	if r := h.rename("shows"); r.Done != 1 || len(r.Failed) != 0 {
		t.Fatalf("%+v", r)
	}
	h.exists(one, false)
	h.exists(two, false)
	if one, two = h.both(d.ID); filepath.Base(one) != "1x04 Finale - pt1.mkv" {
		t.Error(one)
	}
	// A release with the whole episode in one file takes the place of both.
	h.offer(pack("Open.Show.S01E04.Finale.2160p.WEB-DL.H265-ONE", "c", true))
	h.hunt(d.ID, 1, 4, hash("c"))
	if e := h.finale(d.ID); strings.Contains(e.link, "pt1") || e.Copy.Files != 0 {
		t.Errorf("%s %+v", e.link, e.Copy)
	}
	h.exists(one, false)
	h.exists(two, false)
	h.hunt(d.ID, 1, 4, hash("a"))
	one, two = h.both(d.ID)
	// Removing the show removes both, and never what they lead to.
	if err := h.RemoveShow(t.Context(), "sam", d.ID); err != nil {
		t.Fatal(err)
	}
	h.exists(one, false)
	h.exists(two, false)
	h.exists(filepath.Join(h.folderOf(h.w.Releases[0].Title), "Open.Show.S01E05.Finale.Part.2.mkv"), true)
}

func TestOnePartBreaks(t *testing.T) {
	spare := halves("SPARE", "b")
	spare.Cached, spare.RD = false, true
	h := newHome(t, halves("HALF", "a"), spare)
	h.w.Long = map[int]int{4: 60}
	h.realDebrid(false)
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	h.fill()
	e := h.finale(d.ID)
	if e.Copy.Hash != hash("a") || len(e.Backups) != 1 || len(e.Backups[0].parts) != 2 {
		t.Fatalf("%+v %+v", e.Copy, e.Backups)
	}
	os.WriteFile(filepath.Join(h.folderOf("Open.Show.S01.1080p.BluRay.x264-HALF"), "Open.Show.S01E05.Finale.Part.2.mkv"), make([]byte, 1<<17), 0o644)
	h.db.Exec("UPDATE episode_copies SET check_at=0")
	h.twice()
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Repair: true}); err != nil {
		t.Fatal(err)
	}
	_, two := h.both(d.ID)
	if to, _ := os.Readlink(two); !strings.Contains(to, "SPARE") {
		t.Error(to)
	}
	if e = h.finale(d.ID); e.Copy.Hash != hash("b") || len(e.Copy.parts) != 2 {
		t.Errorf("%+v", e.Copy)
	}
}

// Before this version only the first part was linked. The regular checks notice, and add the rest.
func TestHalfIsCompleted(t *testing.T) {
	h := newHome(t, halves("HALF", "a"))
	h.w.Long = map[int]int{4: 60}
	h.says(func(p string) (float64, string) { return 30, "eng" })
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	one, two := h.both(d.ID)
	old := strings.Replace(one, " - pt1", "", 1)
	os.Rename(one, old)
	os.Remove(two)
	h.db.Exec("UPDATE episodes SET link=? WHERE show_id=? AND season=1 AND number=4", old, d.ID)
	h.db.Exec("UPDATE episode_copies SET parts='',seconds=0,check_at=0 WHERE number=4")
	h.round()
	h.both(d.ID)
	check := func(want string) {
		t.Helper()
		if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Episode: 4, Actor: "sam", Fix: "check"}); err != nil {
			t.Fatal(err)
		}
		if e := h.finale(d.ID); !strings.Contains(e.Note, want) {
			t.Errorf("%q", e.Note)
		}
	}
	check("nothing changed")
	// Asked by a person, it says what was added.
	os.Rename(one, old)
	os.Remove(two)
	h.db.Exec("UPDATE episodes SET link=? WHERE show_id=? AND season=1 AND number=4", old, d.ID)
	h.db.Exec("UPDATE episode_copies SET parts='' WHERE number=4")
	check("now has all 2 parts")
	h.both(d.ID)
	h.exists(old, false)
	if e := h.finale(d.ID); e.Copy.Files != 2 || e.Copy.Doubt != "" || e.Copy.Seconds != 3600 {
		t.Errorf("%+v", e.Copy)
	}
}

func TestDoubtsAndLanguages(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.2160p.WEB-DL.H265-DUB", "a", true, episodeFiles(1, 1, 2, 3, 4)...), pack("Open.Show.S01.720p.WEB-DL.H264-FINE", "b", true, episodeFiles(1, 1, 2, 3, 4)...))
	h.says(func(p string) (float64, string) {
		switch {
		case strings.Contains(p, "DUB"):
			return 30, "spa spa"
		case strings.Contains(p, "E03"):
			return 12, "eng"
		}
		return 29, "spa eng"
	})
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	eps := d.season(1).Episodes
	if d.states(1) != "rrrr" || eps[0].Copy.Hash != hash("b") {
		t.Fatalf("%s %+v", d.states(1), eps[0].Copy)
	}
	if eps[0].Copy.Doubt != "" || eps[0].Copy.Seconds != 29*60 || !strings.Contains(eps[2].Copy.Doubt, "runs 12 minutes") {
		t.Errorf("%+v %+v", eps[0].Copy, eps[2].Copy)
	}
	if err := h.Confirm(t.Context(), "sam", d.ID, 1, 3); err != nil {
		t.Fatal(err)
	}
	if c := h.see(d.ID).season(1).Episodes[2].Copy; c.Doubt != "" || c.sure != 2 {
		t.Errorf("%+v", c)
	}
	// A person's choice is never turned down for its language, or marked.
	d = h.hunt(d.ID, 1, 0, hash("a"))
	if c := d.season(1).Episodes[0].Copy; c.Hash != hash("a") || c.Doubt != "" {
		t.Errorf("%+v", c)
	}
}

func TestPartsByHand(t *testing.T) {
	h := newHome(t, pack("Open Show Finale DVD", "a", true, "Disc/one.mkv", "Disc/two.mkv"))
	x := h.addShow("new")
	f := h.lookup("shows", x.ID, "Open Show")
	key := f.row(t, "DVD").Key
	o, err := h.OpenFind(t.Context(), "shows", x.ID, f.ID, key, 0)
	f = h.waited("shows", x.ID, o, err)
	files := slices.Clone(f.Opened.Files)
	use := func(a, b int) (*Find, error) {
		files[0].Season, files[0].Episodes, files[0].Part = 1, []int{4}, a
		files[1].Season, files[1].Episodes, files[1].Part = 1, []int{4}, b
		return h.UseFind(t.Context(), "sam", "shows", x.ID, f.ID, UseFind{Key: key, Files: files})
	}
	for _, bad := range [][2]int{{0, 0}, {1, 1}, {1, 3}} {
		if _, err := use(bad[0], bad[1]); err == nil {
			t.Error("accepted", bad)
		}
	}
	o, err = use(2, 1)
	f = h.waited("shows", x.ID, o, err)
	if f.Error != "" || f.Done == nil || len(f.Done.Failed) != 0 {
		t.Fatalf("%+v %+v", f, f.Done)
	}
	e := h.finale(x.ID)
	if to, _ := os.Readlink(e.link); !strings.HasSuffix(to, "two.mkv") || e.Copy.Files != 2 || !strings.Contains(e.link, " - pt1") {
		t.Errorf("%s %s %+v", e.link, to, e.Copy)
	}
}

func TestPartsInAFolder(t *testing.T) {
	h := newHome(t, singlesOf()[:2]...)
	x := h.addShow("all")
	h.hunt(x.ID, 1, 0, "")
	show := h.see(x.ID)
	season := filepath.Dir(show.season(1).Episodes[0].link)
	video(t, season+"/Open Show - S01E04 - Finale - pt1.mkv")
	video(t, season+"/Open Show - S01E04 - Finale - pt2.mkv")
	video(t, season+"/Open Show - S01E03 - Third.mkv")
	c := h.checkFolder("shows", x.ID)
	if len(c.Found) != 3 || c.Found[1].Part != 1 || c.Found[2].Part != 2 || !strings.HasSuffix(c.Found[2].New, " - pt2.mkv") {
		for _, f := range c.Found {
			t.Errorf("%+v", f)
		}
		t.FailNow()
	}
	out, err := h.ApplyFolder(t.Context(), "sam", "shows", x.ID, ApplyFolder{Last: true, Add: []AddFile{
		{Path: c.Found[0].Path, Season: 1, Episodes: []int{3}, Rename: true},
		{Path: c.Found[1].Path, More: []string{c.Found[2].Path}, Season: 1, Episodes: []int{4}, Rename: true},
		{Path: "nothing.mkv", Season: 1, Episodes: []int{1}},
	}})
	if err != nil || out.Done != 2 || len(out.Bad) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	e := h.finale(x.ID)
	if h.see(x.ID).states(1) != "rrrr" || e.Copy.Files != 2 {
		t.Fatalf("%s %+v", h.see(x.ID).states(1), e.Copy)
	}
	h.exists(e.link, true)
	h.exists(partLink(e.link, 2, "x.mkv"), true)
	if c := h.checkFolder("shows", x.ID); c.Known != 4 || len(c.Found)+len(c.Gone) != 0 {
		t.Errorf("%+v", c)
	}
}

func TestWrongBackupsAreOffered(t *testing.T) {
	spare := pack("Open.Show.S01.720p.WEB-DL.H264-SPARE", "b", false, episodeFiles(1, 1, 2, 3, 4)...)
	spare.RD = true
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...), spare)
	h.realDebrid(false)
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	h.fill()
	d = h.see(d.ID)
	season := filepath.Dir(d.season(1).Episodes[0].link)
	video(t, season+"/Open.Show.S01E03.Finale.mkv") // it was episode 3 there, but it's called the finale
	out, err := h.ApplyFolder(t.Context(), "sam", "shows", d.ID, ApplyFolder{Last: true, Add: []AddFile{{Path: "Season 01/Open.Show.S01E03.Finale.mkv", Season: 1, Episodes: []int{4}, Replace: true}}})
	if err != nil || out.Done != 1 || len(out.Wrong) == 0 {
		t.Fatalf("%+v %v", out, err)
	}
	ask := func(n int) { // it asks until someone answers
		t.Helper()
		if x := h.see(d.ID).Suspects; len(x) != n || n > 0 && (x[0].Number != 4 || x[0].Season != 1) {
			t.Fatalf("%+v", x)
		}
	}
	ask(len(out.Wrong))
	if err := h.KeepBackups(t.Context(), d.ID, out.Wrong); err != nil {
		t.Fatal(err)
	}
	ask(0)
	h.db.Exec("UPDATE backups SET suspect=1 WHERE number=4")
	if n, err := h.ForgetBackups(t.Context(), "sam", d.ID, out.Wrong); err != nil || n != len(out.Wrong) {
		t.Fatal(n, err)
	}
	ask(0)
	if e := h.finale(d.ID); len(e.Backups) != 0 {
		t.Errorf("%+v", e.Backups)
	}
	if e := h.see(d.ID).season(1).Episodes[0]; len(e.Backups) != 1 {
		t.Error("others keep theirs")
	}
}
