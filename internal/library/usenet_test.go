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

// dav adds a mount of TorBox's own WebDAV.
func (h *home) dav(daily string) {
	h.t.Helper()
	h.w.Dav = filepath.Join(filepath.Dir(h.w.Mount), "dav")
	os.MkdirAll(filepath.Join(h.w.Dav, "something else"), 0o755)
	if _, err := h.conn.Save(h.t.Context(), "sam", "", integrations.Input{Type: "torbox_mount", Values: adapter.Values{"api_key": "good", "mount_path": h.w.Dav, "daily": daily}}); err != nil {
		h.t.Fatal(err)
	}
	h.torbox(adapter.Values{"usenet": "true"})
}

func posts() []fake.Release {
	return []fake.Release{
		{Title: "Big.Buck.Bunny.2008.720p.WEB-DL.H264-OKAY", Hash: hash("c"), Size: 3e8, Cached: true},
		{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-POST", Hash: hash("e"), Size: 2e9, Cached: true, Usenet: true},
		{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-ABSENT", Hash: hash("f"), Size: 2e9, Usenet: true},
	}
}

func TestUsenet(t *testing.T) {
	h := newHome(t, posts()...)
	m := h.add(bunny)
	if d := h.look(m.ID, "", false); d.Copy == nil || d.Copy.Hash != hash("c") || h.w.NZBs != 0 {
		t.Fatalf("without a mount for it, Usenet must not be used: %+v", d.Copy)
	}
	h.dav("50")
	d := h.look(m.ID, "", true)
	if d.Copy == nil || !strings.HasPrefix(d.Copy.Hash, "nzb:") || !strings.Contains(d.Copy.Title, "POST") {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	link := filepath.Join(h.library, folder, "Big Buck Bunny (2008) {tmdb-10378}.mkv")
	if to, _ := os.Readlink(link); !strings.HasPrefix(to, h.w.Dav) {
		t.Error("linked to", to)
	}
	n := h.w.NZBs
	h.look(m.ID, "", true)
	if n != 2 || h.w.NZBs != n || len(h.w.Held) != 1 {
		t.Errorf("%d files downloaded, then %d; added %v", n, h.w.NZBs, h.w.Held)
	}
	theirs, err := h.theirs(t.Context(), d.Copy.Hash)
	if err != nil || theirs != "nzb:own-"+hash("e") {
		t.Error("TorBox's own hash:", theirs, err)
	}
	// Old files are forgotten, but a release that's in use is still known.
	h.Now = func() time.Time { return time.Now().Add(40 * 24 * time.Hour) }
	if err := h.tidyNZBs(t.Context()); err != nil {
		t.Fatal(err)
	}
	if again, _ := h.theirs(t.Context(), d.Copy.Hash); again != theirs {
		t.Error("forgot a release in use")
	}
}

// A cached torrent that's as good saves the indexer the trouble.
func TestUsenetOnlyIfBetter(t *testing.T) {
	list := append(posts(), fake.Release{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-TORRENT", Hash: hash("a"), Size: 2e9, Cached: true})
	h := newHome(t, list...)
	h.dav("50")
	d := h.look(h.add(bunny).ID, "", false)
	if d.Copy == nil || d.Copy.Hash != hash("a") || h.w.NZBs != 0 {
		t.Fatalf("%+v, %d files", d.Copy, h.w.NZBs)
	}
	for _, r := range d.Results {
		if strings.Contains(r.Title, "POST") && (r.Score < 0 || r.Reason != "" || !strings.Contains(r.Points[len(r.Points)-1].Value, "not looked up")) {
			t.Errorf("%+v", r)
		}
	}
}

func TestUsenetDailyLimit(t *testing.T) {
	h := newHome(t, posts()[1:]...)
	h.dav("1")
	d := h.look(h.add(bunny).ID, "", false)
	if h.w.NZBs != 1 {
		t.Error("files downloaded:", h.w.NZBs)
	}
	h.look(d.ID, "", true)
	if h.w.NZBs != 1 {
		t.Error("the limit was passed")
	}
}

// TorBox's WebDAV shows new items late. Something else is linked meanwhile, or it's looked for again.
func TestUsenetShowsUpLate(t *testing.T) {
	h := newHome(t, posts()...)
	h.dav("50")
	h.w.Hide = true
	m := h.add(bunny)
	if d := h.look(m.ID, "", false); d.Copy == nil || d.Copy.Hash != hash("c") {
		t.Fatalf("the torrent should be used meanwhile: %s %+v", d.Note, d.Copy)
	}

	h = newHome(t, posts()[1])
	h.dav("50")
	h.w.Hide = true
	m = h.add(bunny)
	d := h.look(m.ID, "", false)
	if d.Copy != nil || !strings.Contains(d.Note, "takes up to 15 minutes") || d.Next > time.Now().Add(20*time.Minute).Unix() {
		t.Fatalf("%s %+v", d.Note, d.Copy)
	}
	os.MkdirAll(filepath.Join(h.w.Dav, posts()[1].Title), 0o755)
	h.w.Set(func(w *fake.World) { w.Hide = false })
	b := make([]byte, 200<<10)
	copy(b, []byte{0x1a, 0x45, 0xdf, 0xa3})
	os.WriteFile(filepath.Join(h.w.Dav, posts()[1].Title, "x.mkv"), b, 0o644)
	if d = h.look(m.ID, "", false); d.Copy == nil || len(h.w.Held) != 1 {
		t.Fatalf("%s, added %v", d.Note, h.w.Held)
	}

	// If it never shows up, it's given up on in the end.
	h = newHome(t, posts()[1])
	h.dav("50")
	h.w.Hide = true
	m = h.add(bunny)
	h.look(m.ID, "", false)
	h.Now = func() time.Time { return time.Now().Add(time.Hour) }
	if d = h.look(m.ID, "", false); !strings.Contains(d.Note, "didn't work") {
		t.Error(d.Note)
	}
}

func TestUsenetEpisodes(t *testing.T) {
	h := newHome(t, fake.Release{Title: "Open.Show.S01.1080p.WEB-DL.H264-POST", Hash: hash("d"), Size: 6e9, Cached: true, Usenet: true, Files: []string{"Open.Show.S01E01.mkv", "Open.Show.S01E02.mkv", "Open.Show.S01E03.mkv", "Open.Show.S01E04.mkv"}})
	h.dav("50")
	x, err := h.AddShow(t.Context(), "sam", NewShow{TMDB: 777, Profile: "best4k", Get: "first"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.searchShow(t.Context(), showRequest{ID: x.ID, Season: 1}); err != nil {
		t.Fatal(err)
	}
	var n int
	h.db.QueryRow("SELECT COUNT(*) FROM episode_copies WHERE hash LIKE 'nzb:%'").Scan(&n)
	if n != 4 || h.w.NZBs != 1 {
		t.Errorf("%d episodes linked with %d files", n, h.w.NZBs)
	}
}

// onlyDav leaves TorBox's own WebDAV as the only mount, for torrents too, and slow to show new items.
func (h *home) onlyDav() {
	h.t.Helper()
	h.dav("50")
	var dav, other string
	h.db.QueryRow("SELECT id FROM integrations WHERE type='torbox_mount'").Scan(&dav)
	h.db.QueryRow("SELECT id FROM integrations WHERE type='decypharr'").Scan(&other)
	if _, err := h.conn.Save(h.t.Context(), "sam", dav, integrations.Input{Type: "torbox_mount", Values: adapter.Values{"mount_path": h.w.Dav, "daily": "50", "torrents": "true"}}); err != nil {
		h.t.Fatal(err)
	}
	if err := h.conn.Delete(h.t.Context(), "sam", other); err != nil {
		h.t.Fatal(err)
	}
	h.w.Hide = true
}

// While one release is on its way, others aren't added as well: they'd all look missing, one after another.
func TestSlowMountGetsOneRelease(t *testing.T) {
	var list []fake.Release
	for n, group := range []string{"ONE", "TWO", "THREE", "FOUR", "FIVE", "SIX"} {
		list = append(list, fake.Release{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-" + group, Hash: hash(string(rune('1' + n))), Size: 1e9, Cached: true})
	}
	h := newHome(t, list...)
	h.onlyDav()
	m := h.add(bunny)
	for range 3 {
		if d := h.look(m.ID, "", false); d.Copy != nil || !strings.Contains(d.Note, "takes up to 15 minutes") || len(h.w.Added) != 1 {
			t.Fatalf("%s, added %q", d.Note, h.w.Added)
		}
	}
	// Until then only the mount is looked at, and the page can say what's on its way.
	d := h.look(m.ID, "", true)
	if c := d.Coming; c == nil || c.Service != "TorBox" || c.Release != h.w.Added[0] || c.Until-c.Since != 50*60 || d.Next > time.Now().Add(6*time.Minute).Unix() {
		t.Errorf("%+v, next %d", d.Coming, d.Next)
	}
	h.db.Exec("UPDATE movies SET searched_at=5 WHERE id=?", m.ID)
	if d = h.look(m.ID, "", true); d.Searched != 5 || d.Status != "wanted" {
		t.Error("searched again while waiting")
	}
	// A person can still pick another.
	other := hash("6")
	if h.w.Added[0] == list[5].Title {
		other = hash("5")
	}
	if h.look(m.ID, other, true); len(h.w.Added) != 2 {
		t.Errorf("added %q", h.w.Added)
	}
	h.w.Set(func(w *fake.World) { w.Added = w.Added[:1] })
	// One that never shows up makes room for the next.
	h.Now = func() time.Time { return time.Now().Add(time.Hour) }
	if h.look(m.ID, "", false); len(h.w.Added) != 2 {
		t.Errorf("added %q", h.w.Added)
	}
	// Once the mount shows it, it's linked and nothing is on its way any more.
	for _, x := range list {
		if x.Title == h.w.Added[1] {
			dir := filepath.Join(h.w.Dav, x.Title)
			os.MkdirAll(dir, 0o755)
			b := make([]byte, 200<<10)
			copy(b, []byte{0x1a, 0x45, 0xdf, 0xa3})
			os.WriteFile(filepath.Join(dir, "x.mkv"), b, 0o644)
		}
	}
	if d = h.look(m.ID, "", false); d.Copy == nil || d.Coming != nil || len(h.w.Added) != 2 {
		t.Errorf("%s %+v, added %q", d.Note, d.Coming, h.w.Added)
	}
}

func TestSlowMountGetsOneReleaseAnEpisode(t *testing.T) {
	var list []fake.Release
	for n, x := range []string{"E01.1080p.WEB-DL.H264-ONE", "E01.1080p.WEB-DL.H264-TWO", "E02.1080p.WEB-DL.H264-ONE", "E02.1080p.WEB-DL.H264-TWO"} {
		list = append(list, fake.Release{Title: "Open.Show.S01" + x, Hash: hash(string(rune('1' + n))), Size: 1e9, Cached: true, Files: []string{"Open.Show.S01" + x[:3] + ".mkv"}})
	}
	h := newHome(t, list...)
	h.onlyDav()
	x, err := h.AddShow(t.Context(), "sam", NewShow{TMDB: 777, Profile: "best4k", Get: "first"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := h.searchShow(t.Context(), showRequest{ID: x.ID, Season: 1}); err != nil {
			t.Log(err)
		}
		if len(h.w.Added) != 2 || h.w.Added[0][:16] == h.w.Added[1][:16] {
			t.Fatalf("added %q", h.w.Added)
		}
	}
	d, err := h.ShowDetails(t.Context(), x.ID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, season := range d.Seasons {
		for _, e := range season.Episodes {
			if e.Coming != nil && strings.Contains(e.Coming.Release, fmt.Sprintf("S%02dE%02d", e.Season, e.Number)) {
				n++
			}
		}
	}
	if n != 2 {
		var rows int
		h.db.QueryRow("SELECT COUNT(*) FROM coming").Scan(&rows)
		t.Errorf("%d episodes wait for something, %d stored", n, rows)
	}
}
