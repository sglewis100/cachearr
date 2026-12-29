package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cachearr/internal/integrations"
	"cachearr/internal/naming"
)

func (h *home) names(kind string) *NamingKind {
	h.t.Helper()
	n, err := h.Naming(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	if kind == naming.Shows {
		return n.Shows
	}
	return n.Movies
}

func (h *home) rename(kind string) *RenameState {
	h.t.Helper()
	if err := h.StartRename(h.t.Context(), "sam", kind); err != nil {
		h.t.Fatal(err)
	}
	if err := h.renameWaiting(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
	return h.names(kind).Last
}

func (h *home) exists(path string, want bool) {
	h.t.Helper()
	if _, err := os.Stat(path); (err == nil) != want {
		h.t.Errorf("%s: %v", path, err)
	}
}

func TestRenamingAMovie(t *testing.T) {
	h := newHome(t, three()...)
	d := h.look(h.add(bunny).ID, "", false)
	const usual = folder + "/" + folder + ".mkv"
	at := func(p string) string { return filepath.Join(h.library, p) }
	if h.names("movies").Files != 0 || d.link != at(usual) {
		t.Fatal(d.link)
	}
	for _, x := range []string{".en.srt", "-thumb.jpg", " extra.srt"} {
		os.WriteFile(at(folder+"/"+folder+x), []byte("x"), 0o644)
	}
	if err := h.UseNaming(t.Context(), "sam", "movies", "dots"); err != nil {
		t.Fatal(err)
	}
	if n := h.names("movies"); n.Files != 1 || n.Folders != 0 || n.Now != "dots" {
		t.Fatalf("%+v", n)
	}
	h.exists(at(usual), true) // nothing moves until someone says so
	h.watched(map[string]any{"media_type": "movie", "media_title": "Big Buck Bunny"})
	h.Fresh = 0
	if r := h.rename("movies"); !r.Running || len(r.Waiting) != 1 {
		t.Fatalf("%+v", r)
	}
	h.watched()
	if err := h.renameWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	const dots = folder + "/Big.Buck.Bunny.2008.1080p.WEB-DL"
	if r := h.names("movies").Last; r.Running || r.Done != 1 || r.Files != 1 || !r.Undo {
		t.Fatalf("%+v", r)
	}
	h.exists(at(usual), false)
	for x, there := range map[string]bool{".mkv": true, ".en.srt": true, "-thumb.jpg": true, " extra.srt": false} {
		h.exists(at(dots+x), there)
	}
	if got := h.details(d.ID); got.link != at(dots+".mkv") {
		t.Error(got.link)
	}
	h.round() // the file check finds it under its new name
	if x := h.health(); len(x.Problems) != 0 {
		t.Errorf("%+v", x.Problems)
	}
	h.exists(at(usual), false)
	// Another release has other names here, and what belongs to the video follows.
	h.look(d.ID, hash("c"), true)
	h.exists(at(folder+"/Big.Buck.Bunny.2008.720p.WEB-DL.mkv"), true)
	h.exists(at(folder+"/Big.Buck.Bunny.2008.720p.WEB-DL.en.srt"), true)
	h.exists(at(dots+".mkv"), false)

	p := naming.BuiltIn("movies")[0]
	p.ID, p.Name, p.Folder = "", "Mine", "{Title}"
	mine, err := h.SaveNaming(t.Context(), "sam", p)
	if err != nil {
		t.Fatal(err)
	}
	h.UseNaming(t.Context(), "sam", "movies", mine.ID)
	if r := h.rename("movies"); r.Done != 1 {
		t.Fatalf("%+v", r)
	}
	h.exists(at(folder), false)
	h.exists(at("Big Buck Bunny/"+folder+".mkv"), true)
	h.exists(at("Big Buck Bunny/movie.nfo"), true)
	if err := h.UndoRename(t.Context(), "sam", "movies"); err != nil {
		t.Fatal(err)
	}
	if err := h.renameWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.exists(at(folder+"/Big.Buck.Bunny.2008.720p.WEB-DL.mkv"), true)
	if r := h.names("movies"); r.Last.Undo || r.Files != 1 || r.Folders != 1 {
		t.Errorf("%+v %+v", r, r.Last)
	}
	if err := h.DeleteNaming(t.Context(), "sam", "movies", mine.ID); err != nil || h.names("movies").Now != naming.Usual {
		t.Error(err)
	}
	if err := h.DeleteNaming(t.Context(), "sam", "movies", "dots"); err == nil {
		t.Error("deleted a built-in profile")
	}
}

func TestRenamingAShow(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-SOME", "c", true, "Open.Show.S01E01.mkv", "Open.Show.S01E02.mkv", "Open.Show.S01E03E04.mkv"))
	x := h.addShow("all")
	h.hunt(x.ID, 1, 0, "")
	show := h.see(x.ID)
	at := func(n int) string { return h.see(x.ID).season(1).Episodes[n-1].link }
	old := at(3)
	if show.states(1) != "rrrr" || old != at(4) || !strings.Contains(old, "S01E03-E04") {
		t.Fatal(show.states(1), old)
	}
	p := naming.BuiltIn("shows")[0]
	p.ID, p.Name, p.Season, p.File, p.Folder = "", "Mine", "S{season}", "{season}x{episode:00}", "{Title} [tmdbid-{TmdbId}]"
	bad := p
	bad.File = "{Title}"
	var fields integrations.FieldErrors
	if _, err := h.SaveNaming(t.Context(), "sam", bad); !errors.As(err, &fields) || fields["file"] == "" {
		t.Error(err)
	}
	mine, err := h.SaveNaming(t.Context(), "sam", p)
	if err != nil {
		t.Fatal(err)
	}
	h.UseNaming(t.Context(), "sam", "shows", mine.ID)
	list, err := h.Renames(t.Context(), "shows")
	if err != nil || len(list) != 1 || list[0].Folder == nil || len(list[0].Files) != 3 || list[0].Files[2].New != "S1/1x03-x04.mkv" {
		t.Fatal(err, list)
	}
	// An interruption after the disk changed and before that was written down.
	root := filepath.Dir(show.folder)
	os.Rename(show.folder, filepath.Join(root, list[0].Folder.New))
	if r := h.rename("shows"); r.Done != 1 || r.Files != 3 || len(r.Failed) != 0 {
		t.Fatalf("%+v", r)
	}
	dir := filepath.Join(root, list[0].Folder.New)
	if at(3) != dir+"/S1/1x03-x04.mkv" || at(4) != at(3) {
		t.Error(at(3))
	}
	h.exists(dir+"/S1/1x03-x04.nfo", true)
	h.exists(dir+"/Season 01", false)
	h.exists(show.folder, false)
	if err := h.UndoRename(t.Context(), "sam", "shows"); err != nil {
		t.Fatal(err)
	}
	h.renameWaiting(t.Context())
	if at(3) != old {
		t.Error(at(3))
	}
	h.exists(old, true)
	// Something else is in the way.
	os.MkdirAll(dir, 0o755)
	if r := h.rename("shows"); len(r.Failed) != 1 || !strings.Contains(r.Failed[0].Note, "already a folder") {
		t.Fatalf("%+v", r)
	}
	h.exists(old, true)
}

func TestTitlesNeverShareAFolder(t *testing.T) {
	h := newHome(t, three()...)
	p := naming.BuiltIn("movies")[0]
	p.ID, p.Name, p.Folder = "", "Mine", "{Title}"
	mine, _ := h.SaveNaming(t.Context(), "sam", p)
	h.UseNaming(t.Context(), "sam", "movies", mine.ID)
	if _, err := h.db.Exec("INSERT INTO movies(id,tmdb_id,title,year,data,folder,profile,status,refreshed_at,created_at) VALUES('other',1,'Big Buck Bunny',2008,'{}',?,'best4k','wanted',1,1)", filepath.Join(h.library, "Big Buck Bunny")); err != nil {
		t.Fatal(err)
	}
	d := h.look(h.add(bunny).ID, "", false)
	if d.folder != filepath.Join(h.library, "Big Buck Bunny {tmdb-10378}") {
		t.Error(d.folder)
	}
}

func TestPreviewNaming(t *testing.T) {
	h := newHome(t)
	for _, kind := range []string{"movies", "shows"} {
		for _, p := range naming.BuiltIn(kind) {
			x, err := h.PreviewNaming(t.Context(), p)
			if err != nil || x.Folder == "" || x.File == "" || len(x.Checks) != 4 || len(x.Problems) != 0 || (x.Several == "") != (kind == "movies") {
				t.Errorf("%v %+v", err, x)
			}
		}
	}
	if x, _ := h.PreviewNaming(t.Context(), naming.Profile{Kind: "movies", Folder: "{"}); len(x.Problems) == 0 {
		t.Error("no problems found")
	}
}

func TestTwoRoundsOfRenaming(t *testing.T) {
	h := newHome(t, three()...)
	m := h.look(h.add(bunny).ID, "", false)
	if err := h.UseNaming(t.Context(), "sam", "movies", "dots"); err != nil {
		t.Fatal(err)
	}
	if err := h.StartRename(t.Context(), "sam", "movies"); err != nil {
		t.Fatal(err)
	}
	_, release, err := h.claim(t.Context(), m.ID, false) // so that both rounds have started before anything is renamed
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- h.renameWaiting(t.Context()) }()
	}
	time.Sleep(50 * time.Millisecond)
	release()
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	h.exists(m.link, false)
	if err := h.UndoRename(t.Context(), "sam", "movies"); err != nil {
		t.Fatal(err)
	}
	if err := h.renameWaiting(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.exists(m.link, true)
}
