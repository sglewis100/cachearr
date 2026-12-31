package library

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"cachearr/internal/fake"
	"cachearr/internal/integrations"
	"cachearr/internal/sportarr"
	"cachearr/internal/sports"
)

type arena struct {
	*home
	dir string
	now time.Time
}

// newArena turns sports on. Things are followed on September 5, 2026, and it goes on at noon UTC on the 13th.
func newArena(t *testing.T, schedule []map[string]any, releases ...fake.Release) *arena {
	h := newHome(t, releases...)
	a := &arena{h, filepath.Join(filepath.Dir(h.library), "sports"), time.Date(2026, 9, 13, 12, 0, 0, 0, time.UTC)}
	h.Now = func() time.Time { return a.now }
	h.w.Set(func(w *fake.World) { w.Schedule = schedule })
	h.Sportarr = sportarr.New(h.w.URL)
	h.Sportarr.Gap = 0
	os.MkdirAll(a.dir, 0o755)
	if _, err := h.SaveSettings(t.Context(), "sam", Settings{Folder: h.library, Shows: h.w.ShowRoot, Profile: "best4k", Available: "digital", SportsOn: true, Sports: a.dir}); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *arena) follow(f Follow) *Following {
	a.t.Helper()
	if f.Begin == "" {
		f.Begin = "last30"
	}
	f.Length = "full"
	now := a.now
	a.now = time.Date(2026, 9, 5, 12, 0, 0, 0, time.UTC)
	if _, err := a.FollowSport(a.t.Context(), "sam", f); err != nil {
		a.t.Fatal(err)
	}
	a.read()
	a.now = now
	if err := a.sportsDue(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
	l, err := a.FollowedLeague(a.t.Context(), f.ID)
	if err != nil {
		a.t.Fatal(err)
	}
	return l
}

func (a *arena) read() {
	a.t.Helper()
	if err := a.readSports(a.t.Context()); err != nil {
		a.t.Fatal(err)
	}
}

func (a *arena) event(id string) *EventDetails {
	a.t.Helper()
	e, err := a.SportEvent(a.t.Context(), id, false)
	if err != nil {
		a.t.Fatal(id, err)
	}
	return e
}

func (a *arena) seek(id string) *EventDetails {
	a.t.Helper()
	if err := a.searchEvent(a.t.Context(), sportRequest{ID: id}); err != nil {
		a.t.Fatal(err)
	}
	return a.event(id)
}

func (a *arena) tree() (out []string) {
	filepath.WalkDir(a.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(a.dir, p)
			out = append(out, rel)
		}
		return nil
	})
	return
}

func (a *arena) wantTree(want ...string) {
	a.t.Helper()
	slices.Sort(want)
	got := a.tree()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		a.t.Errorf("files are\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func fights() []map[string]any {
	e := fake.SportEvent("lg-000079", "ev-1", "UFC 331 Pereira vs Ankalaev", "2026-09-12", "22:00", "", "")
	e["poster"] = true
	return []map[string]any{e, fake.SportEvent("lg-000079", "ev-2", "UFC 332 Topuria vs Holloway", "2026-10-03", "22:00", "", ""),
		fake.SportEvent("lg-000079", "ev-0", "UFC 320 Old vs Older", "2026-03-07", "22:00", "", "")}
}

func TestFightCard(t *testing.T) {
	a := newArena(t, fights(),
		fake.Release{Title: "UFC.331.PPV.1080p.WEB.h264-VERUM", Hash: hash("a"), Size: 8e9, Cached: true},
		fake.Release{Title: "UFC.331.Prelims.1080p.WEB.h264-VERUM", Hash: hash("b"), Size: 5e9, Cached: true},
		fake.Release{Title: "UFC.330.PPV.1080p.WEB.h264-VERUM", Hash: hash("c"), Size: 8e9, Cached: true})
	set, err := a.SportSettings(t.Context())
	if err != nil || set.Parts != "three" {
		t.Fatal("fight cards should start as separate events", set, err)
	}
	set.Parts = "one"
	if _, err := a.SaveSportSettings(t.Context(), "sam", set); err != nil {
		t.Fatal(err)
	}
	l := a.follow(Follow{ID: "lg-000079"})
	if l.Low != 8 || l.High != 8 || len(l.Programs) == 0 {
		t.Fatalf("%+v", l)
	}
	if e := a.event("ev-0"); e.Status != "skipped" {
		t.Error("an event from before the start is", e.Status, e.Note)
	}
	if e := a.event("ev-2"); e.Status != "waiting" || l.Next == nil || l.Next.ID != "ev-2" {
		t.Error(e.Status, l.Next)
	}
	if e := a.event("ev-1"); e.Status != "wanted" || !slices.Equal(e.Expects, []string{sports.EarlyPrelims, sports.Prelims, sports.MainCard}) {
		t.Fatal(e.Status, e.Note, e.Expects)
	}
	e := a.seek("ev-1")
	if e.Status != "available" || len(e.Files) != 2 || e.NextAt == 0 {
		t.Fatalf("%s %q %d %d", e.Status, e.Note, len(e.Files), e.NextAt)
	}
	dir := "Events/UFC 331 Pereira vs Ankalaev (2026)/"
	a.wantTree(dir+"UFC 331 Pereira vs Ankalaev (2026) - pt2.mkv", dir+"UFC 331 Pereira vs Ankalaev (2026) - pt3.mkv", dir+"movie.nfo", dir+"poster.jpg", dir+"landscape.jpg", dir+"fanart.jpg")
	c, err := a.Confidence(t.Context(), e.ProgramID)
	if err != nil || c.High != 9 || len(c.Moves) != 1 || !c.Moves[0].Found {
		t.Errorf("%+v %v", c, err)
	}
	if n, _ := os.ReadFile(filepath.Join(a.dir, dir, "movie.nfo")); !strings.Contains(string(n), "<title>UFC 331 Pereira vs Ankalaev</title>") || !strings.Contains(string(n), "<lockdata>true") {
		t.Error(string(n))
	}
	// Early prelims turn up later. The rest stays as it is, and the score moves only once.
	a.w.Set(func(w *fake.World) {
		w.Releases = append(w.Releases, fake.Release{Title: "UFC.331.Early.Prelims.1080p.WEB.h264-VERUM", Hash: hash("d"), Size: 3e9, Cached: true})
	})
	if e = a.seek("ev-1"); len(e.Files) != 3 || e.NextAt != 0 {
		t.Error(len(e.Files), e.NextAt)
	}
	// Three events instead of one.
	if err := a.SetEvent(t.Context(), "sam", "ev-1", EventOptions{Parts: "three"}); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, p := range []string{"Early Prelims", "Prelims", "Main Card"} {
		d := "UFC 331 Pereira vs Ankalaev - " + p + " (2026)"
		want = append(want, "Events/"+d+"/"+d+".mkv", "Events/"+d+"/movie.nfo", "Events/"+d+"/poster.jpg", "Events/"+d+"/landscape.jpg", "Events/"+d+"/fanart.jpg")
	}
	a.wantTree(want...)
	if err := a.RemoveEvent(t.Context(), "sam", "ev-1"); err != nil {
		t.Fatal(err)
	}
	a.wantTree()
	if e := a.event("ev-1"); e.Status != "skipped" || e.ByHand != -1 {
		t.Error(e.Status, e.ByHand)
	}
	a.now = a.now.Add(7 * time.Hour)
	a.read()
	if e := a.event("ev-1"); e.Status != "skipped" {
		t.Error("a removed event came back:", e.Status)
	}
}

func TestWholeCardInOneFile(t *testing.T) {
	a := newArena(t, fights(), fake.Release{Title: "UFC.331.Prelims.and.Main.Card.1080p.WEB.h264-VERUM", Hash: hash("a"), Size: 12e9, Cached: true})
	a.follow(Follow{ID: "lg-000079"})
	e := a.seek("ev-1")
	if len(e.Files) != 1 || e.Files[0].Part != sports.Full || e.NextAt != 0 {
		t.Fatalf("%+v %d %s", e.Files, e.NextAt, e.Note)
	}
	if got := a.tree(); !slices.Contains(got, "Events/UFC 331 Pereira vs Ankalaev (2026)/UFC 331 Pereira vs Ankalaev (2026).mkv") {
		t.Error(got)
	}
}

func raws() (out []map[string]any) {
	for n, d := range []string{"2026-08-10", "2026-08-17", "2026-08-24", "2026-08-31", "2026-09-07", "2026-09-14", "2026-09-21"} {
		out = append(out, fake.SportEvent("lg-000080", fmt.Sprint("raw-", n), fmt.Sprintf("WWE Raw #%d", 1700+n), d, "23:00", "", ""))
	}
	return
}

func TestWeeklyShow(t *testing.T) {
	a := newArena(t, raws(), fake.Release{Title: "WWE.Monday.Night.Raw.2026.09.07.1080p.WEB.h264-HEEL", Hash: hash("a"), Size: 6e9, Cached: true},
		fake.Release{Title: "WWE.Monday.Night.Raw.2026.08.31.1080p.WEB.h264-HEEL", Hash: hash("b"), Size: 6e9})
	l := a.follow(Follow{ID: "lg-000080"})
	if len(l.Programs) != 1 || !l.Programs[0].Weekly || l.Programs[0].Appears != "show" || l.Programs[0].Score != l.start {
		t.Fatalf("%+v", l.Programs[0])
	}
	a.now = a.now.AddDate(0, 0, -5) // the day after
	e := a.seek("raw-4")
	if e.Status != "available" || len(e.Files) != 1 {
		t.Fatal(e.Status, e.Note)
	}
	show := l.Name + " " + strings.TrimPrefix(l.Programs[0].Name, "WWE ")
	base := "Shows/" + show + "/Season 2026/" + show + " - S2026E907 - 2026-09-07 - WWE Raw #1704"
	a.wantTree(base+".mkv", base+".nfo", base+"-thumb.jpg", "Shows/"+show+"/tvshow.nfo", "Shows/"+show+"/poster.jpg")
	if e := a.seek("raw-3"); e.Status != "wanted" || !strings.Contains(e.Note, "none are cached") {
		t.Error(e.Status, e.Note)
	}
	s, err := a.SportShow(t.Context(), show)
	if err != nil || len(s.Seasons) != 1 || s.Seasons[0].Number != 2026 || s.Program != l.Programs[0].ID {
		t.Errorf("%+v %v", s, err)
	}
	shelf, err := a.SportShelf(t.Context())
	if err != nil || len(shelf) != 1 || shelf[0].Kind != "show" || shelf[0].Ready != 1 || shelf[0].Coming == 0 || shelf[0].Sport != "Combat" || shelf[0].League != "WWE" {
		t.Errorf("%+v %v", shelf, err)
	}
	// Its own movie each, from now on.
	p := l.Programs[0]
	if err := a.SetProgram(t.Context(), "sam", p.ID, ProgramOptions{Action: sports.Grab, Appears: "movie"}); err != nil {
		t.Fatal(err)
	}
	if got := a.tree(); !slices.Contains(got, "Events/WWE Raw #1704 (2026)/WWE Raw #1704 (2026).mkv") || slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "Shows") }) {
		t.Error(got)
	}
	// Turned off, what's here stays and nothing more is looked for.
	if err := a.SetProgram(t.Context(), "sam", p.ID, ProgramOptions{Action: sports.Skip, Appears: "movie"}); err != nil {
		t.Fatal(err)
	}
	if e := a.event("raw-3"); e.Status != "skipped" {
		t.Error(e.Status)
	}
	if e := a.event("raw-4"); e.Status != "available" {
		t.Error(e.Status)
	}
}

func games() (out []map[string]any) {
	for n, x := range [][4]string{{"2026-09-11", "New York Yankees", "Boston Red Sox", "23:05"}, {"2026-09-12", "New York Yankees", "Boston Red Sox", "17:05"}, {"2026-09-12", "Chicago Cubs", "St. Louis Cardinals", "18:20"},
		{"2026-09-15", "Boston Red Sox", "New York Yankees", "23:10"}, {"2026-09-14", "Chicago Cubs", "Milwaukee Brewers", "23:40"}} {
		e := fake.SportEvent("lg-000060", fmt.Sprint("g-", n), x[1]+" vs "+x[2], x[0], x[3], x[1], x[2])
		e["homeScore"], e["awayScore"] = "5", "3"
		out = append(out, e)
	}
	return
}

func TestTeam(t *testing.T) {
	a := newArena(t, games(),
		fake.Release{Title: "MLB.2026.09.12.Boston.Red.Sox.vs.New.York.Yankees.1080p.WEB.h264-NESN", Hash: hash("a"), Size: 7e9, Cached: true},
		fake.Release{Title: "MLB.2026.09.12.Boston.Red.Sox.vs.New.York.Yankees.Yankees.Feed.1080p.WEB.h264-X", Hash: hash("b"), Size: 7e9, Cached: true})
	found, err := a.FindSports(t.Context(), "yankees")
	if err != nil || len(found) != 1 || found[0].Kind != "team" {
		t.Fatalf("%+v %v", found, err)
	}
	c, err := a.SportChoices(t.Context(), "team", found[0].ID)
	if err != nil || len(c.Leagues) != 1 || c.Leagues[0].Name != "MLB" {
		t.Fatalf("%+v %v", c, err)
	}
	if found[0].Sport != "MLB" {
		t.Errorf("a well-known team should say its league: %+v", found[0])
	}
	if f, err := a.FindSports(t.Context(), "islam makhachev"); err != nil || len(f) != 1 || f[0].Kind != "fighter" || f[0].Name != "Islam Makhachev" {
		t.Errorf("%+v %v", f, err)
	}
	l := a.follow(Follow{ID: "lg-000060", OnlyTeams: true, Teams: []SportTeam{{ID: found[0].ID, Name: found[0].Name, Kind: "team"}}})
	if !l.OnlyTeams || l.Programs[0].Action != sports.Teams {
		t.Fatalf("%+v", l.Programs[0])
	}
	if a.w.AskedSports[len(a.w.AskedSports)-1] == "events lg-000060  " {
		t.Error("the whole league was read for one team")
	}
	e := a.seek("g-1")
	if len(e.Files) != 1 || !strings.Contains(e.Files[0].Release, "Feed") {
		t.Fatalf("%s %+v", e.Note, e.Files)
	}
	if e.Result != "" || !e.HasResult {
		t.Error("the result was shown without asking")
	}
	if e, _ := a.SportEvent(t.Context(), "g-1", true); e.Result != "New York Yankees 5, Boston Red Sox 3" {
		t.Error(e.Result)
	}
	if got := a.tree(); !slices.Contains(got, "Shows/New York Yankees/Season 2026/New York Yankees - S2026E912 - 2026-09-12 - New York Yankees vs Boston Red Sox.mkv") {
		t.Error(got)
	}
	if n, _ := os.ReadFile(filepath.Join(a.dir, "Shows/New York Yankees/Season 2026/New York Yankees - S2026E912 - 2026-09-12 - New York Yankees vs Boston Red Sox.nfo")); strings.Contains(string(n), "5") && strings.Contains(string(n), "Yankees 5") {
		t.Error("the details give the result away")
	}
	// The whole league next: other games are listed, but only the team's are wanted.
	a.follow(Follow{ID: "lg-000060"})
	if e := a.event("g-2"); e.Status != "skipped" {
		t.Error(e.Status)
	}
	o := LeagueOptions{Length: "full", Keep: -1, Lost: -1, Feed: "home", Every: true, Playoffs: true}
	if _, err := a.SetLeague(t.Context(), "sam", "lg-000060", o); err != nil {
		t.Fatal(err)
	}
	if e := a.event("g-2"); e.Status != "wanted" {
		t.Error(e.Status)
	}
}

func TestStopsLooking(t *testing.T) {
	a := newArena(t, fights())
	a.follow(Follow{ID: "lg-000079"})
	if e := a.seek("ev-1"); e.Status != "wanted" || e.NextAt != a.now.Add(3600*time.Second).Unix() && e.NextAt != a.now.Add(3*time.Hour).Unix() {
		t.Error(e.Status, e.NextAt-a.now.Unix(), e.Note)
	}
	// The last search before the deadline got through, so it counts.
	a.now = time.Date(2026, 9, 15, 20, 0, 0, 0, time.UTC)
	a.seek("ev-1")
	a.now = time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC)
	if err := a.sportsDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := a.event("ev-1")
	if e.Counted != -1 || e.Score != 7 {
		t.Error(e.Counted, e.Score)
	}
	a.now = a.now.AddDate(0, 0, 95)
	if err := a.sportsDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e = a.event("ev-1"); e.Status != "stopped" || e.Note != "No longer looking: 90 days have passed." {
		t.Error(e.Status, e.Note)
	}
	// One more look, because a person asked. Nothing's there, so it stays given up.
	if err := a.SearchEvent(t.Context(), "sam", "ev-1", ""); err != nil {
		t.Fatal(err)
	}
	if err := a.searchEvent(t.Context(), sportRequest{ID: "ev-1", Actor: "sam"}); err != nil {
		t.Fatal(err)
	}
	if e = a.event("ev-1"); e.Status != "stopped" || e.NextAt != 0 {
		t.Error(e.Status, e.Note)
	}
	if err := a.SetEvent(t.Context(), "sam", "ev-1", EventOptions{Always: true}); err != nil {
		t.Fatal(err)
	}
	if e = a.event("ev-1"); e.Status != "wanted" {
		t.Error(e.Status, e.Note)
	}
	if err := a.sportsDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e = a.event("ev-1"); e.Status != "wanted" {
		t.Error("always looking stopped:", e.Status, e.Note)
	}
}

func TestSearchesThatFailDontCount(t *testing.T) {
	a := newArena(t, fights())
	a.follow(Follow{ID: "lg-000079"})
	a.w.Set(func(w *fake.World) { w.Down["prowlarr"] = true })
	a.now = time.Date(2026, 9, 15, 20, 0, 0, 0, time.UTC)
	if e := a.seek("ev-1"); e.Status != "wanted" || e.Searched != 0 {
		t.Error(e.Status, e.Searched, e.Note)
	}
	a.now = time.Date(2026, 9, 17, 0, 0, 0, 0, time.UTC)
	if err := a.sportsDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e := a.event("ev-1"); e.Counted != 2 || e.Score != 8 {
		t.Error(e.Counted, e.Score)
	}
}

func TestLostEvent(t *testing.T) {
	x := fake.Release{Title: "WWE.Monday.Night.Raw.2026.09.07.1080p.WEB.h264-HEEL", Hash: hash("a"), Size: 6e9, Cached: true}
	a := newArena(t, raws(), x)
	a.follow(Follow{ID: "lg-000080"})
	e := a.seek("raw-4")
	if len(e.Files) != 1 {
		t.Fatal(e.Note)
	}
	link := e.Files[0].link
	if err := a.dropLinkForTest(link); err != nil {
		t.Fatal(err)
	}
	a.now = a.now.Add(25 * time.Hour)
	if err := a.checkSports(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(link); err != nil {
		t.Error("a deleted link wasn't put back:", err)
	}
	os.WriteFile(e.Files[0].target, []byte("gone"), 0o644)
	for range 3 {
		a.now = a.now.Add(25 * time.Hour)
		if err := a.checkSports(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if e = a.event("raw-4"); e.Status != "wanted" || len(e.Files) != 0 {
		t.Error(e.Status, e.Note, len(e.Files))
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("the broken link is still there")
	}
}

func (a *arena) dropLinkForTest(link string) error { return os.Remove(link) }

func TestOldEventsGo(t *testing.T) {
	a := newArena(t, raws(), fake.Release{Title: "WWE.Monday.Night.Raw.2026.09.07.1080p.WEB.h264-HEEL", Hash: hash("a"), Size: 6e9, Cached: true})
	l := a.follow(Follow{ID: "lg-000080"})
	a.seek("raw-4")
	if _, err := a.SetLeague(t.Context(), "sam", l.ID, LeagueOptions{Length: "full", Keep: 30, Lost: -1, Feed: "home"}); err != nil {
		t.Fatal(err)
	}
	if err := a.removeOld(t.Context()); err != nil || len(a.event("raw-4").Files) != 1 {
		t.Fatal(err)
	}
	a.now = a.now.AddDate(0, 0, 40)
	if err := a.removeOld(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e := a.event("raw-4"); len(e.Files) != 0 || e.Status != "skipped" {
		t.Error(e.Status, len(e.Files))
	}
	a.wantTree()
}

func TestOwnProgram(t *testing.T) {
	a := newArena(t, append(raws(), fake.SportEvent("lg-000080", "x-1", "WWE Special Night in Paris", "2026-09-10", "19:00", "", "")))
	a.follow(Follow{ID: "lg-000080"})
	list, n, err := a.TryRule(t.Context(), "lg-000080", `special.*paris`)
	if err != nil || n != 1 || !list[0].Fits || list[1].Fits {
		t.Fatal(list, n, err)
	}
	var bad integrations.FieldErrors
	if _, _, err := a.TryRule(t.Context(), "lg-000080", "(("); !errors.As(err, &bad) {
		t.Error(err)
	}
	if err := a.AddProgram(t.Context(), "sam", "lg-000080", ProgramOptions{Name: "Paris", Rule: "paris", Action: sports.Grab, Appears: "movie"}); err != nil {
		t.Fatal(err)
	}
	e := a.event("x-1")
	if e.Program != "Paris" || e.Status != "wanted" {
		t.Error(e.Program, e.Status)
	}
	if err := a.DeleteProgram(t.Context(), "sam", e.ProgramID); err != nil {
		t.Fatal(err)
	}
	if e = a.event("x-1"); e.Program == "Paris" || e.Status != "skipped" {
		t.Error(e.Program, e.Status)
	}
}

func TestSportsOff(t *testing.T) {
	a := newArena(t, fights())
	a.follow(Follow{ID: "lg-000079"})
	if list, err := a.Calendar(t.Context(), "2026-09-01", "2026-10-31"); err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	if _, err := a.SaveSettings(t.Context(), "sam", Settings{Folder: a.library, Shows: a.w.ShowRoot, Profile: "best4k", Available: "digital", Sports: a.dir}); err != nil {
		t.Fatal(err)
	}
	if list, err := a.Calendar(t.Context(), "2026-09-01", "2026-10-31"); err != nil || len(list) != 0 {
		t.Error(list, err)
	}
	if _, err := a.FollowSport(t.Context(), "sam", Follow{ID: "lg-000028", Begin: "future", Length: "full"}); err == nil {
		t.Error("a league could be followed while sports are off")
	}
	// The other pages never ask for schedules.
	b := newHome(t)
	b.look(b.add(bunny).ID, "", false)
	if len(b.w.AskedSports) != 0 {
		t.Error(b.w.AskedSports)
	}
}

func TestUnfollow(t *testing.T) {
	a := newArena(t, raws(), fake.Release{Title: "WWE.Monday.Night.Raw.2026.09.07.1080p.WEB.h264-HEEL", Hash: hash("a"), Size: 6e9, Cached: true})
	l := a.follow(Follow{ID: "lg-000080"})
	a.seek("raw-4")
	if err := a.Unfollow(t.Context(), "sam", l.ID, ""); err != nil {
		t.Fatal(err)
	}
	a.wantTree()
	var n int
	a.db.QueryRowContext(context.Background(), "SELECT (SELECT COUNT(*) FROM sport_events)+(SELECT COUNT(*) FROM sport_programs)+(SELECT COUNT(*) FROM sport_files)").Scan(&n)
	if n != 0 {
		t.Error(n, "rows left")
	}
}

func TestSportsFolder(t *testing.T) {
	a := newArena(t, nil)
	for _, dir := range []string{"", a.library, filepath.Join(a.library, "sports"), filepath.Dir(a.library)} {
		var bad integrations.FieldErrors
		if _, err := a.SaveSettings(t.Context(), "sam", Settings{Folder: a.library, Shows: a.w.ShowRoot, Profile: "best4k", Available: "digital", SportsOn: true, Sports: dir}); !errors.As(err, &bad) || bad["sports"] == "" {
			t.Errorf("%q: %v", dir, err)
		}
	}
}

func TestRules(t *testing.T) {
	m, err := compile("WrestleMania\nRAW, World at")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"WWE WrestleMania 42 Sunday": true, "WWE RAW #1505 WrestleMania RAW": false, "World At WrestleMania 2025": false, "WWE Raw #1753": false, "Drawn to wrestlemania": true} {
		if m.MatchString(name) != want {
			t.Error(name, !want)
		}
	}
	for _, bad := range []string{"", "\nRAW", "(", strings.Repeat("a", 301)} {
		if _, err := compile(bad); err == nil {
			t.Errorf("%q is taken", bad)
		}
	}
}

func TestHighlightsAndLength(t *testing.T) {
	a := newArena(t, games(),
		fake.Release{Title: "MLB.2026.09.12.Boston.Red.Sox.vs.New.York.Yankees.1080p.WEB.h264-NESN", Hash: hash("a"), Size: 7e9, Cached: true},
		fake.Release{Title: "MLB.2026.09.12.Boston.Red.Sox.vs.New.York.Yankees.Condensed.1080p.WEB.h264-X", Hash: hash("b"), Size: 1e9, Cached: true},
		fake.Release{Title: "MLB.2026.09.12.Boston.Red.Sox.vs.New.York.Yankees.Highlights.1080p.WEB.h264-X", Hash: hash("c"), Size: 1e9, Cached: true})
	l := a.follow(Follow{ID: "lg-000060", Every: true})
	parts := func() (out []string) {
		for _, f := range a.seek("g-1").Files {
			out = append(out, f.Part)
		}
		slices.Sort(out)
		return
	}
	if p := parts(); len(p) != 1 || p[0] == sports.Condensed || p[0] == sports.Highlights {
		t.Error("only the full game was asked for:", p)
	}
	if _, err := a.db.ExecContext(t.Context(), "UPDATE sport_leagues SET length='both',highlights=1 WHERE id=?", l.ID); err != nil {
		t.Fatal(err)
	}
	if p := parts(); len(p) != 3 || !slices.Contains(p, sports.Condensed) || !slices.Contains(p, sports.Highlights) {
		t.Error("the condensed game and highlights should be there too:", p)
	}
}

func TestOwnPoster(t *testing.T) {
	a := newArena(t, fights(), fake.Release{Title: "UFC.331.PPV.1080p.WEB.h264-VERUM", Hash: hash("a"), Size: 8e9, Cached: true})
	a.follow(Follow{ID: "lg-000079"})
	a.seek("ev-1")
	poster := func(part string) string {
		b, err := a.SportPicture(t.Context(), "ev-1", "poster", part)
		if err != nil {
			t.Fatal(part, err)
		}
		return string(b)
	}
	usual, main := poster(""), poster("Main Card")
	if usual == main {
		t.Error("a part's poster should have a label")
	}
	if err := a.SetSportPicture(t.Context(), "sam", "ev-1", []byte("not a picture")); err == nil {
		t.Error("text was taken for a picture")
	}
	if err := a.SetSportPicture(t.Context(), "sam", "ev-1", fake.Poster(300, 450, color.RGBA{10, 200, 10, 255})); err != nil {
		t.Fatal(err)
	}
	if own := poster(""); own == usual || !a.event("ev-1").Own {
		t.Error("the own poster isn't used")
	}
	if err := a.SetSportPicture(t.Context(), "sam", "ev-1", nil); err != nil || poster("") != usual || a.event("ev-1").Own {
		t.Error("the usual poster didn't come back", err)
	}
	if _, err := a.SportPicture(t.Context(), "ev-1", "poster", "../x"); err == nil {
		t.Error("a part that doesn't exist")
	}
}

func TestOlympicChoices(t *testing.T) {
	a := newArena(t, nil)
	list, err := a.Olympics(t.Context())
	if err != nil || len(list) < 20 {
		t.Fatal(len(list), err)
	}
	n := slices.IndexFunc(list, func(x Subscription) bool { return x.Listed })
	x := list[n]
	x.On, x.Who, x.Medals, x.With = true, "women", true, false
	if err := a.Subscribe(t.Context(), "sam", x); err != nil {
		t.Fatal(err)
	}
	list, _ = a.Olympics(t.Context())
	if y := list[n]; !y.On || y.Who != "women" || !y.Medals || y.With {
		t.Errorf("%+v", y)
	}
	x.Who = "dogs"
	if err := a.Subscribe(t.Context(), "sam", x); err == nil {
		t.Error("a choice that doesn't exist")
	}
	x.On = false
	if err := a.Subscribe(t.Context(), "sam", x); err != nil {
		t.Fatal(err)
	}
	if list, _ = a.Olympics(t.Context()); list[n].On {
		t.Error("still on")
	}
}

func TestPastEvents(t *testing.T) {
	list := append(fights(), fake.SportEvent("lg-000079", "ev-9", "UFC 319 Older vs Oldest", "2026-02-20", "22:00", "", ""))
	for n := range 60 {
		on := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -7*n).Format("2006-01-02")
		list = append(list, fake.SportEvent("lg-000079", fmt.Sprintf("old-%02d", n), fmt.Sprintf("UFC Fight Night %d Some vs One", 200-n), on, "22:00", "", ""))
	}
	a := newArena(t, list, fake.Release{Title: "UFC.320.PPV.1080p.WEB.h264-VERUM", Hash: hash("a"), Size: 8e9, Cached: true})
	l := a.follow(Follow{ID: "lg-000079"})
	for _, c := range []struct {
		f     SportFilter
		pages int
		want  int
		more  bool
	}{{SportFilter{}, 1, 50, true}, {SportFilter{}, 2, 63, false}, {SportFilter{Words: "Oldest"}, 1, 1, false}, {SportFilter{Sport: "Combat", League: "lg-000079"}, 2, 63, false}, {SportFilter{Sport: "Soccer"}, 1, 0, false}, {SportFilter{League: "lg-1"}, 1, 0, false},
		{SportFilter{Year: "2026"}, 1, 3, false}, {SportFilter{Words: "fight night 200"}, 2, 1, false}} {
		if x, err := a.SportEvents(t.Context(), "past", c.f, c.pages); err != nil || len(x.Events) != c.want || x.More != c.more || len(x.Leagues) != 1 || x.Leagues[0].Sport != "Combat" || !slices.Equal(x.Years, []string{"2026", "2025", "2024"}) && c.f.Sport != "Soccer" && c.f.League != "lg-1" {
			t.Errorf("%+v %+v %v", c, x, err)
		}
	}
	first, _ := a.SportEvents(t.Context(), "past", SportFilter{}, 1)
	if e := first.Events; e[0].ID != "ev-1" || e[1].ID != "ev-0" || e[2].ID != "ev-9" || e[3].ID != "old-00" {
		t.Error(e[0].ID, e[1].ID, e[2].ID, e[3].ID)
	}
	if last, _ := a.SportEvents(t.Context(), "past", SportFilter{Oldest: true}, 1); last.Events[0].ID != "old-59" || last.Events[1].ID != "old-58" || last.Total != 63 {
		t.Error(last.Events[0].ID, last.Total)
	}
	if e := a.event("ev-0"); e.Status != "skipped" {
		t.Fatal(e.Status, l.Begin)
	}
	if err := a.SearchEvent(t.Context(), "sam", "ev-0", ""); err != nil {
		t.Fatal(err)
	}
	if e := a.seek("ev-0"); e.Status != "available" || e.ByHand != 1 {
		t.Error(e.Status, e.Note, e.ByHand)
	}
	if e := a.event("ev-9"); e.Status != "skipped" {
		t.Error("only the one asked for should be looked for", e.Status)
	}
}

// What a combat league had long ago is listed too, and changes nothing about what's looked for or how it's sorted.
func TestHistory(t *testing.T) {
	list := append(fights(), fake.SportEvent("lg-000079", "first", "UFC 1 The Beginning", "1993-11-12", "", "", ""))
	for n := range 5 {
		list = append(list, fake.SportEvent("lg-000079", fmt.Sprintf("new-%d", n), fmt.Sprintf("UFC %d New vs Newer", 310+n), "2025-03-07", "22:00", "", ""))
	}
	for n := range 8 {
		on := fmt.Sprintf("2012-0%d-10", n+1)
		list = append(list, fake.SportEvent("lg-000079", fmt.Sprintf("fox-%d", n), fmt.Sprintf("UFC on FOX %d Some vs One", n+1), on, "22:00", "", ""), fake.SportEvent("lg-000079", fmt.Sprintf("night-%d", n), fmt.Sprintf("UFC %d This vs That", 150+n), on, "22:00", "", ""))
	}
	a := newArena(t, list, fake.Release{Title: "UFC.1.The.Beginning.1993.WEBRip.H264-Wiz", Hash: hash("a"), Size: 3e9, Cached: true}, fake.Release{Title: "UFC 1-100 in High Definition [1993-2009, MMA, HDTVRip 720p]", Hash: hash("b"), Size: 9e9, Cached: true})
	l := a.follow(Follow{ID: "lg-000079"})
	x, err := a.SportEvents(t.Context(), "archives", SportFilter{Words: "beginning 1993"}, 1)
	if err != nil || len(x.Events) != 1 || x.Events[0].Program != "UFC" || len(x.Reading) != 0 || !slices.Equal(x.Years, []string{"2012", "1993"}) || !x.Events[0].Archived {
		t.Fatalf("%+v %v", x, err)
	}
	if x, _ := a.SportEvents(t.Context(), "past", SportFilter{}, 1); len(x.Events) != 7 || x.Events[0].Archived {
		t.Error("old events belong in the archives only:", len(x.Events))
	}
	if e := a.event("fox-3"); e.Program != sports.Matchups && e.Program != sports.OneOffs {
		t.Error("a program of long ago only adds to the list of choices:", e.Program)
	}
	if e := a.event("night-3"); e.Program != "UFC" {
		t.Error(e.Program)
	}
	// Always search is about the last years, not about everything since 1993.
	for _, p := range l.Programs {
		if err := a.SetProgram(t.Context(), "sam", p.ID, ProgramOptions{Name: p.Name, Action: "grab", Always: true, Appears: p.Appears}); err != nil {
			t.Fatal(err)
		}
	}
	if e := a.event("ev-0"); e.Status != "wanted" {
		t.Error("an event from this year:", e.Status)
	}
	for _, id := range []string{"first", "night-3", "fox-3"} {
		if e := a.event(id); e.Status != "skipped" {
			t.Error(id, e.Status)
		}
	}
	if err := a.SearchEvent(t.Context(), "sam", "first", ""); err != nil {
		t.Fatal(err)
	}
	if e := a.seek("first"); e.Status != "available" || len(e.Files) != 1 || !strings.Contains(e.Files[0].Release, "Beginning") {
		t.Error(e.Status, e.Note, e.Files)
	}
	// A later reading of the schedule leaves the old ones alone, also when they can't be read again.
	a.w.Set(func(w *fake.World) { w.Schedule = fights() })
	a.now = a.now.AddDate(0, 4, 0)
	a.read()
	if e := a.event("first"); e.Status != "available" || e.Program != "UFC" {
		t.Error(e.Status, e.Program)
	}
	if x, _ := a.SportEvents(t.Context(), "archives", SportFilter{Year: "2012"}, 1); len(x.Events) != 16 {
		t.Error("old events went:", len(x.Events))
	}
}

// Asking for a whole program gets what isn't here yet, one search each, and what's still to come.
func TestWholeProgram(t *testing.T) {
	list := fights()
	for n := range 8 {
		list = append(list, fake.SportEvent("lg-000079", fmt.Sprintf("old-%d", n), fmt.Sprintf("UFC %d This vs That", 150+n), fmt.Sprintf("2012-0%d-10", n+1), "22:00", "", ""), fake.SportEvent("lg-000079", fmt.Sprintf("new-%d", n), fmt.Sprintf("UFC %d New vs Newer", 310+n), "2025-03-07", "22:00", "", ""))
	}
	a := newArena(t, list, fake.Release{Title: "UFC.150.This.vs.That.720p.WEB.h264", Hash: hash("a"), Size: 3e9, Cached: true}, fake.Release{Title: "UFC.151.This.vs.That.720p.WEB.h264", Hash: hash("b"), Size: 3e9, Cached: true})
	a.follow(Follow{ID: "lg-000079"})
	if err := a.SearchEvent(t.Context(), "sam", "old-0", ""); err != nil {
		t.Fatal(err)
	}
	had := a.seek("old-0")
	if had.Status != "available" {
		t.Fatal(had.Status, had.Note)
	}
	look := func() *ArchiveProgram {
		x, err := a.SportEvents(t.Context(), "archives", SportFilter{League: "lg-000079"}, 1)
		if err != nil || len(x.Programs) != 1 || x.Total != 8 {
			t.Fatalf("%+v %v", x, err)
		}
		return x.Programs[0]
	}
	p := look()
	if p.Name != "UFC" || p.Events != 8 || p.Ready != 1 || p.Queued != 0 || !p.Ahead {
		t.Fatalf("%+v", p)
	}
	off := ProgramOptions{Action: "skip", Appears: "movie"}
	if err := a.SetProgram(t.Context(), "sam", p.ID, off); err != nil {
		t.Fatal(err)
	}
	before := look()
	n, err := a.GetProgram(t.Context(), "sam", p.ID, "2012", false)
	if err != nil || n != 7 {
		t.Fatal("what's here isn't asked for again:", n, err)
	}
	if p := look(); p.Queued != 7 || p.Ahead || p.Left != before.Left-7 {
		t.Errorf("%+v", p)
	}
	if err := a.sportsDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e := a.event("old-1"); e.Status != "wanted" {
		t.Error("its age must not stop it before its turn:", e.Status, e.Note)
	}
	if e := a.seek("old-1"); e.Status != "available" || e.ByHand != 1 {
		t.Error(e.Status, e.ByHand)
	}
	if e := a.seek("old-2"); e.Status != "stopped" || e.ByHand != 1 {
		t.Error("one search each:", e.Status, e.ByHand)
	}
	if err := a.StopProgram(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	if p := look(); p.Queued != 0 || p.Ready != 2 {
		t.Errorf("%+v", p)
	}
	if e := a.event("old-5"); e.Status != "skipped" {
		t.Error(e.Status)
	}
	if e := a.event("ev-2"); e.Status != "skipped" {
		t.Error("new ones are off:", e.Status)
	}
	if n, err := a.GetProgram(t.Context(), "sam", p.ID, "", true); err != nil || n < 12 {
		t.Fatal("without a year, recent ones count too:", n, err)
	}
	if e := a.event("ev-2"); e.Status != "waiting" {
		t.Error("new ones should be looked for:", e.Status)
	}
	if e := a.event("old-0"); len(e.Files) != 1 || e.Files[0].Hash != had.Files[0].Hash {
		t.Error("the file that was there should stay")
	}
	// Events that are only kept for a while: what came from the archives stays.
	set, _ := a.SportSettings(t.Context())
	set.Keep = 30
	if _, err := a.SaveSportSettings(t.Context(), "sam", set); err != nil {
		t.Fatal(err)
	}
	if err := a.removeOld(t.Context()); err != nil {
		t.Fatal(err)
	}
	if e := a.event("old-0"); e.Status != "available" {
		t.Error(e.Status, e.Note)
	}
}

func TestPastEventsOfATeam(t *testing.T) {
	l := &Following{OnlyTeams: true, Teams: []SportTeam{{Name: "Philadelphia Eagles", Kind: "team"}}}
	if l.ours(&sports.Event{Name: "A vs B", Home: "Dallas Cowboys", Away: "Philadelphia Eagles"}) == "" || l.ours(&sports.Event{Name: "A vs B", Home: "Dallas Cowboys", Away: "New York Giants"}) != "" {
		t.Error("only games of the followed team belong in its list")
	}
}
