package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/fake"
)

func (h *home) checkFolder(kind, id string) *FolderCheck {
	h.t.Helper()
	c, err := h.CheckFolder(h.t.Context(), kind, id, "")
	if err != nil {
		h.t.Fatal(err)
	}
	return c
}

func video(t *testing.T, path string) {
	t.Helper()
	b := make([]byte, 200<<10)
	copy(b, []byte{0x1a, 0x45, 0xdf, 0xa3})
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckFolderOfAShow(t *testing.T) {
	h := newHome(t, append(singlesOf()[:2], pack("Open.Show.S01E03.2160p.WEB-DL.H265-C", "c", true))...)
	x := h.addShow("all")
	if c := h.checkFolder("shows", x.ID); c.Trouble == "" {
		t.Error("it has no folder yet")
	}
	h.hunt(x.ID, 1, 0, "")
	show := h.see(x.ID)
	at := func(n int) string { return h.see(x.ID).season(1).Episodes[n-1].link }
	if show.states(1) != "rrrm" {
		t.Fatal(show.states(1))
	}
	season := filepath.Dir(at(1))
	if c := h.checkFolder("shows", x.ID); c.Known != 3 || len(c.Found)+len(c.Gone) != 0 {
		t.Fatalf("%+v", c)
	}
	// Someone adds the fourth episode, a second copy of the first, something unclear and a sample, and
	// deletes the third.
	video(t, season+"/Open.Show.S01E04.720p.HDTV.x264-ME.mkv")
	os.WriteFile(season+"/Open.Show.S01E04.720p.HDTV.x264-ME.en.srt", nil, 0o644)
	video(t, season+"/Open.Show.S01E01.1080p.BluRay.REMUX-ME.mkv")
	video(t, season+"/holiday.mkv")
	twin, _ := os.Readlink(at(2))
	os.Symlink(twin, season+"/again.mkv")
	lost, _ := os.Readlink(at(3))
	os.Symlink(lost, season+"/back.S01E03.mkv")
	os.WriteFile(season+"/Open.Show.S01E02.fake.mkv", []byte("no"), 0o644)
	third := at(3)
	os.Remove(third)
	c := h.checkFolder("shows", x.ID)
	if c.Known != 2 || len(c.Found) != 6 || len(c.Gone) != 1 || !slices.Equal(c.Gone[0].Episodes, []int{3}) || c.Gone[0].Real {
		t.Fatalf("%+v %+v", c, c.Gone)
	}
	by := map[string]*FoundFile{}
	for _, f := range c.Found {
		by[filepath.Base(f.Path)] = f
	}
	four, one, odd, bad := by["Open.Show.S01E04.720p.HDTV.x264-ME.mkv"], by["Open.Show.S01E01.1080p.BluRay.REMUX-ME.mkv"], by["holiday.mkv"], by["Open.Show.S01E02.fake.mkv"]
	if four.State != "plays" || four.Has != nil || !strings.HasPrefix(four.New, "Season 01/Open Show (2020) - S01E04") || four.Quality != "720p HDTV" || four.Link {
		t.Errorf("%+v", four)
	}
	if one.Has == nil || one.Has.Score == 0 || len(odd.Episodes) != 0 || odd.New != "" || bad.State != "broken" {
		t.Errorf("%+v %+v %+v", one, odd, bad)
	}
	if f := by["again.mkv"]; f.Has == nil || !f.Has.Same || f.Episodes[0] != 2 || f.Service != "TorBox" {
		t.Errorf("%+v %+v", f, f.Has)
	}
	if f := by["back.S01E03.mkv"]; f.Has != nil || len(f.Episodes) != 1 {
		t.Errorf("%+v", f)
	}
	if len(h.see(x.ID).season(1).Episodes[3].link) != 0 {
		t.Error("looking changed something")
	}
	add := func(a AddFile) error { return h.AddFound(t.Context(), "sam", "shows", x.ID, a) }
	if err := add(AddFile{Path: four.Path, Season: 1, Episodes: []int{4}, Rename: true, Last: true}); err != nil {
		t.Fatal(err)
	}
	if e := h.see(x.ID).season(1).Episodes[3]; e.Status != "ready" || e.link != filepath.Join(show.folder, four.New) || !e.Copy.Manual || e.Copy.Service != ownStorage {
		t.Errorf("%+v %+v", e, e.Copy)
	}
	h.exists(strings.TrimSuffix(filepath.Join(show.folder, four.New), ".mkv")+".en.srt", true)
	if add(AddFile{Path: one.Path, Season: 1, Episodes: []int{1}}) == nil {
		t.Error("replaced a file without being told to")
	}
	if add(AddFile{Path: bad.Path, Season: 1, Episodes: []int{2}, Replace: true}) == nil || add(AddFile{Path: odd.Path, Season: 1}) == nil || add(AddFile{Path: "../../x.mkv", Season: 1, Episodes: []int{1}}) == nil {
		t.Error("added something it shouldn't")
	}
	old := at(1)
	if err := add(AddFile{Path: one.Path, Season: 1, Episodes: []int{1}, Rename: true, Replace: true}); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(old); err != nil || !st.Mode().IsRegular() || at(1) != old {
		t.Error("the real file should have the link's old name", err)
	}
	// It's put back, then taken out for good.
	settle := func(do string, n int) error {
		return h.SettleGone(t.Context(), "sam", "shows", x.ID, Gone{Season: 1, Episodes: []int{n}, Do: do})
	}
	if err := settle("restore", 3); err != nil {
		t.Fatal(err)
	}
	h.exists(third, true)
	if err := settle("stop", 3); err != nil {
		t.Fatal(err)
	}
	h.exists(third, false)
	h.round()
	h.exists(third, false)
	if e := h.see(x.ID).season(1).Episodes[2]; e.Wanted || e.Status != "skipped" {
		t.Errorf("%+v", e)
	}
	if settle("stop", 1) == nil {
		t.Error("deleted a real file")
	}
	h.exists(old, true)
	// An empty library folder says nothing about any file.
	root := filepath.Dir(show.folder)
	os.Rename(root, root+"-away")
	os.Mkdir(root, 0o755)
	if c := h.checkFolder("shows", x.ID); c.Trouble == "" || len(c.Gone) != 0 {
		t.Errorf("%+v", c)
	}
	if settle("search", 2) == nil {
		t.Error("cleared a record although the library isn't there")
	}
}

func TestCheckFolderOfAMovie(t *testing.T) {
	h := newHome(t, append(three(), fake.Release{Title: "Big.Buck.Bunny.2008.2160p.BluRay.REMUX.H265-MINE", Hash: hash("f"), Size: 9e9})...)
	d := h.look(h.add(bunny).ID, "", false)
	h.w.Set(func(w *fake.World) { w.Fill(w.Releases[4]); w.On = map[string]string{w.Releases[4].Title: "torbox"} })
	target := filepath.Join(h.folderOf("Big.Buck.Bunny.2008.2160p.BluRay.REMUX.H265-MINE"), "Big.Buck.Bunny.2008.2160p.BluRay.REMUX.H265-MINE.mkv")
	if err := os.Symlink(target, filepath.Join(d.folder, "mine.mkv")); err != nil {
		t.Fatal(err)
	}
	c := h.checkFolder("movies", d.ID)
	if len(c.Found) != 1 || !c.Found[0].Link || c.Found[0].State != "plays" || c.Found[0].Service != "TorBox" || c.Found[0].Has == nil || c.Found[0].Quality != "4K Remux" {
		t.Fatalf("%+v", c.Found[0])
	}
	if err := h.AddFound(t.Context(), "sam", "movies", d.ID, AddFile{Path: "mine.mkv", Rename: true, Replace: true, Last: true}); err != nil {
		t.Fatal(err)
	}
	now := h.details(d.ID)
	if now.link != d.link || now.Copy.Hash != hash("f") || now.Copy.Service != "TorBox" || !now.Copy.Manual {
		t.Errorf("%+v %+v", now.Movie, now.Copy)
	}
	if got, _ := os.Readlink(now.link); got != target {
		t.Error(got)
	}
	os.Remove(now.link)
	if c := h.checkFolder("movies", d.ID); len(c.Gone) != 1 || len(c.Found) != 0 {
		t.Errorf("%+v", c)
	}
	if err := h.SettleGone(t.Context(), "sam", "movies", d.ID, Gone{Do: "search"}); err != nil {
		t.Fatal(err)
	}
	if now := h.details(d.ID); now.Status != "wanted" || now.Copy != nil {
		t.Errorf("%+v", now.Movie)
	}
}

// Files that are only in a mount can be added to a title, also when it has no folder yet.
func TestCheckFolderInAMount(t *testing.T) {
	h := newHome(t, append(singlesOf()[:1], pack("Open.Show.S01E03.2160p.WEB-DL.H265-C", "c", true))...)
	x := h.addShow("all")
	h.w.Set(func(w *fake.World) { w.Fill(w.Releases[1]); w.On = map[string]string{w.Releases[1].Title: "torbox"} })
	from := h.folderOf("Open.Show.S01E03.2160p.WEB-DL.H265-C")
	got, err := h.FindInMounts(t.Context(), "open show 2160p")
	if err != nil || got.Total != 1 || got.List[0].Path != from {
		t.Fatalf("%+v %v", got, err)
	}
	c, err := h.CheckFolder(t.Context(), "shows", x.ID, from)
	if err != nil || c.Trouble != "" || len(c.Found) != 1 || !slices.Equal(c.Found[0].Episodes, []int{3}) || c.Found[0].Service != "TorBox" || c.Found[0].State != "plays" || !strings.HasPrefix(c.Found[0].New, "Season 01/Open Show (2020) - S01E03") {
		t.Fatalf("%+v %v", c, err)
	}
	if h.see(x.ID).folder != "" {
		t.Error("looking made a folder")
	}
	a, err := h.ApplyFolder(t.Context(), "sam", "shows", x.ID, ApplyFolder{From: from, Add: []AddFile{{Path: c.Found[0].Path, Season: 1, Episodes: []int{3}}, {Path: "../else.mkv", Season: 1, Episodes: []int{4}}}, Last: true})
	if err != nil || a.Done != 1 || len(a.Bad) != 1 {
		t.Fatalf("%+v %v", a, err)
	}
	now := h.see(x.ID)
	e := now.season(1).Episodes[2]
	to, _ := os.Readlink(e.link)
	if !within(to, from) || !within(e.link, now.folder) || filepath.Base(e.link) != filepath.Base(c.Found[0].New) || !e.Copy.Manual {
		t.Errorf("%s %s %+v", e.link, to, e.Copy)
	}
	if left, _ := filepath.Glob(now.folder + "/.adding-*"); len(left) > 0 {
		t.Error(left)
	}
	if c := h.checkFolder("shows", x.ID); c.Known != 1 || len(c.Found)+len(c.Gone) != 0 {
		t.Errorf("%+v", c)
	}
	for _, bad := range []string{"/etc", filepath.Dir(from), from + "/..", now.folder} {
		if c, err := h.CheckFolder(t.Context(), "shows", x.ID, bad); err != nil || c.Trouble == "" {
			t.Errorf("%s: %+v %v", bad, c, err)
		}
	}
}

func TestCheckWholeLibrary(t *testing.T) {
	h := newHome(t, append(three(), pack("Open.Show.S01E01.1080p.WEB-DL.H264-A", "e", true), pack("Open.Show.S01E02.1080p.WEB-DL.H264-B", "f", true))...)
	x := h.addShow("all")
	h.hunt(x.ID, 1, 0, "")
	m := h.look(h.add(bunny).ID, "", false)
	see := func() *LibraryCheck {
		t.Helper()
		c, err := h.CheckLibrary(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if h.see(x.ID).folder == "" || m.folder == "" {
		t.Fatalf("%q %q %+v", h.see(x.ID).folder, m.folder, m.Movie)
	}
	if c := see(); c.Checked != 2 || len(c.Titles)+len(c.Strays)+len(c.Trouble) != 0 {
		t.Fatalf("%+v", c)
	}
	show := h.see(x.ID)
	first := show.season(1).Episodes[0].link
	// An old .mpg counts, and plays.
	mpg := make([]byte, 200<<10)
	copy(mpg, []byte{0, 0, 1, 0xba})
	os.WriteFile(filepath.Dir(first)+"/Open.Show.S01E04.480p.DVDRip-ME.mpg", mpg, 0o644)
	os.Remove(first)
	movies := filepath.Dir(m.folder)
	video(t, movies+"/Somebody Else (1999)/film.mkv")
	video(t, movies+"/loose.mkv")
	os.MkdirAll(movies+"/Empty (2000)", 0o755)
	c := see()
	if len(c.Titles) != 1 || c.Titles[0].ID != x.ID || c.Titles[0].Found != 1 || c.Titles[0].Gone != 1 || len(c.Strays) != 2 || c.Strays[0].Name != "Somebody Else (1999)" || c.Strays[1].Name != "" {
		t.Fatalf("%+v", c)
	}
	if f := h.checkFolder("shows", x.ID).Found; len(f) != 1 || f[0].State != "plays" || !strings.HasSuffix(f[0].New, ".mpg") {
		t.Errorf("%+v", f[0])
	}
	// A library that isn't mounted doesn't look like a thousand deleted files.
	os.Rename(movies, movies+"-away")
	os.MkdirAll(movies, 0o755)
	if c := see(); len(c.Trouble) != 1 || c.Checked != 1 || len(c.Titles) != 1 {
		t.Errorf("%+v", c)
	}
}
