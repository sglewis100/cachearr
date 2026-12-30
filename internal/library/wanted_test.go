package library

import (
	"slices"
	"strings"
	"testing"
)

func TestWantedList(t *testing.T) {
	h := newHome(t, singlesOf()[:2]...)
	x := h.addShow("all")
	h.hunt(x.ID, 1, 0, "")
	m := h.look(h.add(bunny).ID, "", false)
	list, err := h.Wanted(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	show := h.see(x.ID)
	want := []int{}
	for _, season := range show.Seasons {
		for _, e := range season.Episodes {
			if e.link == "" && e.Status == "missing" {
				want = append(want, e.Season*100+e.Number)
			}
		}
	}
	var got []int
	for _, w := range list[1:] {
		if w.Kind != "episode" || w.ID != x.ID || w.Aired == "" || w.Name == "" {
			t.Errorf("%+v", w)
		}
		got = append(got, w.Season*100+w.Number)
	}
	if list[0].Kind != "movie" || list[0].ID != m.ID || list[0].Note == "" || list[0].Searched == 0 || len(got) == 0 || !slices.Equal(got, want) {
		t.Errorf("%+v, want %v", list, want)
	}
	// An episode nobody wants isn't missing.
	h.db.Exec("UPDATE episodes SET wanted=0 WHERE show_id=?", x.ID)
	if list, _ = h.Wanted(t.Context()); len(list) != 1 {
		t.Errorf("%+v", list)
	}
}

func TestBlacklist(t *testing.T) {
	h := newHome(t)
	m := h.add(bunny)
	now := h.Now().Unix()
	for _, v := range [][]any{
		{"torbox", "a", now + 3600, "It couldn't be read.", "Some.Movie.2160p-A", 1, now - 10},
		{"torbox", "b", now - 3600, "It couldn't be read.", "Over.Already-B", 1, now},
		{"realdebrid", "c", 0, "Real-Debrid doesn't allow this release.", "Refused.Movie-C", 0, now - 20},
		{"torbox", "d", now + 3600, "Waiting.", "No.Strikes-D", 0, now},
	} {
		if _, err := h.db.Exec("INSERT INTO avoid(service,hash,until,reason,title,strikes,struck_at) VALUES(?,?,?,?,?,?,?)", v...); err != nil {
			t.Fatal(err)
		}
	}
	h.db.Exec("INSERT INTO wrong_releases VALUES(?,0,0,'e','Wrong.Bunny-E','sam',?)", m.ID, now-5)
	h.db.Exec("INSERT INTO wrong_releases VALUES('gone',0,0,'f','Of.A.Removed.Title-F','sam',?)", now)
	see := func(q, kind string, skip int) string {
		t.Helper()
		b, err := h.Blacklisted(t.Context(), q, kind, skip)
		if err != nil {
			t.Fatal(err)
		}
		if b.Counts["now"] != 1 || b.Counts["wrong"] != 1 || b.Counts["good"] != 1 {
			t.Errorf("%+v", b.Counts)
		}
		out := ""
		for _, a := range b.Items {
			out += a.Hash
			if a.Wrong && (a.For != "movies/"+m.ID || !strings.Contains(a.Reason, "sam")) {
				t.Errorf("%+v", a)
			}
		}
		return out
	}
	for _, x := range []struct {
		q, kind string
		skip    int
		want    string
	}{{"", "", 0, "eac"}, {"", "open", 0, "ea"}, {"", "good", 0, "c"}, {"some-movie", "", 0, "a"}, {"bunny SAM", "", 0, "e"}, {"100%", "", 0, ""}, {"", "", 2, "c"}} {
		if got := see(x.q, x.kind, x.skip); got != x.want {
			t.Errorf("%+v: %s", x, got)
		}
	}
}
