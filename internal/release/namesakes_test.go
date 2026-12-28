package release

import (
	"encoding/json"
	"testing"

	"cachearr/internal/adapter"
)

func TestNamesakes(t *testing.T) {
	dutch := adapter.Namesake{Year: 2011, First: "2011-01-31", Last: "2011-02-17", Seasons: 1, Ended: true}
	irish := adapter.Namesake{Ended: true}
	running := adapter.Namesake{Year: 2015, First: "2015-05-01", Seasons: 9}
	for name, c := range map[string]struct {
		votes   int
		leading bool
		others  []adapter.Namesake
		release string
		want    string // the title's row, the reason it's refused, or empty
	}{
		"long over":                  {694, true, []adapter.Namesake{dutch, irish}, "Daily.2024.02.03.Some.Guest.1080p.WEB", ""},
		"was on that day":            {694, true, []adapter.Namesake{{Year: 2011, First: "2011-01-31", Last: "2024-02-01", Ended: true}}, "Daily.2024.02.03.1080p.WEB", "Could be the 2011 show of the same name"},
		"hadn't started":             {694, true, []adapter.Namesake{{Year: 2025, First: "2025-01-01"}}, "Daily.2024.02.03.1080p.WEB", ""},
		"still on":                   {694, true, []adapter.Namesake{dutch, running}, "Daily.2024.02.03.1080p.WEB", "Could be the 2015 show of the same name"},
		"undated, about as known":    {5, true, []adapter.Namesake{{Votes: 4, Ended: true}}, "Daily.2024.02.03.1080p.WEB", "Could be another show of the same name"},
		"a number says less":         {694, true, []adapter.Namesake{dutch}, "Daily.S02E03.1080p.WEB", "Could be the 2011 show of the same name"},
		"a season it never had":      {694, true, []adapter.Namesake{dutch}, "Daily.S03E03.1080p.WEB", ""},
		"seasons it never had":       {694, true, []adapter.Namesake{dutch}, "Daily.S01-S03.1080p.WEB", ""},
		"the other is bigger":        {5, false, []adapter.Namesake{{Year: 2015, Votes: 9}}, "Daily.S03E03.1080p.WEB", "This could be the 2015 show of the same name. The release doesn't say which one it is."},
		"the other is bigger, ended": {5, false, []adapter.Namesake{{Year: 2011, Votes: 9, Last: "2011-02-17", Ended: true}}, "Daily.2024.02.03.1080p.WEB", ""},
	} {
		s := series(adapter.Show{Title: "Daily", Year: 1996, Language: "en", Votes: c.votes, Leading: c.leading, Namesakes: c.others, Stage: "Returning Series"}, "daily", 5, 5, 5, 5)
		v, _ := s.Judge(adapter.Release{Title: c.release, Size: 9e9}, BuiltIn()[0], []string{"en"})
		got := v.Rejected
		for _, p := range v.Points {
			if p.Label == "Title" {
				got += p.Value
			}
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	var old adapter.Show // as saved before the dates were known
	if err := json.Unmarshal([]byte(`{"namesakes":[2011,0]}`), &old); err != nil || len(old.Namesakes) != 2 || old.Namesakes[0].Year != 2011 || old.Namesakes[1].Votes == 0 {
		t.Error(err, old.Namesakes)
	}
	b, _ := json.Marshal(dutch)
	var back adapter.Namesake
	if json.Unmarshal(b, &back); back != dutch {
		t.Error(string(b), back)
	}
}
