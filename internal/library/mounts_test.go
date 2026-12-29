package library

import (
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

// own adds a second Decypharr for Real-Debrid only, while the first one still lists it too.
func (h *home) own(w *fake.World, srv string) string {
	h.t.Helper()
	x, err := h.conn.Save(h.t.Context(), "sam", "", integrations.Input{Type: "decypharr", Name: "Own Decypharr", Values: adapter.Values{"url": srv, "token": "good", "mount_path": w.Mount, "torbox": "", "realdebrid": "rd"}})
	if err != nil {
		h.t.Fatal(err)
	}
	return x.ID
}

func (h *home) second(releases ...fake.Release) (*fake.World, string) {
	h.t.Helper()
	w := &fake.World{Mount: filepath.Join(h.t.TempDir(), "rd"), Releases: releases, Down: map[string]bool{}}
	os.MkdirAll(filepath.Join(w.Mount, "__all__", "something else"), 0o755)
	return w, serve(h.t, w)
}

func (h *home) spread(service string) Spread {
	h.t.Helper()
	list, err := h.Spread(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, x := range list {
		if x.Service == service {
			return x
		}
	}
	h.t.Fatal("no " + service)
	return Spread{}
}

// Giving a service its own mount moves its backups there, and then gets the linked release itself as the backup.
func TestServiceGetsItsOwnMount(t *testing.T) {
	main, spare := film("2160p.WEB-DL.H265-MAIN", "a", true, true), film("1080p.WEB-DL.H264-SPARE", "b", false, true)
	h := newHome(t, main, spare)
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.fill()
	old := h.details(id).Backups[0].target
	if x := h.spread("Real-Debrid"); len(x.With) != 1 || x.With[0] != "TorBox" || x.Files != 1 || x.Waiting != 0 {
		t.Fatalf("%+v", x)
	}
	w, srv := h.second(main, spare)
	w.Fill(spare) // it was in the account already
	h.own(w, srv)
	if x := h.spread("Real-Debrid"); x.Mount != "Own Decypharr" || len(x.With) != 0 || len(x.Also) != 1 || x.Waiting != 1 {
		t.Fatalf("%+v", x)
	}
	h.round()
	d := h.details(id)
	if len(d.Backups) != 1 || !strings.HasPrefix(d.Backups[0].target, w.Mount) || filepath.Base(d.Backups[0].target) != filepath.Base(old) || d.Backups[0].hash != hash("b") || d.Copy.Hash != hash("a") {
		t.Fatalf("%+v", d.Backups)
	}
	if x := h.spread("Real-Debrid"); x.Waiting != 0 || len(w.Tried) != 0 {
		t.Errorf("%+v %v", x, w.Tried)
	}
	h.fill()
	d = h.details(id)
	if len(d.Backups) != 1 || !d.Backups[0].Same || !strings.HasPrefix(d.Backups[0].target, w.Mount) || !slices.Contains(h.titleEvents(id), "movie.backup_upgraded") {
		t.Fatalf("%+v", d.Backups)
	}
	h.fill()
	if len(w.Tried) != 1 {
		t.Error("tried again", w.Tried)
	}
}

// When Real-Debrid doesn't have the linked release, the different backup stays, and that's asked only once.
func TestSameReleaseNotThere(t *testing.T) {
	main, spare := film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-SPARE", "b", false, true)
	h := newHome(t, main, spare)
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.fill()
	w, srv := h.second(main, spare)
	w.Fill(spare)
	h.own(w, srv)
	h.round()
	for range 3 {
		h.later(48 * time.Hour)
		h.fill()
	}
	if d := h.details(id); len(d.Backups) != 1 || d.Backups[0].hash != hash("b") || len(w.Tried) != 1 {
		t.Errorf("%+v %v", d.Backups, w.Tried)
	}
}

// If the first Decypharr forgets the service before the new one has loaded, nothing counts as broken.
func TestOldMountEmptiedFirst(t *testing.T) {
	main, spare := film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-SPARE", "b", false, true)
	h := newHome(t, main, spare)
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.fill()
	w, srv := h.second(main, spare)
	h.own(w, srv)
	os.RemoveAll(h.folderOf(spare.Title))
	h.twice()
	d := h.details(id)
	if len(d.Backups) != 1 || d.Backups[0].health != "" || h.health().Trouble == "" {
		t.Fatalf("%+v %q", d.Backups, h.health().Trouble)
	}
	w.Fill(spare)
	h.later(11 * time.Minute)
	h.round()
	if d = h.details(id); len(d.Backups) != 1 || !strings.HasPrefix(d.Backups[0].target, w.Mount) || h.health().Trouble != "" {
		t.Fatalf("%+v %q", d.Backups, h.health().Trouble)
	}

	// Back to one mount, where it never turns up: after a while a new one is looked for.
	list, _ := h.conn.Ready(t.Context(), adapter.Mount)
	for _, m := range list {
		if m.Name == "Own Decypharr" {
			if err := h.conn.Delete(t.Context(), "sam", m.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	os.RemoveAll(w.Mount)
	h.w.Set(func(w *fake.World) { w.Tried = nil })
	h.round()
	if d = h.details(id); len(d.Backups) != 1 {
		t.Fatal("given up too soon")
	}
	h.later(61 * time.Minute)
	h.round()
	if d = h.details(id); len(d.Backups) != 0 {
		t.Fatalf("%+v", d.Backups)
	}
	h.fill()
	if d = h.details(id); len(d.Backups) != 1 || !strings.HasPrefix(d.Backups[0].target, h.w.Mount) {
		t.Errorf("%+v", d.Backups)
	}
}

// Linked files move too, with their links.
func TestLinkedFilesFollow(t *testing.T) {
	all := episodeFiles(1, 1, 2, 3, 4)
	good := pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", false, all...)
	good.RD = true
	one := film("1080p.WEB-DL.H265-ONE", "b", false, true)
	h := newHome(t, good, one)
	h.realDebrid(false)
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	id := h.add(bunny).ID
	h.look(id, "", false)
	w, srv := h.second(good, one)
	w.Fill(good)
	w.Fill(one)
	h.own(w, srv)
	h.round()
	for n := 1; n <= 4; n++ {
		if got := h.link(d.ID, 1, n); !strings.HasPrefix(got, w.Mount) {
			t.Error(n, got)
		}
	}
	if got, _ := os.Readlink(filepath.Join(h.library, folder, "Big Buck Bunny (2008) {tmdb-10378}.mkv")); !strings.HasPrefix(got, w.Mount) {
		t.Error(got)
	}
	if h.see(d.ID).states(1) != "rrrr" || h.details(id).Copy.Health != "" || len(w.Tried) != 0 {
		t.Error(h.see(d.ID).states(1), w.Tried)
	}
}

// One Decypharr that's restarting doesn't stop the checks of what's in the other.
func TestOneMountDown(t *testing.T) {
	main, only := film("1080p.WEB-DL.H264-MAIN", "a", true, false), pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "b", false, episodeFiles(1, 1, 2, 3, 4)...)
	only.RD = true
	h := newHome(t, main, only)
	w := h.apart(only)
	id := h.add(bunny).ID
	h.look(id, "", false)
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	if h.see(d.ID).states(1) != "rrrr" {
		t.Fatal(h.see(d.ID).states(1))
	}
	os.Rename(filepath.Join(w.Mount, "__all__"), filepath.Join(w.Mount, "away"))
	h.lose(main.Title)
	h.twice()
	if h.details(id).Copy.Health != broken || h.see(d.ID).season(1).Episodes[0].Copy.Health != "" || !strings.Contains(h.health().Trouble, "Second Decypharr") {
		t.Errorf("%q %q", h.details(id).Copy.Health, h.health().Trouble)
	}
}

// A Decypharr goes on listing what was on a service that's been taken out of it. That's no use to the others.
func TestLeftoversAreIgnored(t *testing.T) {
	main := film("2160p.WEB-DL.H265-MAIN", "a", true, true)
	for _, folder := range []bool{false, true} { // by its service's name, or by the service's folder
		h := newHome(t, main)
		h.w.Fill(main)
		if folder {
			os.MkdirAll(filepath.Join(h.w.Mount, "torbox"), 0o755)
		} else {
			h.w.Set(func(w *fake.World) { w.On = map[string]string{main.Title: "rd"} })
		}
		list, err := h.conn.Ready(t.Context(), adapter.Mount)
		if err != nil {
			t.Fatal(err)
		}
		m := list[0].Service.(adapter.Mounter)
		if dir, err := m.Find(t.Context(), hash("a"), main.Title, true); dir != "" || err != nil {
			t.Error(folder, dir, err)
		}
		if folder {
			os.Symlink(h.folderOf(main.Title), filepath.Join(h.w.Mount, "torbox", main.Title))
		} else {
			h.w.Set(func(w *fake.World) { w.On[main.Title] = "torbox" })
		}
		if dir, err := m.Find(t.Context(), hash("a"), main.Title, true); dir == "" || err != nil {
			t.Error(folder, dir, err)
		}
	}
}

// A service that refuses some releases may still have another, so the search goes on.
func TestRefusalsDontEndTheSearch(t *testing.T) {
	list := []fake.Release{film("2160p.WEB-DL.H265-MAIN", "a", true, false)}
	for _, n := range []string{"b", "c", "d", "e", "f"} {
		x := film("1080p.WEB-DL.H264-NO"+n, n, false, true)
		x.RDError = "infringing_file: copyright"
		list = append(list, x)
	}
	list = append(list, film("480p.WEB-DL.H264-LAST", "9", false, true))
	h := newHome(t, list...)
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, hash("a"), true)
	for range 2 {
		h.fill()
		h.later(61 * time.Minute)
	}
	if d := h.details(id); len(d.Backups) != 1 || d.Backups[0].hash != hash("9") {
		t.Errorf("%+v %v", d.Backups, h.w.Tried)
	}
}

// Backups found today don't use up the day's reads, and one broken file has the rest of its release read next.
func TestPackIsNoticedEarly(t *testing.T) {
	all := episodeFiles(1, 1, 2, 3, 4)
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, all...))
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	for n := range 80 { // as many as were found in a day
		if _, err := h.db.Exec("INSERT INTO backups(title_id,season,number,service_id,service,hash,title,target,size,score,points,added,ok_at,looked_at,check_at) VALUES(?,1,?,'x','Other',?,'t',?,1,1,'[]',1,?,?,?)",
			d.ID, 100+n, hash("7"), h.folderOf("something else"), h.Now().Unix(), h.Now().Unix(), h.Now().AddDate(1, 0, 0).Unix()); err != nil {
			t.Fatal(err)
		}
	}
	h.db.Exec("UPDATE episode_copies SET check_at=0 WHERE number=1")
	h.db.Exec("UPDATE episode_copies SET check_at=? WHERE number>1", h.Now().AddDate(0, 0, 20).Unix())
	for _, f := range all {
		os.WriteFile(filepath.Join(h.folderOf("Open.Show.S01.1080p.WEB-DL.H264-GOOD"), f), make([]byte, 1<<17), 0o644)
	}
	h.round()
	h.later(11 * time.Minute)
	h.round()
	bad := 0
	for _, e := range h.see(d.ID).season(1).Episodes {
		if e.Copy != nil && e.Copy.Health != "" {
			bad++
		}
	}
	if bad != 4 {
		t.Error(bad, "of 4 noticed")
	}
}

// With a working backup at hand, a broken file is replaced right away, unless so much fails that it's an outage.
func TestReplacedWithoutWaiting(t *testing.T) {
	main, other, spare := film("2160p.WEB-DL.H265-MAIN", "a", true, false), pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "b", true, episodeFiles(1, 1, 2, 3, 4)...), film("1080p.WEB-DL.H264-SPARE", "c", false, true)
	for _, outage := range []bool{false, true} {
		h := newHome(t, main, other, spare)
		h.realDebrid(false)
		id := h.add(bunny).ID
		h.look(id, "", false)
		d := h.addShow("first")
		h.hunt(d.ID, 1, 0, "")
		h.fill()
		junk := make([]byte, 1<<17)
		os.WriteFile(filepath.Join(h.folderOf(main.Title), main.Title+".mkv"), junk, 0o644)
		if outage {
			for _, f := range other.Files {
				os.WriteFile(filepath.Join(h.folderOf(other.Title), f), junk, 0o644)
			}
		}
		h.db.Exec("UPDATE copies SET check_at=0")
		h.round()
		if got := h.details(id).Copy.Health; !outage && got != broken || outage && got == broken {
			t.Errorf("outage %v: %q", outage, got)
		}
		if n := h.queued(jobSearch); !outage && n == 0 {
			t.Error("nothing queued")
		}
	}
}
