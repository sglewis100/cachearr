package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/integrations"
)

func TestSubtitlesFollowTheirVideo(t *testing.T) {
	h := newHome(t, append(three(), pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "e", true, episodeFiles(1, 1, 2, 3, 4)...))...)
	m := h.look(h.add(bunny).ID, "", false)
	dir := filepath.Join(h.library, folder)
	write := func() {
		for _, f := range []string{"Big Buck Bunny (2008) {tmdb-10378}.en.srt", "Big Buck Bunny (2008) {tmdb-10378}.fr.forced.ass", "Big Buck Bunny (2008) {tmdb-10378}.txt", "Other.en.srt"} {
			if err := os.WriteFile(filepath.Join(dir, f), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	left := func() (n int) {
		for _, f := range []string{"Big Buck Bunny (2008) {tmdb-10378}.en.srt", "Big Buck Bunny (2008) {tmdb-10378}.fr.forced.ass"} {
			if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
				n++
			}
		}
		for _, f := range []string{"Big Buck Bunny (2008) {tmdb-10378}.txt", "Other.en.srt"} {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Error("removed a file that isn't the movie's subtitles", f)
			}
		}
		return
	}
	write()
	if h.look(m.ID, hash("c"), true); left() != 2 {
		t.Error("nothing looks for subtitles, so they should stay")
	}
	i, err := h.conn.Save(t.Context(), "sam", "", integrations.Input{Type: "finder", Values: adapter.Values{"replace": "false"}})
	if err != nil {
		t.Fatal(err)
	}
	if h.look(m.ID, hash("b"), true); left() != 2 {
		t.Error("an admin said to keep them")
	}
	if _, err := h.conn.Save(t.Context(), "sam", i.ID, integrations.Input{Values: adapter.Values{"replace": "true"}}); err != nil {
		t.Fatal(err)
	}
	if h.look(m.ID, hash("b"), true); left() != 2 {
		t.Error("the same release still fits them")
	}
	if h.look(m.ID, hash("c"), true); left() != 0 {
		t.Error("another release was linked")
	}
	write()
	if err := h.Remove(t.Context(), "sam", m.ID); err != nil || left() != 0 {
		t.Error("the movie was removed", err)
	}

	d := h.hunt(h.addShow("first").ID, anySeason, 0, "")
	link := d.season(1).Episodes[0].link
	sub := strings.TrimSuffix(link, ".mkv") + ".en.srt"
	os.WriteFile(sub, nil, 0o644)
	if err := h.RemoveShow(t.Context(), "sam", d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(filepath.Dir(link))); !os.IsNotExist(err) {
		t.Error("the show's folder should be gone", err)
	}
}

func TestNumbersStay(t *testing.T) {
	h := newHome(t, append(three(), pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "e", true, episodeFiles(1, 1, 2, 3, 4)...))...)
	id := h.add(bunny).ID
	movies := func() []NumberedMovie {
		t.Helper()
		l, err := h.NumberedMovies(t.Context(), 0)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if len(movies()) != 0 {
		t.Error("it has no file yet")
	}
	h.look(id, "", false)
	a := movies()[0]
	h.look(id, hash("c"), true)
	b := movies()[0]
	if a.ID < 1 || a.ID != b.ID || a.Video.ID == b.Video.ID || !strings.Contains(b.Video.Release, "OKAY") || !strings.HasSuffix(b.Video.Path, "(2008) {tmdb-10378}.mkv") {
		t.Errorf("%+v %+v", a, b)
	}
	h.Remove(t.Context(), "sam", id)
	h.look(h.add(bunny).ID, "", false)
	if c := movies()[0]; c.ID == a.ID {
		t.Error("a number was used twice")
	}

	d := h.hunt(h.addShow("first").ID, anySeason, 0, "")
	shows, err := h.NumberedShows(t.Context(), 0)
	if err != nil || len(shows) != 1 || shows[0].Episodes != 4 {
		t.Fatal(shows, err)
	}
	es, err := h.NumberedEpisodes(t.Context(), shows[0].ID, 0, 0)
	if err != nil || len(es) != 4 || es[1].Number != 2 || es[1].Video.Release != "Open.Show.S01E02" || es[1].Video.Path != d.season(1).Episodes[1].link {
		t.Fatalf("%+v %v", es, err)
	}
	if one, _ := h.NumberedEpisodes(t.Context(), 0, 0, es[2].Video.ID); len(one) != 1 || one[0].ID != es[2].ID {
		t.Error(one)
	}
	if none, _ := h.NumberedShows(t.Context(), es[0].ID); len(none) != 0 {
		t.Error("an episode's number isn't a show's", none)
	}
}

func TestCalendar(t *testing.T) {
	h := newHome(t, append(three(), pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "e", true, episodeFiles(1, 1, 2, 3)...))...)
	m := h.look(h.add(bunny).ID, "", false)
	d := h.hunt(h.addShow("first").ID, anySeason, 0, "")
	pilot, last := d.season(1).Episodes[0], d.season(1).Episodes[3]
	get := func(from, to string) []Date {
		t.Helper()
		l, err := h.Calendar(t.Context(), from, to)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := get(pilot.Aired, pilot.Aired); len(l) != 1 || l[0].ID != d.ID || l[0].Season != 1 || l[0].Number != 1 || l[0].Status != "ready" || l[0].Name != "Pilot" {
		t.Errorf("%+v", l)
	}
	if l := get(last.Aired, last.Aired); !slices.ContainsFunc(l, func(x Date) bool { return x.Number == 4 && x.Status == "missing" }) {
		t.Errorf("%+v", l)
	}
	if _, err := h.db.Exec(`UPDATE movies SET data=json_set(data,'$.cinema','2030-01-05','$.digital','2030-02-01','$.physical','2030-02-01')`); err != nil {
		t.Fatal(err)
	}
	if l := get("2030-01-01", "2030-02-01"); len(l) != 3 || l[0].Release != "cinema" || l[0].ID != m.ID || l[2].Release != "physical" || l[2].Status != "ready" {
		t.Errorf("%+v", l)
	}
	if l := get("2030-01-06", "2030-01-31"); len(l) != 0 {
		t.Error(l)
	}
	for _, x := range [][2]string{{"", "2030-01-01"}, {"2030-01-01", "x"}, {"2030-01-02", "2030-01-01"}, {"2030-01-01", "2031-01-01"}} {
		if _, err := h.Calendar(t.Context(), x[0], x[1]); err == nil {
			t.Error("accepted", x)
		}
	}
}
