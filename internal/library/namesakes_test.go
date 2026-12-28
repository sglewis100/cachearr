package library

import (
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
)

func TestLearnsAboutNamesakes(t *testing.T) {
	h := newHome(t)
	h.w.Set(func(w *fake.World) {
		w.Twins = []map[string]any{
			{"id": 1, "name": "The Open Show", "first_air_date": "2011-01-31", "last_air_date": "2011-02-17", "status": "Canceled", "vote_count": 2, "seasons": []any{map[string]any{"season_number": 1}}},
			{"id": 2, "name": "Open Show", "first_air_date": "", "last_air_date": nil, "status": "Ended"},
			{"id": 3, "name": "Open Show Extra", "status": "Ended"},
		}
	})
	x := h.addShow("first")
	want := []adapter.Namesake{{Year: 2011, Votes: 2, First: "2011-01-31", Last: "2011-02-17", Seasons: 1, Ended: true}, {Ended: true}}
	if got := x.Info.Namesakes; len(got) != 2 || got[0] != want[0] || got[1] != want[1] || !x.Info.Leading {
		t.Errorf("%+v", x.Info.Namesakes)
	}
}
