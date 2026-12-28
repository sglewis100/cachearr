package api

import (
	"encoding/json"
	"strings"
	"testing"

	"cachearr/internal/events"
)

func TestFindActivity(t *testing.T) {
	a := newApp(t)
	admin := a.admin()
	full, _ := a.user(admin, "fay", "full")
	full.want(403, "POST", "/api/activity/search", events.Filter{})
	full.want(403, "GET", "/api/activity/people", nil)
	for _, x := range [][3]string{{"fay", "movie.added", "Elf"}, {"Cachearr", "movie.linked", "Elf"}, {"fay", "movie.removed", "100%_Wolf"}, {"gone", "movie.added", "Up"}} {
		if err := events.Add(t.Context(), a.db, x[0], x[1], x[2], "a Release"); err != nil {
			t.Fatal(err)
		}
	}
	find := func(f events.Filter) string {
		code, text := admin.do("POST", "/api/activity/search", f)
		var l []events.Event
		if err := json.Unmarshal([]byte(text), &l); err != nil || code != 200 {
			t.Fatal(code, text)
		}
		var out []string
		for _, e := range l {
			if strings.HasPrefix(e.Action, "movie.") {
				out = append(out, e.Actor+" "+e.Action+" "+e.Subject)
			}
		}
		return strings.Join(out, ", ")
	}
	const up, wolf, linked, added = "gone movie.added Up", "fay movie.removed 100%_Wolf", "Cachearr movie.linked Elf", "fay movie.added Elf"
	word := func(s string, actions ...string) events.Word { return events.Word{Text: s, Actions: actions} }
	for n, c := range []struct {
		f    events.Filter
		want string
	}{
		{events.Filter{}, up + ", " + wolf + ", " + linked + ", " + added},
		{events.Filter{Actor: "fay"}, wolf + ", " + added},
		{events.Filter{Actions: []string{"movie.added"}}, up + ", " + added},
		{events.Filter{Words: []events.Word{word("elf")}}, linked + ", " + added},
		{events.Filter{Words: []events.Word{word("elf"), word("linked", "movie.linked")}}, linked},
		{events.Filter{Words: []events.Word{word("0%_")}}, wolf},
		{events.Filter{Words: []events.Word{word("f_y")}}, ""},
		{events.Filter{Words: []events.Word{word("(deleted)")}}, up},
		{events.Filter{To: 1000}, ""},
		{events.Filter{From: 1000, Words: []events.Word{word("release")}, Actor: "gone"}, up},
	} {
		if got := find(c.f); got != c.want {
			t.Errorf("%d: got %s, want %s", n, got, c.want)
		}
	}
	// Only people who are still there can be linked to, and never Cachearr itself.
	_, text := admin.do("POST", "/api/activity/search", events.Filter{})
	var l []events.Event
	if err := json.Unmarshal([]byte(text), &l); err != nil {
		t.Fatal(err)
	}
	for _, e := range l {
		if gone := e.Actor == "gone" || e.Actor == events.System; gone != (e.ActorID == "") || e.Title != "" || (e.Action == "user.created") != (e.SubjectID != "") {
			t.Errorf("%+v", e)
		}
	}
	if _, x := admin.do("GET", "/api/activity/people", nil); !strings.Contains(x, `{"username":"gone","name":"","deleted":true}`) || strings.Count(x, "deleted") != 1 || !strings.Contains(x, `"Cachearr"`) {
		t.Error(x)
	}
}
