package library

import (
	"context"
	"os"
	"strings"
	"testing"

	"cachearr/internal/fake"
)

// Stopping Cachearr during a search leaves no trace, so the search simply runs again at the next start.
func TestStoppingIsNoFailure(t *testing.T) {
	h := newHome(t, three()...)
	id := h.add(bunny).ID
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := (&hunt{Service: h.Service}).settle(ctx, context.Canceled); err == nil {
		t.Error("a stopped search counts as done")
	}
	if h.ended(ctx, &Movie{ID: id}, context.Canceled) == nil {
		t.Error("a stopped search counts as done")
	}
	var notes int
	h.db.QueryRow("SELECT COUNT(*) FROM movies WHERE note LIKE '%wrong%'").Scan(&notes)
	if notes != 0 {
		t.Error("the interruption was written down", notes)
	}
}

// When nothing can be read, a new release that can't be read either isn't to blame.
func TestFullCacheBlamesNoRelease(t *testing.T) {
	movie := three()[1]
	movie.Hash = hash("f")
	h := newHome(t, append([]fake.Release{movie}, singlesOf()...)...)
	x := h.addShow("all")
	h.hunt(x.ID, 1, 0, "")
	h.w.Set(func(w *fake.World) { w.Releases[0].Broken = true })
	for _, r := range singlesOf() {
		if fs, _ := os.ReadDir(h.folderOf(r.Title)); len(fs) > 0 {
			os.WriteFile(h.folderOf(r.Title)+"/"+fs[0].Name(), make([]byte, 1<<20), 0o644)
		}
	}
	d := h.look(h.add(bunny).ID, "", false)
	if a, _ := h.Avoided(t.Context()); len(a) != 0 || !strings.Contains(d.Note, "Other files on TorBox") {
		t.Errorf("%+v %+v %v", d.Movie, d.Copy, a)
	}
}
