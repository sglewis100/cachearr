package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

// torbox changes TorBox's settings.
func (h *home) torbox(v adapter.Values) {
	h.t.Helper()
	list, err := h.conn.Ready(h.t.Context(), adapter.Debrid)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, d := range list {
		if d.Type == "torbox" {
			if _, err := h.conn.Save(h.t.Context(), "sam", d.ID, integrations.Input{Values: v}); err != nil {
				h.t.Fatal(err)
			}
		}
	}
}

func big() []fake.Release {
	return []fake.Release{
		{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-LARGE", Hash: hash("a"), Size: 4e9, Cached: true},
		{Title: "Big.Buck.Bunny.2008.720p.WEB-DL.H264-SMALL", Hash: hash("b"), Size: 1e9, Cached: true},
	}
}

func TestMaxSize(t *testing.T) {
	h := newHome(t, big()...)
	h.torbox(adapter.Values{"max_size": "2"})
	m := h.add(bunny)
	d := h.look(m.ID, "", false)
	if d.Copy == nil || d.Copy.Hash != hash("b") {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	for _, r := range d.Results {
		if r.Hash == hash("a") && !strings.Contains(r.Reason, "over the 2 GB limit set for TorBox") {
			t.Errorf("%+v", r)
		}
	}
	h.torbox(adapter.Values{"max_size": ""})
	if d = h.look(m.ID, "", true); d.Copy.Hash != hash("a") {
		t.Errorf("without a limit: %s %+v", d.Note, d.Copy)
	}
}

// What's too much for TorBox can still come from another service.
func TestMaxSizeIsPerService(t *testing.T) {
	both := big()[:1]
	both[0].RD = true
	h := newHome(t, both...)
	h.torbox(adapter.Values{"max_size": "2"})
	m := h.add(bunny)
	if d := h.look(m.ID, "", false); d.Copy != nil || !strings.Contains(d.Note, "over the limits") {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	h.realDebrid(false)
	if d := h.look(m.ID, "", true); d.Copy == nil || d.Copy.Service != "Real-Debrid" {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
}

func TestDownloadLimit(t *testing.T) {
	h := newHome(t, big()...)
	h.torbox(adapter.Values{"download_limit": "4"})
	m := h.add(bunny)
	if d := h.look(m.ID, "", false); d.Copy == nil || d.Copy.Hash != hash("a") {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	list, _ := h.conn.List(t.Context())
	if err := h.ShowUse(t.Context(), list); err != nil {
		t.Fatal(err)
	}
	shown := ""
	for _, i := range list {
		for _, d := range i.Health.Details {
			shown += d.Label + ": " + d.Value + "\n"
		}
	}
	if !strings.Contains(shown, "Added in the last 30 days: 4.0 GB of 4 GB") {
		t.Error(shown)
	}
	// It's full now, but what's already there can be used again.
	os.Remove(filepath.Join(h.library, folder, "Big Buck Bunny (2008) {tmdb-10378}.mkv"))
	if d := h.look(m.ID, hash("a"), true); d.Copy == nil || d.Copy.Hash != hash("a") {
		t.Errorf("%s %+v", d.Note, d.Copy)
	}
	if err := h.search(t.Context(), request{ID: m.ID, Hash: hash("b"), Actor: "sam", Manual: true}); err != nil {
		t.Fatal(err)
	}
	if d, _ := h.Details(t.Context(), m.ID); d.Copy.Hash != hash("a") {
		t.Error("the limit was passed")
	}
	// Room comes back after 30 days.
	h.Now = func() time.Time { return time.Now().Add(31 * 24 * time.Hour) }
	if d := h.look(m.ID, hash("b"), true); d.Copy.Hash != hash("b") {
		t.Errorf("%s %+v", d.Note, d.Copy)
	}
}

// A service that can't say what it has cached keeps to its limit too, and a miss doesn't count.
func TestDownloadLimitOnRealDebrid(t *testing.T) {
	h := newHome(t,
		film("2160p.WEB-DL.H265-ONE", "a", false, false),
		film("1080p.WEB-DL.H264-TWO", "b", false, true),
		film("1080p.BluRay.H264-THREE", "c", false, true))
	h.realDebrid(true)
	list, _ := h.conn.List(t.Context())
	for _, i := range list {
		if i.Type == "realdebrid" {
			if _, err := h.conn.Save(t.Context(), "sam", i.ID, integrations.Input{Values: adapter.Values{"download_limit": "6"}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	m := h.add(bunny)
	d := h.look(m.ID, "", false)
	if d.Copy == nil || d.Copy.Service != "Real-Debrid" {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	if n, err := h.used(t.Context(), "realdebrid"); n != 5e9 || err != nil {
		t.Error(n, err)
	}
	tried := len(h.w.Tried)
	d = h.look(m.ID, "", true)
	if len(h.w.Tried) != tried {
		t.Error("tried more although the limit is reached")
	}
	over := 0
	for _, r := range d.Results {
		if strings.Contains(r.Reason, "download limit of 6 GB in 30 days set for Real-Debrid") {
			over++
		}
	}
	if over == 0 {
		t.Errorf("%+v", d.Results)
	}
}

func TestUsenetIsOffUntilTurnedOn(t *testing.T) {
	h := newHome(t, posts()...)
	h.dav("50")
	h.torbox(adapter.Values{"usenet": "false"})
	m := h.add(bunny)
	if d := h.look(m.ID, "", false); d.Copy == nil || d.Copy.Hash != hash("c") || h.w.NZBs != 0 {
		t.Fatalf("%+v, %d files", d.Copy, h.w.NZBs)
	}
	h.torbox(adapter.Values{"usenet": "true", "max_size": "1"})
	if d := h.look(m.ID, "", true); d.Copy.Hash != hash("c") || h.w.NZBs != 0 {
		t.Fatalf("too large, yet its file was downloaded: %+v, %d files", d.Copy, h.w.NZBs)
	}
	h.torbox(adapter.Values{"max_size": "200"})
	d := h.look(m.ID, "", true)
	if !strings.HasPrefix(d.Copy.Hash, "nzb:") {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	// Turning it off again leaves what's there alone.
	h.torbox(adapter.Values{"usenet": "false"})
	if d = h.look(m.ID, "", true); !strings.HasPrefix(d.Copy.Hash, "nzb:") {
		t.Errorf("%s %+v", d.Note, d.Copy)
	}
}
