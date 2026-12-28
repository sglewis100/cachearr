package library

import (
	"strings"
	"testing"
	"time"

	"cachearr/internal/events"
)

func TestShowHistory(t *testing.T) {
	h := newHome(t, pack("Open.Show.S01.1080p.WEB-DL.H264-GOOD", "a", true, episodeFiles(1, 1, 2, 3, 4)...))
	d := h.addShow("all")
	h.hunt(d.ID, 1, 0, "")
	if err := h.Want(t.Context(), "sam", d.ID, 1, 2, false); err != nil {
		t.Fatal(err)
	}
	if err := h.Want(t.Context(), "sam", d.ID, 1, 0, true); err != nil {
		t.Fatal(err)
	}
	actions := func(season, number int) string {
		list, err := h.ShowHistory(t.Context(), d.ID, season, number)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range list {
			if strings.HasPrefix(e.Action, "show.") {
				out = append(out, strings.TrimPrefix(e.Action, "show."))
			}
		}
		return strings.Join(out, " ")
	}
	check := func(season, number int, want string) {
		t.Helper()
		if got := actions(season, number); got != want {
			t.Errorf("%dx%d: %q, want %q", season, number, got, want)
		}
	}
	check(0, 0, "wanted unwanted linked added")
	check(1, 2, "wanted unwanted linked")
	check(1, 1, "wanted linked")
	check(2, 1, "")

	// Entries from before episodes were noted.
	old := func(action, detail string) {
		if err := events.AddFor(t.Context(), h.db, d.ID, "sam", action, "Open Show", detail); err != nil {
			t.Fatal(err)
		}
	}
	h.db.Exec("INSERT INTO episode_copies(show_id,season,number,service_id,service,hash,title,target,size,score,points,manual,added,linked_at) VALUES(?,2,1,'','','','Old_One','',1,1,'[]',0,0,?)", d.ID, time.Now().Unix())
	old("show.linked", "Season 2, episode 1: Old_One on TorBox")
	old("show.linked", "Season 2, episode 1: OldXOne on TorBox")
	old("show.trimmed", "Season 2, episodes 1 to 2")
	old("show.wanted", "season 2, episode 11")
	old("show.wanted", "season 2")
	check(2, 1, "wanted trimmed linked")
	check(2, 2, "wanted trimmed")
	check(2, 3, "wanted")
	if _, err := h.ShowHistory(t.Context(), "nope", 0, 0); err != ErrNotFound {
		t.Error(err)
	}
}
