package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

// provider sets up the person's own Usenet provider in the same Decypharr.
func (h *home) provider(when, daily string) {
	h.t.Helper()
	os.MkdirAll(filepath.Join(h.w.Mount, "nzbs"), 0o755)
	in := integrations.Input{Type: "usenet", Values: adapter.Values{"url": h.w.URL, "token": "good", "mount_path": h.w.Mount, "when": when, "daily": daily}}
	if health, err := h.conn.Test(h.t.Context(), "", in); err != nil || health.State != adapter.OK {
		h.t.Fatal(health, err)
	}
	if _, err := h.conn.Save(h.t.Context(), "sam", "", in); err != nil {
		h.t.Fatal(err)
	}
}

func own(cached bool) []fake.Release {
	return []fake.Release{
		{Title: "Big.Buck.Bunny.2008.720p.WEB-DL.H264-OKAY", Hash: hash("c"), Size: 3e8, Cached: cached},
		{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-GONE", Hash: hash("f"), Size: 2e9, Usenet: true},
		{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H265-POST", Hash: hash("e"), Size: 2e9, Usenet: true, Own: true},
	}
}

func TestOwnUsenetComesLast(t *testing.T) {
	h := newHome(t, own(true)...)
	h.provider("last", "50")
	m := h.add(bunny)
	if d := h.look(m.ID, "", false); d.Copy == nil || d.Copy.Hash != hash("c") || h.w.NZBs != 0 {
		t.Fatalf("a cached release goes first: %+v", d.Copy)
	}
	if d := h.look(m.ID, "", true); d.Copy.Hash != hash("c") || h.w.NZBs != 0 { // nor is it used for upgrades
		t.Errorf("%+v", d.Copy)
	}
}

func TestOwnUsenetWhenNothingIsCached(t *testing.T) {
	h := newHome(t, own(false)...)
	h.provider("last", "50")
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy == nil || !strings.Contains(d.Copy.Title, "POST") || !strings.HasPrefix(d.Copy.Hash, "nzb:") || d.Copy.Service != "Usenet via Decypharr" {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	if to, _ := os.Readlink(d.link); !strings.HasPrefix(to, h.w.Mount+"/nzbs/") {
		t.Error("linked to", to)
	}
	if strings.Join(h.w.Posts, " ") != h.w.Releases[1].Title+" "+h.w.Releases[2].Title || h.w.NZBs != 2 {
		t.Error("the best goes first, and the incomplete one is passed over:", h.w.Posts, h.w.NZBs)
	}
	h.look(d.ID, "", true)
	if len(h.w.Posts) != 2 {
		t.Error("asked for something again", h.w.Posts)
	}
	h.round() // the file checks can read it
	if d := h.details(d.ID); d.Copy.Health != "" {
		t.Errorf("%+v", d.Copy)
	}
	places, err := h.places(t.Context(), &tools{own: &integrations.Ready{}})
	if err != nil || len(places) != 0 {
		t.Error("it's no place for backups:", places, err)
	}
}

func TestOwnUsenetLikeCached(t *testing.T) {
	h := newHome(t, own(true)...)
	h.provider("equal", "50")
	if d := h.look(h.add(bunny).ID, "", false); d.Copy == nil || !strings.Contains(d.Copy.Title, "POST") {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
}

func TestOwnUsenetTakesAWhile(t *testing.T) {
	h := newHome(t, own(false)[2])
	h.provider("last", "50")
	h.w.Set(func(w *fake.World) { w.Busy = true })
	m := h.add(bunny)
	if d := h.look(m.ID, "", false); d.Copy != nil || !strings.Contains(d.Note, "Usenet via Decypharr is getting the release ready") {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	h.w.Set(func(w *fake.World) { w.Busy = false })
	if d := h.look(m.ID, "", false); d.Copy == nil || len(h.w.Posts) != 1 {
		t.Errorf("%s %+v %v", d.Note, d.Copy, h.w.Posts)
	}
}

func TestOwnUsenetDailyLimit(t *testing.T) {
	h := newHome(t, own(false)...)
	h.provider("last", "1")
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy != nil || h.w.NZBs != 1 || !strings.HasPrefix(d.Note, "The limit of 1 NZB files a day is reached.") {
		t.Errorf("%s %+v, %d files", d.Note, d.Copy, h.w.NZBs)
	}
	h.Now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if d := h.look(d.ID, "", false); d.Copy == nil || h.w.NZBs != 2 {
		t.Errorf("%s %+v, %d files", d.Note, d.Copy, h.w.NZBs)
	}
}

// Episodes that a debrid service has cached come from there, whatever the season's post would hold.
func TestOwnUsenetForEpisodes(t *testing.T) {
	list := append(singlesOf()[:2], fake.Release{Title: "Open.Show.S01E03.1080p.WEB-DL.H264-POST", Hash: hash("e"), Size: 2e9, Usenet: true, Own: true},
		fake.Release{Title: "Open.Show.S01.2160p.WEB-DL.H265-POST", Hash: hash("f"), Size: 9e9, Usenet: true})
	h := newHome(t, list...)
	h.provider("last", "50")
	x := h.addShow("all")
	h.hunt(x.ID, 1, 0, "")
	for _, e := range h.see(x.ID).season(1).Episodes[:3] {
		if e.Copy == nil || (e.Copy.Service == "Usenet via Decypharr") != (e.Number == 3) {
			t.Errorf("episode %d: %s %+v", e.Number, e.Note, e.Copy)
		}
	}
}

// The indexer's own limit says nothing about a release, so it's asked for again next time.
func TestOwnUsenetIndexerLimit(t *testing.T) {
	h := newHome(t, own(false)...)
	h.provider("last", "50")
	h.w.NZBLimit = true
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy != nil || h.w.NZBs == 0 || !strings.HasPrefix(d.Note, "Fake indexer didn't provide the NZB file.") {
		t.Fatalf("%d %s %+v", h.w.NZBs, d.Note, d.Copy)
	}
	h.w.NZBLimit = false
	if d = h.look(d.ID, "", false); d.Copy == nil || !strings.Contains(d.Copy.Title, "POST") {
		t.Errorf("%s %+v", d.Note, d.Copy)
	}
}

// A season that comes as one post for each episode is fetched in one search.
func TestOwnUsenetSeasonOfSingles(t *testing.T) {
	defer func(n int) { nzbTries = n }(nzbTries)
	nzbTries = 2 // the limit that's for looking things up
	var list []fake.Release
	for n := range 4 {
		list = append(list, fake.Release{Title: fmt.Sprintf("Open.Show.S01E%02d.1080p.WEB-DL.H264-POST", n+1), Hash: hash(string("0123456789abcdef"[n])), Size: 2e9, Usenet: true, Own: true})
	}
	h := newHome(t, list...)
	h.provider("last", "50")
	x := h.addShow("all")
	h.w.NZBLimit = true
	h.hunt(x.ID, 1, 0, "")
	aired := 0
	for _, e := range h.see(x.ID).season(1).Episodes {
		if e.Copy != nil || e.Wanted && e.Note != "" && !strings.HasPrefix(e.Note, "Fake indexer didn't provide the NZB file.") {
			t.Errorf("episode %d: %s %+v", e.Number, e.Note, e.Copy)
		}
		if e.Note != "" {
			aired++
		}
	}
	if aired <= nzbTries {
		t.Fatal("too few episodes to show anything:", aired)
	}
	h.w.NZBLimit = false
	h.hunt(x.ID, 1, 0, "")
	for _, e := range h.see(x.ID).season(1).Episodes[:aired] {
		if e.Copy == nil {
			t.Errorf("episode %d: %s", e.Number, e.Note)
		}
	}
}
