package library

import (
	"slices"
	"testing"
	"time"
)

func TestBackupsMissingByDay(t *testing.T) {
	movie := three()[1]
	movie.Hash = hash("f")
	h := newHome(t, append(singlesOf(), movie)...)
	h.choose(allBackups)
	x := h.addShow("all")
	h.hunt(x.ID, 1, 0, "")
	h.look(h.add(bunny).ID, "", false)
	days := func() []Day {
		t.Helper()
		if err := h.noteGaps(t.Context()); err != nil {
			t.Fatal(err)
		}
		d, err := h.Week(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := days(); d[6].Missing.Movies != nil || d[6].Missing.Shows != nil {
		t.Error("one service has nowhere to keep backups", d[6])
	}
	h.apart()
	ready := h.see(x.ID).states(1)
	d := days()
	if n := len(ready); !slices.Equal(d[6].Missing.Movies, []int{1}) || !slices.Equal(d[6].Missing.Shows, []int{n}) || d[5].Missing.Movies != nil {
		t.Errorf("%s %+v", ready, d[5:])
	}
	h.later(24 * time.Hour)
	if d := days(); !slices.Equal(d[5].Missing.Movies, []int{1}) || !slices.Equal(d[6].Missing.Movies, []int{1}) || d[4].Missing.Movies != nil {
		t.Errorf("%+v", d[4:])
	}
	h.choose(noBackups)
	if d := days(); d[6].Missing.Movies != nil {
		t.Error("counted although backups are off")
	}
}
