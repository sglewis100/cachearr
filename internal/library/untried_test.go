package library

import (
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

// realDebrid adds it beside TorBox, or in its place.
func (h *home) realDebrid(only bool) {
	h.t.Helper()
	list, err := h.conn.Ready(h.t.Context(), adapter.Mount)
	if err != nil || len(list) != 1 {
		h.t.Fatal(err, len(list))
	}
	torbox := "torbox"
	if only {
		torbox = ""
	}
	if _, err := h.conn.Save(h.t.Context(), "sam", list[0].ID, integrations.Input{Values: adapter.Values{"torbox": torbox, "realdebrid": "rd"}}); err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.conn.Save(h.t.Context(), "sam", "", integrations.Input{Type: "realdebrid", Values: adapter.Values{"api_key": "good"}}); err != nil {
		h.t.Fatal(err)
	}
	if m, err := h.Missing(h.t.Context()); m != "" || err != nil {
		h.t.Fatal(m, err)
	}
}

func film(name, hash1 string, torbox, rd bool) fake.Release {
	return fake.Release{Title: "Big.Buck.Bunny.2008." + name, Hash: hash(hash1), Size: 5e9, Cached: torbox, RD: rd}
}

func TestTriesRealDebrid(t *testing.T) {
	h := newHome(t,
		film("2160p.WEB-DL.H265-ONE", "a", false, false),
		film("2160p.WEB-DL.H265-TWO", "b", false, true),
		film("720p.WEB-DL.H264-LOW", "c", true, true))
	h.realDebrid(false)
	// A clearly better release is tried on Real-Debrid before settling for a poor one on TorBox.
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy == nil || d.Copy.Hash != hash("b") || d.Copy.Service != "Real-Debrid" || len(h.w.Tried) != 2 {
		t.Fatalf("%+v %v", d.Copy, h.w.Tried)
	}
	if p := d.Copy.Points[len(d.Copy.Points)-1]; p.Value != "Cached on Real-Debrid" || p.Got != 7 {
		t.Errorf("%+v", p)
	}
	for _, r := range d.Results {
		if r.Hash == hash("a") && (r.Score >= 0 || r.Untried != "" || r.Reason != "" || r.Service != "") {
			t.Errorf("a miss is shown wrongly: %+v", r)
		}
		if r.Hash == hash("c") && (r.Service != "TorBox" || r.Untried != "") {
			t.Errorf("%+v", r)
		}
	}
	for _, e := range d.History {
		if e.Action == "movie.release_failed" {
			t.Error("a miss isn't a failure", e)
		}
	}
	// What was missing isn't asked for again the same day.
	h.look(d.ID, "", false)
	if len(h.w.Tried) != 2 {
		t.Error(h.w.Tried)
	}
}

func TestPrefersWhatIsKnownToBeCached(t *testing.T) {
	h := newHome(t, film("1080p.WEB-DL.H265-ONE", "a", false, true), film("1080p.WEB-DL.H264-TWO", "b", true, false))
	h.realDebrid(false)
	if d := h.look(h.add(bunny).ID, "", false); d.Copy == nil || d.Copy.Service != "TorBox" || len(h.w.Tried) != 0 {
		t.Errorf("%+v %v", d.Copy, h.w.Tried)
	}
}

func TestTriesOnlyAFewAtOnce(t *testing.T) {
	var list []fake.Release
	for _, x := range strings.Split("abcdef0123", "") {
		list = append(list, film("1080p.WEB-DL.H264-"+x, x, false, false))
	}
	h := newHome(t, list...)
	h.realDebrid(false)
	id := h.add(bunny).ID
	d := h.look(id, "", false)
	if len(h.w.Tried) != guesses || d.Status != "wanted" || !strings.Contains(d.Note, "tried so far") || d.Next > h.Now().Add(61*time.Minute).Unix() {
		t.Fatal(h.w.Tried, d.Status, d.Note, d.Next)
	}
	h.look(id, "", false)
	seen := slices.Compact(slices.Sorted(slices.Values(h.w.Tried)))
	if len(seen) != 2*guesses {
		t.Error("the next search should go on with others", h.w.Tried)
	}
	// By hand, one that's untried can be chosen.
	left := ""
	for _, r := range h.look(id, "", false).Results {
		if r.Untried == "Real-Debrid" {
			left = r.Hash
		}
	}
	if left == "" {
		t.Fatal("nothing left to try")
	}
	if d := h.look(id, left, true); d.Copy != nil || !strings.Contains(d.Note, "isn't cached") {
		t.Error(d.Note)
	}
	h.w.Set(func(w *fake.World) {
		for n := range w.Releases {
			w.Releases[n].RD = true
		}
	})
	h.db.Exec("DELETE FROM avoid")
	h.look(id, "", false)
	if d := h.look(id, "", false); d.Copy == nil {
		t.Error("not linked once cached")
	}
}

func TestRealDebridAlone(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-ONE", "a", true, false), film("1080p.WEB-DL.H265-TWO", "b", true, true))
	h.realDebrid(true)
	// Changing something else later must not bring TorBox's usual name back.
	list, _ := h.conn.Ready(t.Context(), adapter.Mount)
	if _, err := h.conn.Save(t.Context(), "sam", list[0].ID, integrations.Input{Values: adapter.Values{"realdebrid": "rd"}}); err != nil {
		t.Fatal(err)
	}
	list, _ = h.conn.Ready(t.Context(), adapter.Mount)
	if m := list[0].Service.(adapter.Mounter); m.Serves("torbox") || !m.Serves("realdebrid") {
		t.Error("an emptied name came back")
	}
	if d := h.look(h.add(bunny).ID, "", false); d.Copy == nil || d.Copy.Hash != hash("b") || d.Copy.Service != "Real-Debrid" {
		t.Errorf("%+v", d.Copy)
	}
}

func TestRealDebridTrouble(t *testing.T) {
	better, low := film("2160p.WEB-DL.H265-ONE", "a", false, true), film("720p.WEB-DL.H264-LOW", "b", true, false)
	better.RDError = "failed to process torrent: too many active downloads"
	h := newHome(t, better, low)
	h.realDebrid(false)
	// TorBox still provides a file when Real-Debrid can't be used.
	id := h.add(bunny).ID
	if d := h.look(id, "", false); d.Copy == nil || d.Copy.Service != "TorBox" {
		t.Fatalf("%+v %s", d.Copy, d.Note)
	}
	// With nothing else, it's an outage, not a miss.
	h = newHome(t, better)
	h.realDebrid(false)
	if d := h.look(h.add(bunny).ID, "", false); d.Misses != 0 || !strings.Contains(d.Note, "15 minutes") {
		t.Error(d.Misses, d.Note)
	}
	// One that Real-Debrid bars is never offered to it again, but TorBox may have it later.
	better.RDError = "failed to process torrent: torrent blocked for legal reasons"
	h = newHome(t, better)
	h.realDebrid(false)
	id = h.add(bunny).ID
	h.look(id, "", false)
	h.look(id, "", false)
	if len(h.w.Tried) != 1 {
		t.Error("offered again", h.w.Tried)
	}
	h.w.Set(func(w *fake.World) { w.Releases[0].Cached = true })
	if d := h.look(id, "", false); d.Copy == nil || d.Copy.Service != "TorBox" {
		t.Errorf("%+v %s", d.Copy, d.Note)
	}
	// If TorBox is down, Real-Debrid is used.
	h = newHome(t, film("1080p.WEB-DL.H265-TWO", "c", true, true))
	h.realDebrid(false)
	h.w.Set(func(w *fake.World) { w.Down["torbox"] = true })
	if d := h.look(h.add(bunny).ID, "", false); d.Copy == nil || d.Copy.Service != "Real-Debrid" {
		t.Errorf("%+v %s", d.Copy, d.Note)
	}
}

func TestShowOnRealDebrid(t *testing.T) {
	good := pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", false, episodeFiles(1, 1, 2, 3, 4)...)
	good.RD = true
	h := newHome(t, pack("Open.Show.S01.2160p.WEB-DL.H265-MISS", "b", false, episodeFiles(1, 1, 2, 3, 4)...), good)
	h.realDebrid(false)
	d := h.addShow("first")
	if d = h.hunt(d.ID, 1, 0, ""); d.states(1) != "rrrr" || d.season(1).Episodes[0].Copy.Service != "Real-Debrid" || len(h.w.Tried) != 2 {
		t.Error(d.states(1), h.w.Tried)
	}
	h = newHome(t, pack("Open.Show.S01.2160p.WEB-DL.H265-MISS", "b", false, episodeFiles(1, 1, 2, 3, 4)...))
	h.realDebrid(false)
	d = h.addShow("first")
	if d = h.hunt(d.ID, 1, 0, ""); d.states(1) != "mmmm" || len(h.w.Tried) != 1 {
		t.Error(d.states(1), h.w.Tried)
	}
	// Real-Debrid can hand back a pack as one archive. Then its episodes are tried one by one.
	good.Files = []string{"Open.Show.S01.rar"}
	one := pack("Open.Show.S01E02.1080p.WEB-DL.H264-ONE", "c", false)
	one.RD = true
	h = newHome(t, good, one)
	h.realDebrid(false)
	d = h.addShow("first")
	if d = h.hunt(d.ID, 1, 0, ""); d.states(1) != "mrmm" {
		t.Error(d.states(1), d.season(1).Note, h.w.Tried)
	}
}

// With one Decypharr per service, each release goes to the one that uses its service.
func TestOneDecypharrPerService(t *testing.T) {
	h := newHome(t, film("1080p.WEB-DL.H265-ONE", "a", false, true))
	list, _ := h.conn.Ready(t.Context(), adapter.Mount)
	first := list[0].Service.(adapter.Mounter)
	h.realDebrid(true) // the first one now serves only Real-Debrid
	if _, err := h.conn.Save(t.Context(), "sam", "", integrations.Input{Type: "decypharr", Name: "TorBox mount", Values: adapter.Values{
		"url": h.w.URL, "token": "good", "mount_path": strings.TrimSuffix(first.Root(), "/__all__"), "torbox": "torbox"}}); err != nil {
		t.Fatal(err)
	}
	id := h.add(bunny).ID
	if d := h.look(id, "", false); d.Copy == nil || d.Copy.Service != "Real-Debrid" {
		t.Errorf("%+v %s", d.Copy, d.Note)
	}
	h.w.Set(func(w *fake.World) {
		w.Releases = append(w.Releases, film("2160p.WEB-DL.H265-TWO", "b", true, false))
	})
	h.look(id, "", false) // finds the new one
	if d := h.look(id, hash("b"), true); d.Copy == nil || d.Copy.Service != "TorBox" {
		t.Errorf("%+v %s", d.Copy, d.Note)
	}
}

// A release is tried on each service in turn, in the order they're listed, and never again on one that missed.
func TestTriesEachServiceInTurn(t *testing.T) {
	both, only := film("2160p.WEB-DL.H265-BOTH", "a", false, false), film("1080p.WEB-DL.H265-ONLY", "b", false, false)
	only.AD = true
	h := newHome(t, both, only)
	h.realDebrid(false)
	list, _ := h.conn.Ready(t.Context(), adapter.Mount)
	for _, x := range []struct {
		id string
		in integrations.Input
	}{{list[0].ID, integrations.Input{Values: adapter.Values{"alldebrid": "ad"}}}, {"", integrations.Input{Type: "alldebrid", Values: adapter.Values{"api_key": "good"}}}} {
		if _, err := h.conn.Save(t.Context(), "sam", x.id, x.in); err != nil {
			t.Fatal(err)
		}
	}
	id := h.add(bunny).ID
	d := h.look(id, "", false)
	if d.Copy == nil { // three misses came first
		d = h.look(id, "", false)
	}
	if d.Copy == nil || d.Copy.Service != "AllDebrid" || d.Copy.Hash != hash("b") {
		t.Fatalf("%+v %s", d.Copy, d.Note)
	}
	if len(h.w.Tried) != 2 || len(h.w.TriedAD) != 2 {
		t.Error("asked twice", h.w.Tried, h.w.TriedAD)
	}
	for _, r := range d.Results {
		if r.Hash == hash("a") && (r.Untried != "" || r.Score >= 0) {
			t.Errorf("%+v", r)
		}
	}
}
