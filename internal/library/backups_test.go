package library

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/events"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
)

func (h *home) fill() {
	h.t.Helper()
	if err := h.fillBackups(h.t.Context()); err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) details(id string) *Details {
	h.t.Helper()
	d, err := h.Details(h.t.Context(), id)
	if err != nil {
		h.t.Fatal(err)
	}
	return d
}

func (h *home) choose(backups string) {
	h.t.Helper()
	if _, err := h.SaveHealthSettings(h.t.Context(), "sam", HealthSettings{Check: true, Days: 30, Repair: true, Backups: backups}); err != nil {
		h.t.Fatal(err)
	}
}

// twice finds a failure, waits, and finds it again.
func (h *home) twice() {
	h.t.Helper()
	h.round()
	h.later(11 * time.Minute)
	h.round()
}

func serve(t *testing.T, w *fake.World) string {
	srv := httptest.NewServer(w.Handler())
	t.Cleanup(srv.Close)
	return srv.URL
}

// apart gives Real-Debrid a Decypharr of its own, with its own mount.
func (h *home) apart(releases ...fake.Release) *fake.World {
	h.t.Helper()
	w := &fake.World{Mount: filepath.Join(h.t.TempDir(), "rd"), Releases: releases, Down: map[string]bool{}}
	os.MkdirAll(filepath.Join(w.Mount, "__all__", "something else"), 0o755)
	srv := serve(h.t, w)
	for _, in := range []integrations.Input{
		{Type: "decypharr", Name: "Second Decypharr", Values: adapter.Values{"url": srv, "token": "good", "mount_path": w.Mount, "torbox": "", "realdebrid": "rd"}},
		{Type: "realdebrid", Values: adapter.Values{"api_key": "good"}}} {
		if _, err := h.conn.Save(h.t.Context(), "sam", "", in); err != nil {
			h.t.Fatal(err)
		}
	}
	return w
}

// The milestone's goal: a broken file recovers from its backup, without a search.
func TestBackupTakesOver(t *testing.T) {
	h := newHome(t,
		film("2160p.WEB-DL.H265-MAIN", "a", true, true),
		film("1080p.WEB-DL.H264-SPARE", "b", false, true),
		film("720p.WEB-DL.H264-LOW", "c", true, false))
	h.realDebrid(false)
	id := h.add(bunny).ID
	if d := h.look(id, "", false); d.Copy.Hash != hash("a") || d.Copy.Service != "TorBox" || len(d.Backups) != 0 {
		t.Fatalf("%+v", d.Copy)
	}
	h.fill()
	d := h.details(id)
	// Both services share one mount, where the main release has only one path.
	if len(d.Backups) != 1 || d.Backups[0].hash != hash("b") || d.Backups[0].Service != "Real-Debrid" || d.Backups[0].Same || slices.Contains(h.w.Tried, "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-MAIN") {
		t.Fatalf("%+v %v", d.Backups, h.w.Tried)
	}
	if d.Copy.Hash != hash("a") || d.Note != "" || d.History[0].Action != "movie.backup" {
		t.Errorf("%+v %q %+v", d.Copy, d.Note, d.History[0])
	}
	if x := h.health().Backups; x.Covered != 1 || x.Files != 1 || x.Missing != 0 || len(x.Shared) != 2 {
		t.Errorf("%+v", x)
	}

	h.lose("Big.Buck.Bunny.2008.2160p.WEB-DL.H265-MAIN")
	h.twice()
	if h.queued(jobSearch) != 1 {
		t.Fatal("no repair")
	}
	h.w.Set(func(w *fake.World) { w.Down["prowlarr"] = true }) // it must not need the indexers
	d = h.mend(id)
	if d.Copy.Hash != hash("b") || d.Copy.Health != "" || d.Status != "available" || len(d.Backups) != 0 || !slices.ContainsFunc(d.History, func(e events.Event) bool { return e.Action == "movie.switched" }) {
		t.Fatalf("%+v %+v", d.Copy, d.History[0])
	}
	if target, _ := os.Readlink(filepath.Join(h.library, folder, "Big Buck Bunny (2008) {tmdb-10378}.mkv")); !strings.Contains(target, "SPARE") {
		t.Error(target)
	}
	// The charts count the backup's size once, when it came in, and not again now that it's in use.
	var came string
	if err := h.db.QueryRow("SELECT group_concat(kind||':'||(size>0),' ') FROM (SELECT * FROM arrivals WHERE title_id=? ORDER BY id)", id).Scan(&came); err != nil || came != "first:1 backup:1 again:0" {
		t.Errorf("%q %v", came, err)
	}
	// Now TorBox can hold the backup, but never the release it dropped.
	h.w.Set(func(w *fake.World) { w.Down["prowlarr"] = false })
	h.fill()
	if d = h.details(id); len(d.Backups) != 1 || d.Backups[0].hash != hash("c") || d.Backups[0].Service != "TorBox" {
		t.Errorf("%+v", d.Backups)
	}
}

// With a Decypharr for each service, the backup is the same release.
func TestSameReleaseElsewhere(t *testing.T) {
	main, better := film("1080p.WEB-DL.H264-MAIN", "a", true, true), film("2160p.WEB-DL.H265-OTHER", "b", false, true)
	h := newHome(t, main, better)
	w := h.apart(main, better)
	id := h.add(bunny).ID
	first := h.look(id, hash("a"), true)
	both := func(d *Details, value string, got int) {
		t.Helper()
		n := slices.IndexFunc(d.Copy.Points, func(p release.Point) bool { return p.Label == availability })
		if p := d.Copy.Points[n]; p.Value != value || p.Got != got || d.Copy.Score != first.Copy.Score-3+got {
			t.Errorf("%+v %d", p, d.Copy.Score)
		}
		for _, r := range d.Results {
			if r.Hash == d.Copy.Hash && r.Score != d.Copy.Score {
				t.Errorf("listed with %d, not %d", r.Score, d.Copy.Score)
			}
		}
	}
	both(first, "Cached on 1 of 2", 3)
	h.fill()
	d := h.details(id)
	if len(d.Backups) != 1 || !d.Backups[0].Same || !strings.HasPrefix(d.Backups[0].target, w.Mount) || d.Backups[0].Service != "Real-Debrid" {
		t.Fatalf("%+v", d.Backups)
	}
	both(d, "Cached on 2 of 2", 7)
	h.lose(main.Title)
	h.twice()
	if d = h.mend(id); d.Copy.Hash != hash("a") || d.Copy.Service != "Real-Debrid" || d.Copy.Health != "" {
		t.Errorf("%+v", d.Copy)
	}
	both(d, "Cached on 1 of 2", 3) // TorBox lost it
	// Reported as wrong, the same release is no use wherever it is.
	if err := h.search(t.Context(), request{ID: id, Actor: "sam", Manual: true, Fix: wrong}); err != nil {
		t.Fatal(err)
	}
	if d = h.details(id); d.Copy.Hash != hash("b") {
		t.Errorf("%+v %s", d.Copy, d.Note)
	}
}

func TestShowBackups(t *testing.T) {
	spare := pack("Open.Show.S01.720p.WEB-DL.H264-SPARE", "b", false, episodeFiles(1, 1, 2, 3, 4)...)
	spare.RD = true
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...), spare)
	h.realDebrid(false)
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	h.fill()
	d = h.see(d.ID)
	for _, e := range d.season(1).Episodes {
		if e.Copy.Hash != hash("a") || len(e.Backups) != 1 || e.Backups[0].hash != hash("b") {
			t.Fatalf("%d %+v %+v", e.Number, e.Copy, e.Backups)
		}
	}
	if d.season(1).Note != "Linked all 4 episodes." || d.season(1).Working != -1 {
		t.Error("looking for backups shows on the show's page:", d.season(1).Note)
	}
	os.WriteFile(filepath.Join(h.folderOf("Open.Show.S01.1080p.WEB-DL.H264-GOOD"), "Open.Show.S01E02.mkv"), make([]byte, 1<<17), 0o644)
	h.db.Exec("UPDATE episode_copies SET check_at=0")
	h.twice()
	asked := len(h.w.Asked)
	if err := h.searchShow(t.Context(), showRequest{ID: d.ID, Season: 1, Repair: true}); err != nil {
		t.Fatal(err)
	}
	d = h.see(d.ID)
	for _, e := range d.season(1).Episodes {
		if want := map[bool]string{true: hash("b"), false: hash("a")}[e.Number == 2]; e.Copy.Hash != want || e.Copy.Health != "" {
			t.Errorf("%d %+v", e.Number, e.Copy)
		}
	}
	if got := h.link(d.ID, 1, 2); !strings.Contains(got, "SPARE") || len(h.w.Asked) != asked || d.season(1).Note != "Replaced the broken files." {
		t.Error(got, h.w.Asked[asked:], d.season(1).Note)
	}
}

// A season release without a missing episode is still good for the others.
func TestSetAsideOnlyForWhatItLacks(t *testing.T) {
	spare := pack("Open.Show.S01.720p.WEB-DL.H264-SPARE", "b", false, episodeFiles(1, 1, 2, 3)...)
	spare.RD = true
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3)...), spare)
	h.realDebrid(false)
	d := h.addShow("first")
	d = h.hunt(d.ID, 1, 0, "") // tries the spare for the finale
	d = h.hunt(d.ID, 1, 0, "")
	var wanted string
	h.db.QueryRow("SELECT wanted FROM avoid WHERE hash=?", hash("b")).Scan(&wanted)
	if d.states(1) != "rrrm" || wanted != " 1x4 " {
		t.Fatalf("%s %q", d.states(1), wanted)
	}
	h.fill()
	for _, e := range h.see(d.ID).season(1).Episodes[:3] {
		if len(e.Backups) != 1 {
			t.Errorf("%d %+v", e.Number, e.Backups)
		}
	}
	if !covers(" 1x4 1x5 ", " 1x4 ") || covers(" 1x4 ", " 1x4 1x5 ") || covers(" 1x4 ", " ") {
		t.Error("covers")
	}
}

// A backup that breaks is forgotten and looked for again. The linked file isn't touched.
func TestBrokenBackup(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-ONE", "b", false, true), film("720p.WEB-DL.H264-TWO", "c", false, true))
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.fill()
	h.lose("Big.Buck.Bunny.2008.1080p.WEB-DL.H264-ONE")
	h.round()
	if d := h.details(id); len(d.Backups) != 1 {
		t.Error("believed at first sight")
	}
	h.later(11 * time.Minute)
	h.round()
	d := h.details(id)
	if len(d.Backups) != 0 || d.Copy.Health != "" || h.queued(jobSearch) != 0 || len(h.health().Problems) != 0 || d.History[0].Action != "movie.backup_lost" {
		t.Fatalf("%+v %+v %+v", d.Backups, d.Copy, d.History[0])
	}
	h.fill()
	if d = h.details(id); len(d.Backups) != 1 || d.Backups[0].hash != hash("c") {
		t.Errorf("%+v", d.Backups)
	}
}

// Trouble with a mount that only holds backups says nothing about them, and doesn't stop the other checks.
func TestBackupMountDown(t *testing.T) {
	main := film("1080p.WEB-DL.H264-MAIN", "a", true, true)
	h := newHome(t, main)
	w := h.apart(main)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.fill()
	os.Rename(w.Mount, w.Mount+".gone")
	h.db.Exec("UPDATE backups SET check_at=0")
	h.db.Exec("UPDATE copies SET check_at=0, looked_at=0")
	h.twice()
	var looked int64
	h.db.QueryRow("SELECT looked_at FROM copies").Scan(&looked)
	if d := h.details(id); len(d.Backups) != 1 || d.Backups[0].health != "" || looked == 0 || len(h.health().Avoided) != 0 {
		t.Errorf("%+v %d", d.Backups[0], looked)
	}
}

func (h *home) looking() (n int) {
	h.db.QueryRow("SELECT COUNT(*) FROM jobs WHERE status='queued' AND type=?", jobLook).Scan(&n)
	return
}

// Replacing a file looks for backups right away too, without waiting for the next round.
func TestReplacingLooksForBackups(t *testing.T) {
	for _, q := range []request{{Actor: "sam", Manual: true, Fix: wrong}, {Repair: true}} {
		h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-SPARE", "b", false, true), film("720p.WEB-DL.H264-THIRD", "c", true, false))
		h.realDebrid(false)
		q.ID = h.add(bunny).ID
		h.look(q.ID, "", false)
		h.fill()
		if q.Repair {
			h.db.Exec("UPDATE copies SET health='broken', trouble='x', since=1, check_at=0")
		}
		h.db.Exec("DELETE FROM jobs WHERE type=?", jobLook)
		if err := h.search(t.Context(), q); err != nil {
			t.Fatal(err)
		}
		if d := h.details(q.ID); d.Copy.Hash != hash("b") || h.looking() != 1 || !d.Look.Working {
			t.Fatalf("%+v: %+v %d", q, d.Copy, h.looking())
		}
		if err := h.lookFor(t.Context(), lookRequest{ID: q.ID, Season: anySeason}); err != nil {
			t.Fatal(err)
		}
		if d := h.details(q.ID); len(d.Backups) != 1 || d.Look.Note != "Added 1 backup on TorBox. Every backup is in place." {
			t.Errorf("%+v: %+v %+v", q, d.Backups, d.Look)
		}
	}
}

// Search now also looks for that title's backups, after the main search.
func TestSearchNowLooksForBackups(t *testing.T) {
	spare := pack("Open.Show.S01.720p.WEB-DL.H264-SPARE", "e", false, episodeFiles(1, 1, 2, 3, 4)...)
	spare.RD = true
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-SPARE", "b", false, true),
		pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "d", true, episodeFiles(1, 1, 2, 3, 4)...), spare)
	id := h.add(bunny).ID
	if h.look(id, "", true); h.looking() != 0 || h.details(id).Look != nil {
		t.Error("there's only one service")
	}
	h.realDebrid(false)
	h.look(id, "", true)
	d := h.details(id)
	if d.Status != "available" || d.Look == nil || !d.Look.Working || h.looking() != 1 {
		t.Fatalf("%+v %+v", d.Movie, d.Look)
	}
	if err := h.lookFor(t.Context(), lookRequest{ID: id, Season: anySeason}); err != nil {
		t.Fatal(err)
	}
	if d = h.details(id); len(d.Backups) != 1 || d.Look.Working || d.Look.Note != "Added 1 backup on Real-Debrid. Every backup is in place." {
		t.Errorf("%+v %+v", d.Backups, d.Look)
	}
	h.db.Exec("DELETE FROM jobs WHERE type=?", jobLook)
	if h.look(id, "", true); h.looking() != 0 || h.details(id).Look == nil || h.details(id).Look.Note != "No backups were missing." {
		t.Error("nothing was left to look for", h.details(id).Look)
	}

	x := h.addShow("first")
	h.hunt(x.ID, 1, 0, "")
	h.db.Exec("DELETE FROM jobs WHERE type=?", jobLook)
	h.hunt(x.ID, 1, 2, "") // one episode
	if err := h.lookFor(t.Context(), lookRequest{ID: x.ID, Season: 1, Episode: 2}); err != nil {
		t.Fatal(err)
	}
	x = h.see(x.ID)
	list := x.season(1).Episodes
	if len(list[1].Backups) != 1 || len(list[0].Backups) != 0 || x.Look.Season != 1 || x.Look.Episode != 2 || x.Look.Working {
		t.Fatalf("%+v %+v", list[1].Backups, x.Look)
	}
	// With nothing missing, the whole show's search is for backups alone.
	h.db.Exec("UPDATE episodes SET wanted=0 WHERE link=''")
	h.db.Exec("DELETE FROM jobs WHERE type=?", jobLook)
	if err := h.SearchWholeShow(t.Context(), "sam", x.ID); err != nil || h.looking() != 1 {
		t.Fatal(err)
	}
	if err := h.lookFor(t.Context(), lookRequest{ID: x.ID, Season: anySeason}); err != nil {
		t.Fatal(err)
	}
	x = h.see(x.ID)
	for _, e := range x.season(1).Episodes {
		if len(e.Backups) != 1 {
			t.Errorf("%d %+v", e.Number, e.Backups)
		}
	}
	if x.Look.Season != -1 || !strings.HasPrefix(x.Look.Note, "Added 3 backups on Real-Debrid.") || x.Searching {
		t.Errorf("%+v", x.Look)
	}
	var stop *Stop
	if err := h.SearchWholeShow(t.Context(), "sam", x.ID); !errors.As(err, &stop) {
		t.Error("nothing was left", err)
	}
}

// A file that was just linked gets its backups at once, whoever or whatever started the search.
func TestNewFilesGetBackupsAtOnce(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-SPARE", "b", false, true))
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	if d := h.details(id); h.looking() != 1 || d.Look == nil || !d.Look.Working {
		t.Fatalf("not lined up: %d %+v", h.looking(), d.Look)
	}
	if err := h.lookFor(t.Context(), lookRequest{ID: id, Season: anySeason, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	if d := h.details(id); len(d.Backups) != 1 {
		t.Errorf("%+v %+v", d.Backups, d.Look)
	}

	// If there was none, the usual rounds go on from there, slower and slower.
	h = newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false))
	h.realDebrid(false)
	id = h.add(bunny).ID
	h.look(id, "", false)
	if err := h.lookFor(t.Context(), lookRequest{ID: id, Season: anySeason, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	h.db.Exec("DELETE FROM jobs WHERE type=?", jobLook)
	if err := h.alsoBackups(t.Context(), lookRequest{ID: id, Season: anySeason, Fresh: true}, false); err != nil || h.looking() != 0 {
		t.Error("looked again too soon", err)
	}
}

func TestHowManyBackups(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-SPARE", "b", false, true))
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.choose(noBackups)
	h.fill()
	if d := h.details(id); len(d.Backups) != 0 || len(h.w.Tried) != 0 {
		t.Error("they're turned off", d.Backups, h.w.Tried)
	}
	h.choose(oneBackup)
	h.fill()
	if d := h.details(id); len(d.Backups) != 1 {
		t.Error("missing", d.Backups)
	}
	x := &slot{serviceID: "a", have: map[string]bool{"b": true}}
	if x.lacks("c", oneBackup) || !x.lacks("c", allBackups) || x.lacks("a", allBackups) || x.lacks("b", allBackups) {
		t.Error("wrong count")
	}
	if _, err := h.SaveHealthSettings(t.Context(), "sam", HealthSettings{Days: 30, Backups: "many"}); err == nil {
		t.Error("accepted nonsense")
	}
	if c, err := h.SaveHealthSettings(t.Context(), "sam", HealthSettings{Days: 30}); err != nil || c.Backups != oneBackup {
		t.Error("an older page changed the choice", c, err)
	}
}

// What can't be found is looked for less and less often.
func TestBackupSearchesSlowDown(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false))
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	for day := 1; day <= 3; day++ {
		h.fill()
		var next int64
		var note string
		h.db.QueryRow("SELECT next_at,note FROM backup_searches WHERE title_id=?", id).Scan(&next, &note)
		if got := next - h.Now().Unix(); got < int64(day)*24*3600-5 || got > int64(day)*24*3600+5 || !strings.HasPrefix(note, "Nothing suitable") {
			t.Error(day, got, note)
		}
		h.later(time.Duration(day)*24*time.Hour + time.Minute)
	}
	// A season gets one full pass over its episodes, and then waits for days as well.
	h = newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	h.realDebrid(false)
	d := h.addShow("first")
	h.hunt(d.ID, 1, 0, "")
	h.w.Set(func(w *fake.World) { w.Asked = nil })
	var waits []int64
	for range 6 {
		h.fill()
		var next int64
		h.db.QueryRow("SELECT next_at FROM backup_searches WHERE title_id=?", d.ID).Scan(&next)
		waits = append(waits, (next-h.Now().Unix()+5)/60)
		h.later(time.Duration(next-h.Now().Unix()+60) * time.Second)
	}
	if waits[0] != 10 || waits[5] < 24*60*5-60 || !slices.Contains(h.w.Asked, "Open Show S01E04") {
		t.Error(waits, h.w.Asked)
	}
}

// A person's search doesn't wait for a search for backups.
func TestBackupsGiveWay(t *testing.T) {
	h := newHome(t)
	ctx, done, ok := h.claimIdle(t.Context(), "x")
	if !ok {
		t.Fatal("not free")
	}
	go func() { <-ctx.Done(); done() }()
	wait, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	_, mine, err := h.claim(wait, "x", false)
	if err != nil {
		t.Fatal("it had to wait")
	}
	if _, _, ok := h.claimIdle(t.Context(), "x"); ok {
		t.Error("took a busy title")
	}
	mine()
}

// Choosing another release by hand keeps the old one as a backup, if it's on another service.
func TestOldCopyBecomesBackup(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-OTHER", "b", false, true))
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	d := h.look(id, hash("b"), true)
	if d.Copy.Service != "Real-Debrid" || len(d.Backups) != 1 || d.Backups[0].hash != hash("a") {
		t.Fatalf("%+v %+v", d.Copy, d.Backups)
	}
	d = h.look(id, hash("a"), true)
	if d.Copy.Service != "TorBox" || len(d.Backups) != 1 || d.Backups[0].hash != hash("b") {
		t.Fatalf("%+v %+v", d.Copy, d.Backups)
	}
	if err := h.Remove(t.Context(), "sam", id); err != nil {
		t.Fatal(err)
	}
	h.fill()
	var n int
	if h.db.QueryRow("SELECT COUNT(*) FROM backups").Scan(&n); n != 0 {
		t.Error("backups of a removed movie stayed")
	}
}

// TorBox drops what isn't used for 30 days, so its files are read more often than that.
func TestReadsBeforeTorBoxExpires(t *testing.T) {
	h := newHome(t, film("2160p.WEB-DL.H265-MAIN", "a", true, false), film("1080p.WEB-DL.H264-SPARE", "b", false, true))
	h.realDebrid(false)
	id := h.add(bunny).ID
	h.look(id, "", false)
	h.fill()
	h.db.Exec("UPDATE copies SET check_at=0, passes=5")
	h.db.Exec("UPDATE backups SET check_at=0, passes=5")
	h.round()
	var main, spare int64
	h.db.QueryRow("SELECT check_at FROM copies WHERE current=1").Scan(&main)
	h.db.QueryRow("SELECT check_at FROM backups").Scan(&spare)
	day := int64(24 * 3600)
	if now := h.Now().Unix(); (main-now+60)/day != 21 || (spare-now+60)/day != 60 {
		t.Error((main-now)/day, (spare-now)/day)
	}
}
