package library

import (
	"bytes"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
)

func TestSearchesOneEpisodeAhead(t *testing.T) {
	var list []fake.Release
	for n := range 4 {
		list = append(list, pack(fmt.Sprintf("Open.Show.S01E%02d.1080p.WEB-DL.H264-ONE", n+1), fmt.Sprint(n+1), n != 2, fmt.Sprintf("Open.Show.S01E%02d.mkv", n+1)))
	}
	h := newHome(t, list...)
	d := h.hunt(h.addShow("first").ID, 1, 0, "")
	if d.states(1) != "rrmr" {
		t.Fatal(d.states(1), d.season(1).Note)
	}
	seen := map[string]int{}
	for _, w := range h.w.Asked {
		if seen[w]++; seen[w] > 1 {
			t.Error("asked twice:", w)
		}
	}
	for n := range 4 {
		if w := fmt.Sprintf("Open Show S01E%02d", n+1); seen[w] != 1 {
			t.Error("not asked:", w, h.w.Asked)
		}
	}
	if rs, _ := h.ShowResults(t.Context(), d.ID, 1, 0); len(rs) != 4 {
		t.Errorf("%+v", rs)
	}
}

func TestUsesTheNextSeasonsSearch(t *testing.T) {
	h := newHome(t)
	d := h.addShow("first")
	done := make(chan struct{})
	close(done)
	r := adapter.Release{Title: "Open.Show.S01.1080p.WEB-DL.H264-EARLY", Hash: hash("a"), Size: 4e9}
	early := func(words string, at time.Time) *ahead {
		return &ahead{key: aheadKey([]string{"Open Show"}, []string{words}), at: at, done: done, cancel: func() {}, list: []*candidate{{r: r, from: nil}}}
	}
	h.early[d.ID] = early("S01", time.Now())
	d = h.hunt(d.ID, 1, 0, "")
	if slices.Contains(h.w.Asked, "Open Show S01") || h.early[d.ID] != nil {
		t.Error("it was searched for again", h.w.Asked)
	}
	if rs, _ := h.ShowResults(t.Context(), d.ID, 1, 0); len(rs) != 1 || rs[0].Covers != "Season 1, episodes 1 to 4" {
		t.Errorf("%+v", rs)
	}
	h.early[d.ID] = early("S01", time.Now().Add(-time.Hour))
	if h.hunt(d.ID, 1, 0, ""); !slices.Contains(h.w.Asked, "Open Show S01") {
		t.Error("old results were used")
	}
}

func TestNextSeason(t *testing.T) {
	season := func(n, missing int) *Season {
		x := &Season{Number: n}
		for i := range missing {
			x.Episodes = append(x.Episodes, &Episode{Season: n, Number: i + 1, Status: "missing"})
		}
		return x
	}
	due := func(e *Episode) bool { return e.Status == "missing" }
	a, b, c, small := season(1, 8), season(2, 0), season(3, 5), season(4, 2)
	if got := afterwards([]*Season{a, b, c}, a, due); got != c {
		t.Error("seasons with nothing missing are skipped", got)
	}
	if got := afterwards([]*Season{a, small, c}, a, due); got != nil {
		t.Error("a few episodes are looked for one by one", got)
	}
	h := &hunt{list: []*candidate{{service: &integrations.Ready{}, refs: []release.Ref{{Season: 1, Number: 1}, {Season: 2, Number: 1}}}}}
	if !h.covered(func(r release.Ref) bool { return r.Season == 2 }) || h.covered(func(r release.Ref) bool { return r.Season == 3 }) {
		t.Error("what's covered")
	}
}

func TestSearchLog(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "b", true, episodeFiles(1, 1, 2, 3)...))
	var out bytes.Buffer
	h.log = slog.New(slog.NewTextHandler(&out, nil))
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	lines := strings.Count(out.String(), "search finished")
	for _, want := range []string{`title="Open Show"`, `part="Season 1"`, `asked_by="a person"`, `linked="3 of 4"`, "indexers=", "getting_ready=", "tried=1"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("no %s in %s", want, out.String())
		}
	}
	if lines != 1 || strings.Contains(out.String(), "good") {
		t.Error(out.String())
	}
	out.Reset()
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: anySeason}); err != nil || strings.Contains(out.String(), "search finished") {
		t.Error("an automatic search without news stays quiet:", out.String(), err)
	}
	h.w.Down = map[string]bool{"prowlarr": true}
	h.hunt(d.ID, 1, 0, "")
	if n := strings.Count(out.String(), "an indexer couldn't be used"); n != 1 {
		t.Error(n, out.String())
	}
}

// A run that takes long stops after the release it's working on, and the next one goes on from there.
func TestLongSearchGoesOn(t *testing.T) {
	var list []fake.Release
	for n := range 4 {
		list = append(list, pack(fmt.Sprintf("Open.Show.S01E%02d.1080p.WEB-DL.H264-ONE", n+1), fmt.Sprint(n+1), true, fmt.Sprintf("Open.Show.S01E%02d.mkv", n+1)))
	}
	h := newHome(t, list...)
	d := h.addShow("first")
	was := addTime
	defer func() { addTime = was }()
	addTime = 0
	q := showRequest{ID: d.ID, Season: 1, Actor: "sam"}
	for n, want := range []string{"rmmm", "rrmm", "rrrm", "rrrr"} {
		if err := h.searchShow(t.Context(), q); err != nil {
			t.Fatal(err)
		}
		d = h.see(d.ID)
		if d.states(1) != want {
			t.Fatal(n, d.states(1), d.season(1).Note)
		}
		if n < 3 && d.season(1).Episodes[3].Note != "Not looked for yet. Its turn comes next." {
			t.Error(n, d.season(1).Episodes[3].Note)
		}
		q.Rest = true
	}
}
