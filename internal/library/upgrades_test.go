package library

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/release"
)

// improveNow runs one round a day after the last change.
func (h *home) improveNow() {
	h.t.Helper()
	h.later(25 * time.Hour)
	if err := h.upgradeRound(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) watched(list ...map[string]any) {
	h.w.Set(func(w *fake.World) { w.Watching = list })
}

func (h *home) offer(list ...fake.Release) {
	h.w.Set(func(w *fake.World) { w.Releases = append(w.Releases, list...) })
}

func TestMovieIsUpgraded(t *testing.T) {
	h := newHome(t, film("720p.HDTV.H264-OLD", "a", true, false))
	h.Fresh = 0
	id := h.add(bunny).ID
	h.look(id, "", false)
	if l, _ := h.List(t.Context()); !l[0].File.Better || !h.details(id).Better || h.health().Upgrades.Files != 1 || h.health().Upgrades.Due != 0 {
		t.Error("it doesn't show as improvable")
	}
	h.improveNow()
	if d := h.details(id); d.Copy.Hash != hash("a") || d.Note != "" || d.Status != "available" {
		t.Fatalf("%+v %q", d.Copy, d.Note)
	}
	h.offer(film("720p.WEBRip.H264-BIT", "b", true, false), film("2160p.WEB-DL.HDR.Atmos.H265-GREAT", "c", true, false))

	h.watched(map[string]any{"media_type": "movie", "media_item_id": "10378", "media_title": "Another name", "user_id": "1", "profile_id": "2"})
	h.improveNow()
	if h.details(id).Copy.Hash != hash("a") {
		t.Fatal("swapped while it was playing")
	}
	if d := h.look(id, "", true); d.Copy.Hash != hash("a") || !strings.Contains(d.Note, "being played") || d.Status != "available" {
		t.Errorf("%+v %q", d.Copy, d.Note)
	}
	h.watched(map[string]any{"media_type": "movie", "media_item_id": "99", "media_title": "Another film", "user_id": "1", "profile_id": "2"})
	h.w.Set(func(w *fake.World) { w.Down["silo"] = true })
	h.improveNow()
	if h.details(id).Copy.Hash != hash("a") || !strings.HasPrefix(h.health().Upgrades.Trouble, "Can't tell") {
		t.Fatalf("nobody could tell whether it was playing: %+v", h.health().Upgrades)
	}
	h.w.Set(func(w *fake.World) { w.Down["silo"] = false })
	h.improveNow()
	d := h.details(id)
	if d.Copy.Hash != hash("c") || d.Better || !slices.ContainsFunc(h.titleEvents(id), func(a string) bool { return a == "movie.upgraded" }) {
		t.Fatalf("%+v %v", d.Copy, h.titleEvents(id))
	}
	if u := h.health().Upgrades; u.Files != 0 || u.Done != 1 {
		t.Errorf("%+v", u)
	}
}

func (h *home) titleEvents(id string) (out []string) {
	rows, _ := h.db.Query("SELECT action FROM events WHERE ref=? ORDER BY id", id)
	defer rows.Close()
	for rows.Next() {
		var a string
		rows.Scan(&a)
		out = append(out, a)
	}
	return
}

func TestLeftAlone(t *testing.T) {
	great := film("2160p.WEB-DL.HDR.Atmos.H265-GREAT", "c", true, false)
	h := newHome(t, film("720p.HDTV.H264-OLD", "a", true, false))
	h.Fresh = 0
	id := h.add(bunny).ID
	h.look(id, hash("a"), true)
	h.look(id, "", true)
	h.look(id, hash("a"), true)
	h.offer(great)
	h.improveNow()
	if h.details(id).Copy.Hash != hash("a") {
		t.Error("replaced a file that was chosen by hand")
	}
	h.db.Exec("UPDATE copies SET manual=0")
	set, _ := h.healthSettings(t.Context())
	set.Upgrades = "off"
	if _, err := h.SaveHealthSettings(t.Context(), "sam", set); err != nil {
		t.Fatal(err)
	}
	h.improveNow()
	if h.details(id).Copy.Hash != hash("a") {
		t.Error("they're turned off")
	}
	// A file that can't be read is for the health checks. It could be the mount.
	// Past the cut-off, a title stays as it is, and it's counted from when it was added at the earliest.
	set.Upgrades, set.UpgradeDays = "on", 1
	h.SaveHealthSettings(t.Context(), "sam", set)
	h.improveNow()
	if u := h.health().Upgrades; h.details(id).Copy.Hash != hash("a") || u.Files != 1 || u.Waiting != 0 {
		t.Errorf("past the cut-off: %+v", u)
	}
	set.UpgradeDays = 0
	h.SaveHealthSettings(t.Context(), "sam", set)
	h.lose("Big.Buck.Bunny.2008.720p.HDTV.H264-OLD")
	h.improveNow()
	if h.details(id).Copy.Hash != hash("a") {
		t.Error("replaced an unreadable file as if it were an upgrade")
	}
	p := release.BuiltIn()[0]
	if improvable(p.Target, p, 7) || !improvable(p.Target-1, p, 7) || improvable(94, release.Profile{Base: "best4k", Target: 95}, 7) {
		t.Error("wrong limits")
	}
}

func TestUpgradesSlowDown(t *testing.T) {
	h := newHome(t, film("720p.HDTV.H264-OLD", "a", true, false))
	h.Fresh = 0
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.later(25 * time.Hour)
	for _, days := range []int64{1, 2, 4, 7, 14, 30, 30} {
		if err := h.upgradeRound(t.Context()); err != nil {
			t.Fatal(err)
		}
		var next int64
		h.db.QueryRow("SELECT next_at FROM upgrade_searches WHERE title_id=?", id).Scan(&next)
		if got := next - h.Now().Unix(); got < days*86400-5 || got > days*86400+5 {
			t.Fatal(days, got/3600)
		}
		h.later(time.Duration(days)*24*time.Hour + time.Minute)
	}
}

func TestShowIsUpgraded(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.720p.HDTV.H264-OLD", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	h.Fresh = 0
	p := release.BuiltIn()[0]
	p.Target = 75 // these files are too small for more
	if _, err := h.SaveProfile(t.Context(), "sam", p.ID, p); err != nil {
		t.Fatal(err)
	}
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	note := h.see(d.ID).season(1).Note
	h.improveNow()
	if got := h.see(d.ID).season(1); got.Note != note || got.Working != -1 || got.Episodes[0].Note != "" {
		t.Errorf("%q %d %q", got.Note, got.Working, got.Episodes[0].Note)
	}
	h.offer(pack("Open.Show.S01.2160p.WEB-DL.HDR.Atmos.H265-GREAT", "b", true, episodeFiles(1, 1, 2, 3, 4)...))
	h.watched(map[string]any{"media_type": "episode", "series_title": "Open Show", "season_number": 1, "episode_number": 2})
	h.later(48 * time.Hour)
	h.improveNow()
	d = h.see(d.ID)
	for _, e := range d.season(1).Episodes {
		if want := map[bool]string{true: hash("a"), false: hash("b")}[e.Number == 2]; e.Copy.Hash != want {
			t.Errorf("%d %+v", e.Number, e.Copy)
		}
	}
	h.watched()
	h.improveNow()
	if d = h.see(d.ID); d.season(1).Episodes[1].Copy.Hash != hash("b") || d.season(1).Episodes[1].Better {
		t.Errorf("%+v", d.season(1).Episodes[1].Copy)
	}
	if l, _ := h.Shows(t.Context()); l[0].Better != 0 || !slices.Contains(h.titleEvents(d.ID), "show.upgraded") {
		t.Error(l[0].Better, h.titleEvents(d.ID))
	}
}

// What a person reports as wrong never comes back to that title by itself.
func TestWrongForGood(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-WRONG", "a", true, false), film("720p.HDTV.H264-RIGHT", "b", true, false))
	h.Fresh = 0
	id := h.add(bunny).ID
	h.look(id, "", false)
	if err := h.search(t.Context(), request{ID: id, Actor: "sam", Manual: true, Fix: wrong}); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		h.later(200 * 24 * time.Hour)
		h.improveNow()
	}
	if d := h.look(id, "", true); d.Copy.Hash != hash("b") {
		t.Fatalf("%+v", d.Copy)
	}
	x := h.health().Avoided
	if len(x) != 1 || !x[0].Wrong || !strings.Contains(x[0].Reason, "Big Buck Bunny") {
		t.Fatalf("%+v", x)
	}
	if d := h.look(id, hash("a"), true); d.Copy.Hash != hash("a") || len(h.health().Avoided) != 0 {
		t.Errorf("a person's own pick counts: %+v", d.Copy)
	}

	// A season release with one wrong episode is still fine for the others.
	h = newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-PACK", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Episode: 2, Actor: "sam", Fix: wrong}); err != nil {
		t.Fatal(err)
	}
	h.offer(pack("Open.Show.S01E02.720p.WEB-DL.H264-ONE", "b", true))
	h.later(48 * time.Hour)
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Repair: true}); err != nil {
		t.Fatal(err)
	}
	for _, e := range h.see(d.ID).season(1).Episodes {
		if want := map[bool]string{true: hash("b"), false: hash("a")}[e.Number == 2]; e.Copy.Hash != want || e.Copy.Health != "" {
			t.Errorf("%d %+v", e.Number, e.Copy)
		}
	}
}

// With one Decypharr for several services, a release that's there as a backup keeps its real service.
func TestBackupBecomesTheUpgrade(t *testing.T) {
	better := film("1080p.WEB-DL.H265-SPARE", "b", false, true)
	h := newHome(t, film("480p.WEB-DL.H264-OLD", "a", true, false), better)
	h.Fresh = 0
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, hash("a"), true)
	h.db.Exec("UPDATE copies SET manual=0")
	h.fill()
	if len(h.details(id).Backups) != 1 {
		t.Fatal("no backup")
	}
	h.w.Set(func(w *fake.World) { w.Releases[1].Cached = true }) // TorBox has it by now as well
	h.improveNow()
	d := h.details(id)
	if d.Copy.Hash != hash("b") || d.Copy.Service != "Real-Debrid" || len(d.Backups) != 1 || d.Backups[0].hash != hash("a") {
		t.Errorf("%+v %+v", d.Copy, d.Backups)
	}
}

func TestNeedsAServerThatCanTell(t *testing.T) {
	h := newHome(t, film("720p.HDTV.H264-OLD", "a", true, false))
	h.Fresh = 0
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.offer(film("2160p.WEB-DL.HDR.Atmos.H265-GREAT", "c", true, false))
	list, _ := h.conn.Ready(t.Context(), adapter.MediaServer)
	for _, x := range list {
		if err := h.conn.Delete(t.Context(), "sam", x.ID); err != nil {
			t.Fatal(err)
		}
	}
	h.improveNow()
	var stop *Stop
	if h.details(id).Copy.Hash != hash("a") || !strings.Contains(h.health().Upgrades.Trouble, "need a media server") || !errors.As(h.LookForUpgrades(t.Context()), &stop) {
		t.Errorf("%+v", h.health().Upgrades)
	}
	if h.look(id, "", true).Copy.Hash != hash("c") { // but a person can always ask
		t.Error("a person's search has to work")
	}
}

// A poor backup gives way to a better one on the same service, but only once that one was read.
func TestBackupIsUpgraded(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.HDR.Atmos.H265-MAIN", "a", true, false), film("720p.HDTV.H264-LOW", "b", false, true))
	h.Fresh = 0
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.fill()
	spare := func() string {
		t.Helper()
		d := h.details(id)
		if len(d.Backups) != 1 || d.Backups[0].Service != "Real-Debrid" || d.Copy.Hash != hash("a") {
			t.Fatalf("%+v %+v", d.Copy, d.Backups)
		}
		return d.Backups[0].hash
	}
	if u := h.health().Upgrades; spare() != hash("b") || u.Spares != 1 || u.Files != 0 {
		t.Fatalf("%+v", u)
	}
	h.improveNow() // nothing better yet
	if spare() != hash("b") {
		t.Fatal("changed for nothing")
	}
	h.offer(film("2160p.WEB-DL.HDR.Atmos.H265-SPARE", "c", false, true))
	h.w.Set(func(w *fake.World) { w.Down["decypharr"] = true })
	h.improveNow()
	if spare() != hash("b") {
		t.Fatal("dropped the old one before there was a better one")
	}
	h.w.Set(func(w *fake.World) { w.Down["decypharr"] = false; w.Down["silo"] = true }) // nobody plays backups, so that's no reason to wait
	h.improveNow()
	if u := h.health().Upgrades; spare() != hash("c") || u.Spares != 0 || u.Done != 1 || !slices.Contains(h.titleEvents(id), "movie.backup_upgraded") {
		t.Errorf("%+v %v", u, h.titleEvents(id))
	}
}

func TestSeasonBackupsAreUpgraded(t *testing.T) {
	all := episodeFiles(1, 1, 2, 3, 4)
	low := pack("Open.Show.S01.720p.HDTV.H264-LOW", "b", false, all...)
	low.RD = true
	h := newHome(t, pack("Open.Show.S01.2160p.WEB-DL.HDR.Atmos.H265-MAIN", "a", true, all...), low)
	h.Fresh = 0
	h.realDebrid(false)
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	h.fill()
	best := pack("Open.Show.S01.2160p.WEB-DL.HDR.Atmos.H265-SPARE", "c", false, all...)
	best.RD = true
	h.offer(best)
	for range 3 {
		h.later(48 * time.Hour)
		h.improveNow()
	}
	list, err := h.backups(t.Context(), "b.title_id=?", d.ID)
	if err != nil || len(list) != 4 {
		t.Fatal(len(list), err)
	}
	for _, b := range list {
		if b.hash != hash("c") {
			t.Errorf("%+v", b)
		}
	}
}

// Asking again and again doesn't push back what's already waiting.
func TestAskingKeepsTheOrder(t *testing.T) {
	h := newHome(t, film("720p.HDTV.H264-OLD", "a", true, false))
	h.look(h.add(bunny).ID, "", false)
	next := func() (n int64) {
		h.db.QueryRow("SELECT next_at FROM upgrade_searches").Scan(&n)
		return
	}
	if err := h.LookForUpgrades(t.Context()); err != nil {
		t.Fatal(err)
	}
	first := next()
	h.later(time.Hour)
	if err := h.LookForUpgrades(t.Context()); err != nil || first == 0 || next() != first {
		t.Error(err, first, next())
	}
}

func TestListCountsSpecialsApart(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-PACK", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	h.db.Exec("UPDATE episodes SET wanted=1, aside=0, air_at=1 WHERE show_id=? AND season=0", d.ID)
	var specials int
	h.db.QueryRow("SELECT COUNT(*) FROM episodes WHERE season=0").Scan(&specials)
	l, err := h.Shows(t.Context())
	if err != nil || specials == 0 || l[0].Ready != 4 || l[0].SpecialsReady != 0 || l[0].SpecialsMissing != specials {
		t.Errorf("%v %d %+v", err, specials, l[0])
	}
}

func TestTitleLogos(t *testing.T) {
	h := newHome(t)
	if m := h.add(bunny); m.Info.Logo != "logo.png" { // the English one, and not a drawing
		t.Errorf("%q", m.Info.Logo)
	}
	if d := h.addShow("first"); d.Info.Logo != "logo.png" {
		t.Errorf("%q", d.Info.Logo)
	}
}

// A release chosen by hand waits too, unless the person says to replace the file anyway.
func TestChosenReleaseWaits(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-OTHER", "b", true, false))
	h.Fresh = 0
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.watched(map[string]any{"media_type": "movie", "media_item_id": "10378", "media_title": "Another name", "user_id": "1", "profile_id": "2"})
	if on, err := h.NowPlaying(t.Context()); err != nil || len(on) != 1 || len(on[0].Items) != 1 || on[0].Items[0].Movie != id {
		t.Errorf("%+v %v", on, err)
	}
	if err := h.Search(t.Context(), "sam", id, hash("b"), false); !IsPlaying(err) {
		t.Errorf("chosen: %v", err)
	}
	if d := h.look(id, hash("b"), true); d.Copy.Hash != hash("a") || !strings.Contains(d.Note, "being played") {
		t.Errorf("started in the meantime: %+v %q", d.Copy, d.Note)
	}
	if err := h.Search(t.Context(), "sam", id, hash("b"), true); err != nil {
		t.Error(err)
	}
	if err := h.search(t.Context(), request{ID: id, Hash: hash("b"), Anyway: true, Actor: "sam", Manual: true}); err != nil || h.details(id).Copy.Hash != hash("b") {
		t.Errorf("anyway: %v %+v", err, h.details(id).Copy)
	}
	h.w.Set(func(w *fake.World) { w.Down["silo"] = true })
	if on, err := h.NowPlaying(t.Context()); err != nil || !strings.HasPrefix(on[0].Trouble, "Can't tell") {
		t.Errorf("%+v %v", on, err)
	}
	if err := h.Search(t.Context(), "sam", id, hash("a"), false); err != nil {
		t.Errorf("a person may choose when nobody can tell: %v", err)
	}
}

func TestChosenSeasonWaits(t *testing.T) {
	all := episodeFiles(1, 1, 2, 3, 4)
	h := newHome(t, pack("Open.Show.S01.2160p.WEB-DL.H265-MAIN", "a", true, all...), pack("Open.Show.S01.1080p.WEB-DL.H264-OTHER", "b", true, all...))
	h.Fresh = 0
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	h.watched(map[string]any{"media_type": "episode", "series_title": "Open Show", "season_number": 1, "episode_number": 2})
	if on, err := h.NowPlaying(t.Context()); err != nil || len(on) != 1 || len(on[0].Items) != 1 || on[0].Items[0].Show != d.ID {
		t.Errorf("%+v %v", on, err)
	}
	for number, held := range map[int]bool{0: true, 1: false, 2: true} {
		if err := h.SearchShow(t.Context(), "sam", d.ID, 1, number, hash("b"), false); IsPlaying(err) != held || !held && err != nil {
			t.Errorf("%d: %v", number, err)
		}
	}
	h.hunt(d.ID, 1, 0, hash("b")) // one started in the meantime
	for _, e := range h.see(d.ID).season(1).Episodes {
		if want := map[bool]string{true: hash("a"), false: hash("b")}[e.Number == 2]; e.Copy.Hash != want {
			t.Errorf("%d %+v", e.Number, e.Copy)
		}
	}
}

// A browser that closes may never say that it stopped, and Emby then lists it for good.
func TestStuckPlaybackEnds(t *testing.T) {
	now := time.Now()
	s := &Service{Now: func() time.Time { return now }}
	see := func(at int64, paused bool) int {
		on := []OnServer{{id: "e", list: []adapter.Playing{{Title: "Sintel", Session: "1", Position: at, Paused: paused}}}, {id: "p", list: []adapter.Playing{{Title: "Sintel"}}}}
		s.dropStuck(on)
		if len(on[1].list) != 1 {
			t.Error("a server that says no positions is believed")
		}
		return len(on[0].list)
	}
	for n, x := range []struct {
		after  time.Duration
		at     int64
		paused bool
		want   int
	}{{0, 5, false, 1}, {9 * time.Minute, 5, false, 1}, {time.Minute, 5, false, 0}, {time.Minute, 5, false, 0}, {time.Minute, 6, false, 1}, {time.Hour, 6, true, 1}, {time.Hour, 6, false, 1}, {9 * time.Minute, 6, false, 1}} {
		now = now.Add(x.after)
		if got := see(x.at, x.paused); got != x.want {
			t.Errorf("step %d: %d", n, got)
		}
	}
	now = now.Add(2 * time.Minute)
	s.dropStuck([]OnServer{{id: "e", Trouble: "down"}})
	if see(6, false) != 0 {
		t.Error("an outage started the wait over")
	}
}
