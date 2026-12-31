package library

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/release"
	"cachearr/internal/timing"
)

// spared is a show whose five episodes each have a backup on a second service, but for the last one.
func spared(t *testing.T) (h *home, second *fake.World, id string) {
	main := singlesOf()
	for n := range 4 {
		main[n].RD = true
	}
	h = newHome(t, main...)
	second = h.apart(main[:4]...)
	id = h.addShow("all").ID
	h.hunt(id, 1, 0, "")
	h.hunt(id, 2, 0, "")
	h.fill()
	for _, e := range h.see(id).season(1).Episodes {
		if len(e.Backups) != 1 || e.Backups[0].Service != "Real-Debrid" {
			t.Fatalf("%d %+v %+v", e.Number, e.Copy, e.Backups)
		}
	}
	return h, second, id
}

func (h *home) empty(from int, on bool) {
	h.w.Set(func(w *fake.World) {
		for _, x := range w.Releases[from:] {
			if on {
				w.Fill(x)
			} else {
				os.RemoveAll(filepath.Join(w.Mount, "__all__", x.Title))
			}
		}
	})
}

func (h *home) count(q string, args ...any) (n int) {
	h.t.Helper()
	if err := h.db.QueryRow(q, args...).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func TestBackupsStandInDuringAPause(t *testing.T) {
	h, _, id := spared(t)
	h.empty(0, false)
	h.Fresh, h.watch = time.Hour, watching{at: time.Now(), list: []adapter.Playing{{Episode: true, Season: 1, Number: 3}}}
	asked := len(h.w.Asked)
	h.round()
	x := h.health()
	if !x.Paused || x.Switched != 3 || len(x.Avoided) != 0 {
		t.Fatalf("%+v", x)
	}
	for _, e := range h.see(id).season(1).Episodes {
		on := map[bool]string{true: "TorBox", false: "Real-Debrid"}[e.Number == 3] // someone is watching that one
		if e.Copy.Service != on || (e.Copy.Health == "") == (e.Number == 3) || len(e.Backups) != 1 {
			t.Errorf("%d %+v %+v", e.Number, e.Copy, e.Backups)
		}
		if e.Number != 3 && (e.Backups[0].Service != "TorBox" || e.Backups[0].health != suspect) {
			t.Errorf("the old file isn't kept: %+v", e.Backups[0])
		}
	}
	// The one without a backup waits, and the pause goes on, since nothing says yet that the files are to blame.
	h.watch.list = nil
	h.later(11 * time.Minute)
	h.round()
	if x = h.health(); !x.Paused || x.Switched != 4 || len(x.Problems) != 1 || x.Problems[0].Part != "Season 2, episode 1" || len(x.Avoided) != 0 {
		t.Fatalf("%+v", x)
	}
	if n := h.count("SELECT COUNT(*) FROM events WHERE action='health.stood_in'"); n != 2 {
		t.Error("told", n, "times")
	}
	if h.queued(jobSearch)+h.queued(jobShowSearch) != 0 || len(h.w.Asked) != asked {
		t.Error("it searched during the pause")
	}

	// Once they're back they're ordinary backups again.
	h.empty(0, true)
	h.later(time.Hour)
	h.round()
	if x = h.health(); x.Paused || x.Switched != 0 || len(x.Problems) != 0 || len(x.Avoided) != 0 {
		t.Fatalf("%+v", x)
	}
	for _, e := range h.see(id).season(1).Episodes {
		if e.Copy.Service != "Real-Debrid" || len(e.Backups) != 1 || e.Backups[0].health != "" {
			t.Errorf("%d %+v %+v", e.Number, e.Copy, e.Backups)
		}
	}
}

// Old files that turn out to be broken after the pause count as failures, like any other.
func TestStandInsDontHideFailures(t *testing.T) {
	h, _, id := spared(t)
	h.empty(0, false)
	h.round()
	if x := h.health(); x.Switched != 4 {
		t.Fatalf("%+v", x)
	}
	h.later(61 * time.Minute)
	h.round()
	if x := h.health(); !x.Paused || x.Again != 0 || !strings.Contains(x.Reason, "5 files") { // too many still
		t.Fatalf("%+v", x)
	}
	if err := h.Resume(t.Context(), "sam"); err != nil {
		t.Fatal(err)
	}
	h.round()
	x := h.health()
	if x.Paused || len(x.Avoided) != 5 || len(x.Problems) != 1 || x.Problems[0].State != broken {
		t.Fatalf("%+v", x)
	}
	for _, e := range h.see(id).season(1).Episodes {
		if e.Copy.Service != "Real-Debrid" || e.Copy.Health != "" || len(e.Backups) != 0 {
			t.Errorf("%d %+v %+v", e.Number, e.Copy, e.Backups)
		}
	}
}

func TestStandInsCanBeOff(t *testing.T) {
	h, second, id := spared(t)
	h.empty(0, false)
	var err error
	if h.Timing, err = timing.New(t.Context(), h.db); err != nil {
		t.Fatal(err)
	}
	if err := h.Timing.Save(t.Context(), "sam", map[string]int{timing.Standby: 0}); err != nil {
		t.Fatal(err)
	}
	h.round()
	if x := h.health(); !x.Paused || x.Switched != 0 || len(x.Problems) != 5 {
		t.Fatalf("%+v", x)
	}
	// And a backup that can't be read is of no use.
	if err := h.Timing.Save(t.Context(), "sam", nil); err != nil {
		t.Fatal(err)
	}
	second.Set(func(w *fake.World) {
		for _, x := range w.Releases[:3] {
			os.RemoveAll(filepath.Join(w.Mount, "__all__", x.Title))
		}
	})
	h.round()
	if x := h.health(); !x.Paused || x.Switched != 1 || len(x.Avoided) != 0 {
		t.Fatalf("%+v", x)
	}
	if e := h.see(id).season(1).Episodes[0]; e.Copy.Service != "TorBox" || len(e.Backups) != 1 {
		t.Errorf("%+v %+v", e.Copy, e.Backups)
	}
}

func TestStuckMount(t *testing.T) {
	eio := &fs.PathError{Op: "read", Path: "x", Err: syscall.EIO}
	if !refused(errors.Join(eio), 10*time.Millisecond) || refused(eio, 2*time.Second) || refused(fs.ErrNotExist, 0) || refused(nil, 0) {
		t.Error("refused")
	}
	p := &patrol{stuck: map[string]string{}, forgetful: []forgetful{{"/mounts/d", "Decypharr"}}}
	var list []*linked
	for n, at := range []string{"/mounts/d/a/1", "/mounts/d/a/2", "/mounts/d/a/3", "/mounts/other/1", "/mounts/d/b/1"} {
		f := &linked{target: at, hash: filepath.Dir(at), health: suspect, refs: []release.Ref{{Season: 1, Number: n}}}
		list = append(list, f)
		p.note(f, eio, time.Millisecond)
	}
	if x := stuckOn(p.stuck, list[:4]); len(x) != 0 {
		t.Error("one release alone:", x)
	}
	if x := stuckOn(p.stuck, list); len(x) != 1 || x[0] != (Stuck{"Decypharr", 4}) {
		t.Error(x)
	}
	p.list = list
	if p.advice() != " Restarting Decypharr may be all it takes." {
		t.Error(p.advice())
	}
	for _, f := range list[:2] { // these read again
		p.note(f, nil, time.Millisecond)
	}
	if x := stuckOn(p.stuck, list); len(x) != 0 {
		t.Error(x)
	}
}
