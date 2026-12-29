package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

// A season can have many bad posts. Each episode gets its own tries, and a release group whose posts
// keep failing goes behind the others.
func TestOwnUsenetPastBadPosts(t *testing.T) {
	var list []fake.Release
	for n := range 4 {
		list = append(list,
			fake.Release{Title: fmt.Sprintf("Open.Show.S01E%02d.2160p.WEB-DL.H265-BAD", n+1), Hash: hash(string("0123"[n])), Size: 3e9, Usenet: true, Why: "content verification failed: x.mkv matches no media container signature"},
			fake.Release{Title: fmt.Sprintf("Open.Show.S01E%02d.1080p.WEB-DL.H264-GOOD-Obfuscated", n+1), Hash: hash(string("4567"[n])), Size: 2e9, Usenet: true, Own: n != 3})
	}
	h := newHome(t, list...)
	h.provider("last", "50")
	x := h.hunt(h.addShow("all").ID, 1, 0, "")
	if got := x.states(1); got != "rrrm" {
		t.Fatal(got, h.w.Posts)
	}
	bad := 0
	for _, p := range h.w.Posts {
		if strings.HasSuffix(p, "-BAD") {
			bad++
		}
	}
	if bad > 2 {
		t.Error("the bad group should go last after it failed:", h.w.Posts)
	}
	if e := x.season(1).Episodes[3]; !strings.HasPrefix(e.Note, "The releases found didn't work. ") || !strings.Contains(e.Note, "Decypharr couldn't unpack this post.") && !strings.Contains(e.Note, "no longer has all of this post") {
		t.Error(e.Note)
	}
}

// Longer seasons go in rounds, one right after the other, until each episode had its turn.
func TestSearchCarriesOn(t *testing.T) {
	defer func(n int) { singles = n }(singles)
	singles = 1
	var list []fake.Release
	for n := range 4 {
		list = append(list, fake.Release{Title: fmt.Sprintf("Open.Show.S01E%02d.1080p.WEB-DL.H264-POST", n+1), Hash: hash(string("0123"[n])), Size: 2e9, Usenet: true, Own: n != 0})
	}
	list = append(list, fake.Release{Title: "Open.Show.S01.1080p.WEB-DL.H264-PACK", Hash: hash("9"), Size: 9e9})
	h := newHome(t, list...)
	h.provider("last", "50")
	x := h.addShow("all")
	h.db.Exec("DELETE FROM jobs")
	q := showRequest{ID: x.ID, Season: 1, Actor: "sam"}
	for round := 1; ; round++ {
		if err := h.searchShow(t.Context(), q); err != nil {
			t.Fatal(err)
		}
		var payload string
		err := h.db.QueryRow("SELECT payload FROM jobs WHERE type=? AND payload LIKE '%\"Rest\":true%'", jobShowSearch).Scan(&payload)
		if err != nil {
			if round < 4 {
				t.Error("it stopped after round", round)
			}
			break
		}
		if s := h.see(x.ID).season(1); s.Working != 0 || !strings.Contains(s.Progress, "of 4 episodes so far") {
			t.Errorf("%+v", s)
		}
		h.db.Exec("DELETE FROM jobs")
		q = showRequest{}
		if err := json.Unmarshal([]byte(payload), &q); err != nil {
			t.Fatal(err)
		}
		if round > 6 {
			t.Fatal("it never ends")
		}
	}
	x = h.see(x.ID)
	if got := x.states(1); got != "mrrr" || x.season(1).Note != "Linked 3 of 4 episodes. Cachearr will keep looking for the rest." {
		t.Error(got, x.season(1).Note)
	}
	rs, err := h.ShowResults(t.Context(), x.ID, 1, 0)
	if err != nil || !slices.ContainsFunc(rs, func(r ShowResult) bool { return strings.HasSuffix(r.Title, "-PACK") }) {
		t.Error("what the first round found is gone:", rs, err)
	}
}

// Many posts of the same don't push cached torrents off the list, and aren't called uncached.
func TestUsenetLeavesRoomInTheList(t *testing.T) {
	var list []fake.Release
	for n := range keepListed + 10 {
		list = append(list, fake.Release{Title: fmt.Sprintf("Open.Show.S01E01.2160p.WEB-DL.H265-P%d", n), Hash: fmt.Sprintf("%040x", n+1), Size: 3e9, Usenet: true})
	}
	list = append(list, fake.Release{Title: "Open.Show.S01.1080p.WEB-DL.H264-PACK", Hash: hash("a"), Size: 9e9})
	h := newHome(t, list...)
	h.provider("last", "50")
	x := h.hunt(h.addShow("all").ID, 1, 0, "")
	rs, err := h.ShowResults(t.Context(), x.ID, 1, 0)
	if err != nil || len(rs) != keepListed/2+1 || !slices.ContainsFunc(rs, func(r ShowResult) bool { return strings.HasSuffix(r.Title, "-PACK") }) {
		t.Fatal(len(rs), err)
	}
	if !slices.ContainsFunc(rs, func(r ShowResult) bool {
		return r.Hash == "" && r.Untried == "Usenet via Decypharr" && r.Service == "" && r.Score > 0
	}) {
		t.Errorf("%+v", rs[0])
	}
}
