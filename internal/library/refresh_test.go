package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cachearr/internal/fake"
)

func TestRefreshOnRequest(t *testing.T) {
	h := newHome(t, append(three(), pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "e", true, episodeFiles(1, 1, 2, 3, 4)...))...)
	id := h.add(bunny).ID
	h.look(id, "", false)
	dir := filepath.Join(h.library, folder)
	os.WriteFile(filepath.Join(dir, "movie.nfo"), []byte("old"), 0o644)
	os.Remove(filepath.Join(dir, "poster.jpg"))
	told := len(h.w.Scanned)
	n, err := h.RefreshMovie(t.Context(), "sam", id)
	if err != nil || n.Changed {
		t.Fatalf("%+v %v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "movie.nfo")); !strings.Contains(string(b), "Big Buck Bunny") {
		t.Error("the details weren't written again")
	}
	if _, err := os.Stat(filepath.Join(dir, "poster.jpg")); err != nil {
		t.Error(err)
	}
	if len(h.w.Scanned) != told+1 {
		t.Error("the media server wasn't told", h.w.Scanned)
	}
	h.db.Exec("UPDATE movies SET data=json_set(data,'$.overview','Something else') WHERE id=?", id)
	if n, err = h.RefreshMovie(t.Context(), "sam", id); err != nil || !n.Changed {
		t.Errorf("%+v %v", n, err)
	}
	// Votes change daily, so they don't count as news.
	h.db.Exec("UPDATE movies SET data=json_set(data,'$.votes',1) WHERE id=?", id)
	if n, err = h.RefreshMovie(t.Context(), "sam", id); err != nil || n.Changed {
		t.Errorf("%+v %v", n, err)
	}
	if d, _ := h.Details(t.Context(), id); d.History[1].Action != "movie.refreshed" || d.History[1].Actor != "sam" || d.Copy == nil {
		t.Errorf("%+v", d.History)
	}

	// A search isn't interrupted, and nobody waits for it.
	_, done, err := h.claim(t.Context(), id, false)
	if err != nil {
		t.Fatal(err)
	}
	var stop *Stop
	if _, err := h.RefreshMovie(t.Context(), "sam", id); !errors.As(err, &stop) {
		t.Error("refreshed during other work", err)
	}
	done()
	h.w.Set(func(w *fake.World) { w.Down = map[string]bool{"tmdb": true} })
	if _, err := h.RefreshMovie(t.Context(), "sam", id); !errors.As(err, &stop) {
		t.Error("TMDB was down", err)
	}
	h.w.Set(func(w *fake.World) { w.Down = nil })

	x := h.hunt(h.addShow("first").ID, anySeason, 0, "")
	one := x.season(1).Episodes[0]
	if n, err = h.RefreshShow(t.Context(), "sam", x.ID); err != nil || *n != (News{folder: n.folder}) || n.folder == "" {
		t.Errorf("%+v %v", n, err)
	}
	// As if the pilot had no title when it was linked, and the finale wasn't announced.
	h.db.Exec("UPDATE episodes SET title='TBA' WHERE show_id=? AND season=1 AND number=1", x.ID)
	h.db.Exec("DELETE FROM episodes WHERE show_id=? AND season=2 AND number=3", x.ID)
	os.WriteFile(details(one.link), []byte("TBA"), 0o644)
	if n, err = h.RefreshShow(t.Context(), "sam", x.ID); err != nil || n.Added != 1 || n.Updated != 1 || n.Changed {
		t.Errorf("%+v %v", n, err)
	}
	if b, _ := os.ReadFile(details(one.link)); !strings.Contains(string(b), "<title>Pilot</title>") {
		t.Errorf("%s", b)
	}
	if again, _ := h.ShowDetails(t.Context(), x.ID); again.season(1).Episodes[0].link != one.link || len(again.season(2).Episodes) != 3 {
		t.Error("links or episodes changed")
	}
}
