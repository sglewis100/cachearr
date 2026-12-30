package library

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

func (h *home) withTVDB(list map[int][]string) {
	h.t.Helper()
	h.w.TVDB = list
	if _, err := h.conn.Save(h.t.Context(), "sam", "", integrations.Input{Type: "tvdb", Values: adapter.Values{"api_key": "good"}}); err != nil {
		h.t.Fatal(err)
	}
}

// look at everything a switch may touch: the database, and the files.
func (h *home) everything() map[string]string {
	h.t.Helper()
	out := map[string]string{}
	tx, err := h.db.BeginTx(h.t.Context(), nil)
	if err != nil {
		h.t.Fatal(err)
	}
	defer tx.Rollback()
	tables := []string{"episodes", "seasons", "shows"}
	for _, t := range numbered {
		tables = append(tables, t.table)
	}
	for _, t := range tables {
		rows, err := rowsOf(h.t.Context(), tx, "SELECT * FROM "+t)
		if err != nil {
			h.t.Fatal(err)
		}
		var lines []string
		for _, r := range rows {
			delete(r, "refreshed_at")
			delete(r, "updated_at")
			if h.Times == nil {
				delete(r, "air_at")
			}
			var row []string
			for _, k := range slices.Sorted(maps.Keys(r)) {
				row = append(row, fmt.Sprintf("%s=%v", k, r[k]))
			}
			lines = append(lines, strings.Join(row, " "))
		}
		slices.Sort(lines)
		out[t] = strings.Join(lines, "\n")
	}
	rows, err := rowsOf(h.t.Context(), tx, "SELECT id,part FROM events WHERE part<>'' ORDER BY id")
	if err != nil {
		h.t.Fatal(err)
	}
	var past strings.Builder
	for _, r := range rows {
		fmt.Fprintln(&past, r["id"], r["part"])
	}
	out["events"] = past.String()
	var files strings.Builder
	filepath.WalkDir(h.w.ShowRoot, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			to, bad := os.Readlink(path)
			if bad != nil {
				b, _ := os.ReadFile(path)
				to = fmt.Sprintf("%x", sha256.Sum256(b))
			}
			files.WriteString(strings.TrimPrefix(path, h.w.ShowRoot) + " -> " + to + "\n")
		}
		return nil
	})
	out["files"] = files.String()
	return out
}

func (h *home) same(a, b map[string]string) {
	h.t.Helper()
	for k := range a {
		if a[k] != b[k] {
			h.t.Errorf("%s: %d lines before, %d after", k, strings.Count(a[k], "\n"), strings.Count(b[k], "\n"))
			x, y := strings.Split(a[k], "\n"), strings.Split(b[k], "\n")
			for _, l := range x {
				if !slices.Contains(y, l) {
					h.t.Errorf("%s lost: %.300s", k, l)
				}
			}
			for _, l := range y {
				if !slices.Contains(x, l) {
					h.t.Errorf("%s has more: %.300s", k, l)
				}
			}
		}
	}
}

func (h *home) check(order string) *SwitchPlan {
	h.t.Helper()
	if err := h.CheckSwitch(h.t.Context(), order); err != nil {
		h.t.Fatal(err)
	}
	if err := h.planSwitch(h.t.Context(), order); err != nil {
		h.t.Fatal(err)
	}
	p := h.planned()
	if p.Error != "" || p.At == 0 {
		h.t.Fatalf("%+v", p)
	}
	return p
}

func (h *home) switchTo(order string) *Numbering {
	h.t.Helper()
	h.w.Set(func(w *fake.World) {
		w.SiloOrder = map[string]string{adapter.ByTMDB: "tmdb", adapter.ByTVDB: "tvdb"}[order]
	})
	h.check(order)
	if err := h.StartSwitch(h.t.Context(), "sam", order, ""); err != nil {
		h.t.Fatal(err)
	}
	for range 2 {
		if err := h.renameWaiting(h.t.Context()); err != nil {
			h.t.Fatal(err)
		}
		if err := h.giveMarks(h.t.Context()); err != nil {
			h.t.Fatal(err)
		}
	}
	n, err := h.Numbering(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return n
}

func (h *home) files() (out []string) {
	for _, l := range strings.Split(strings.TrimSpace(h.everything()["files"]), "\n") {
		if name, _, _ := strings.Cut(l, " -> "); strings.Contains(name, "/Season") && !strings.HasSuffix(name, ".nfo") {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(filepath.Base(name), "Open Show (2020) - "), filepath.Ext(name)))
		}
	}
	return out
}

// TheTVDB has the pilot as two episodes, so everything after it moves up by one, and back down again.
func TestSwitchThereAndBack(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-FOUR", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	h.withTVDB(map[int][]string{0: {"Making Of"}, 1: {"Pilot (1)", "Pilot (2)", "Second / Part: Two", "Third", "Finale"}, 2: {"Return", "TBA", "Later"}})
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	if d.states(1) != "rrrr" {
		t.Fatal(d.states(1))
	}
	h.db.Exec("UPDATE episodes SET note='kept',misses=3,wanted=0 WHERE season=0")
	h.w.Viewed = map[string]fake.Viewed{"1|1x1": {Played: true}, "1|1x2": {Played: true}, "1|1x3": {Position: 600}, "2|1x4": {Played: true}}
	before, seen := h.everything(), maps.Clone(h.w.Viewed)

	p := h.check(adapter.ByTVDB)
	if len(p.Shows) != 1 || p.Shows[0].Stays != "" || p.Shows[0].Moved != 4 || p.Files != 4 || p.Affected != 4 || p.Behind || len(p.Servers) != 1 {
		t.Fatalf("%+v %+v", p, p.Shows)
	}
	h.same(before, h.everything()) // checking changes nothing
	h.w.SiloOrder = "tmdb"
	if err := h.StartSwitch(t.Context(), "sam", adapter.ByTVDB, ""); err == nil || !strings.Contains(err.Error(), "still numbers episodes like TMDB") {
		t.Error("the media server isn't ready, but", err)
	}
	h.w.SiloOrder = "tvdb"
	h.w.People = []string{"Alex"}
	if err := h.StartSwitch(t.Context(), "sam", adapter.ByTVDB, "ok"); err == nil || !strings.Contains(err.Error(), "I Acknowledge") {
		t.Error("someone's progress is lost, but", err)
	}
	h.w.People = nil
	n := h.switchTo(adapter.ByTVDB)
	if n.Order != adapter.ByTVDB || len(n.Apart) != 0 || n.Last == nil || n.Last.Running || n.Marks == nil || n.Marks.Done != 1 {
		t.Fatalf("%+v %+v %+v", n, n.Last, n.Marks)
	}
	want := []string{"S01E01-E02 - Pilot", "S01E03 - Second Part Two", "S01E04 - Third", "S01E05 - Finale"}
	if got := h.files(); len(got) != 4 || !strings.HasPrefix(got[0], "S01E01-E02 - Pilot") || got[2] != want[2] || got[3] != want[3] {
		t.Errorf("%q", got)
	}
	if d := h.see(d.ID); d.states(1) != "rrrrr" || d.season(1).Episodes[4].Copy.Hash != hash("a") {
		t.Error(d.states(1))
	}
	if o := h.see(d.ID).season(1).Order; o != nil { // the names of its files still have the old numbers
		t.Errorf("right files are in doubt: %+v", o)
	}
	v := h.w.Viewed
	if !v["1|1x1"].Played || !v["1|1x3"].Played || v["1|1x4"].Position != 600 || v["1|1x4"].Played || !v["2|1x5"].Played || v["2|1x4"].Played {
		t.Errorf("%+v", v)
	}
	meta, err := h.metadata(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.renewShow(t.Context(), meta, d.ID, true); err != nil { // a refresh keeps the order
		t.Fatal(err)
	}
	if h.see(d.ID).states(1) != "rrrrr" {
		t.Error("a refresh undid it")
	}

	h.switchTo(adapter.ByTMDB)
	h.same(before, h.everything())
	for k, x := range seen {
		if h.w.Viewed[k] != x {
			t.Error(k, h.w.Viewed[k], x)
		}
	}
	h.switchTo(adapter.ByTVDB)
	h.switchTo(adapter.ByTMDB)
	h.same(before, h.everything())
}

// Episodes that are parts of one on the other site become its parts, if they're from one release.
func TestSwitchJoinsParts(t *testing.T) {
	list := map[int][]string{1: {"Pilot", "Second / Part: Two", "Third", "Finale (1)", "Finale (2)"}, 2: {"Return", "TBA", "Later"}}
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-FIVE", "a", true, episodeFiles(1, 1, 2, 3, 4, 5)...),
		pack("Open.Show.S01E05.1080p.WEB-DL.H264-ONE", "b", true, episodeFiles(1, 5)...))
	h.withTVDB(list)
	if err := h.ChooseOrder(t.Context(), "sam", adapter.ByTVDB); err != nil {
		t.Fatal(err)
	}
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	d = h.hunt(d.ID, 1, 0, hash("a"))
	if d.states(1) != "rrrrr" {
		t.Fatalf("%s %+v", d.states(1), d.season(1).Episodes[0])
	}
	if err := h.ChooseOrder(t.Context(), "sam", adapter.ByTMDB); err == nil {
		t.Error("chosen again with shows")
	}
	before := h.everything()
	h.switchTo(adapter.ByTMDB)
	if got := h.files(); len(got) != 5 || got[3] != "S01E04 - Finale - pt1" || got[4] != "S01E04 - Finale - pt2" {
		t.Errorf("%q", got)
	}
	if e := h.finale(d.ID); e.Copy == nil || e.Copy.Files != 2 {
		t.Errorf("%+v", e.Copy)
	}
	h.switchTo(adapter.ByTVDB)
	h.same(before, h.everything())

	d = h.hunt(d.ID, 1, 5, hash("b"))
	if d.season(1).Episodes[4].Copy.Hash != hash("b") {
		t.Fatal("not replaced")
	}
	before = h.everything()
	p := h.check(adapter.ByTMDB)
	if len(p.Shows) != 1 || !strings.Contains(p.Shows[0].Stays, "different releases") {
		t.Fatalf("%+v", p.Shows)
	}
	n := h.switchTo(adapter.ByTMDB)
	if len(n.Apart) != 1 || !strings.Contains(n.Apart[0].Why, "different releases") {
		t.Errorf("%+v", n)
	}
	after := h.everything()
	delete(before, "shows")
	h.same(before, after)
}
