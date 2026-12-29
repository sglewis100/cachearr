package release

import (
	"encoding/json"
	"fmt"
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
	amazing := series(adapter.Show{Title: "Amazing Stories", Year: 1985, Language: "en", Votes: 5, Namesakes: []adapter.Namesake{{Year: 2020, Votes: 9, Seasons: 1, Ended: true}}, Stage: "Ended"}, "standard", 5, 5)
	for name, c := range map[string]struct {
		want string
		refs int
	}{
		"Amazing Stories 1985  Complete Seasons 1 and 2 DVDRip x264 [i_c]": {"", 10},
		"Amazing Stories (1985) The Complete Series S01-S02 DVDRip x264":   {"", 10},
		"Amazing Stories S01 [1985-86] (Complete) 720p WEB-DL MP4":         {"", 5},
		"Amazing Stories S01 (1985) 720p WEB-DL":                           {"", 5},
		"Amazing Stories S01 [2020] 720p WEB-DL":                           {"This could be the 2020 show of the same name. The release doesn't say which one it is.", 5},
		"Amazing Stories S01 [Complete] 720p WEB-DL":                       {"This could be the 2020 show of the same name. The release doesn't say which one it is.", 5},
		"Amazing Stories 2020 Complete Season 1 720p WEB-DL":               {"This is the 2020 show, not the 1985 one.", 5},
		"Other Stories 1985 Complete Seasons 1 and 2 DVDRip":               {"The title doesn't match.", 10},
	} {
		if v, refs := amazing.Judge(adapter.Release{Title: name, Size: 9e9}, BuiltIn()[0], []string{"en"}); v.Rejected != c.want || len(refs) != c.refs {
			t.Errorf("%s: %q covers %d, want %q covers %d", name, v.Rejected, len(refs), c.want, c.refs)
		}
	}
	mini := series(adapter.Show{Title: "Star Fleet", Aliases: []string{"Star Fleet: The Miniseries"}, Year: 2003, Language: "en", Votes: 5, Namesakes: []adapter.Namesake{{Year: 1978, Votes: 3}, {Year: 2004, Votes: 9}}, Stage: "Ended"}, "standard", 2, 0)
	for name, want := range map[string]string{
		"Star Fleet (1978) S01 (1080p BluRay x265)":              "This is the 1978 show, not the 2003 one.",
		"Star Fleet 1978 S01 1080p BluRay":                       "This is the 1978 show, not the 2003 one.",
		"Star Fleet S01 1080p BluRay":                            "This could be the 2004 show of the same name. The release doesn't say which one it is.",
		"Star Fleet The Miniseries S01E01 Part 1 1080p AMZN WEB": "",
		"Star Fleet (2003) S01 1080p BluRay":                     "",
	} {
		if v, _ := mini.Judge(adapter.Release{Title: name, Size: 9e9}, BuiltIn()[0], []string{"en"}); v.Rejected != want {
			t.Errorf("%s: %q, want %q", name, v.Rejected, want)
		}
	}
	files := func(n int) (out []adapter.File) {
		for i := range n {
			out = append(out, adapter.File{Name: fmt.Sprintf("Star.Fleet.2003.S01E%02d.mkv", i+1), Size: 1})
		}
		return out
	}
	if a, b := mini.Files(files(13), "Star Fleet 2003 S01"), mini.Files(files(2), "Star Fleet 2003 S01"); len(a) != 0 || len(b) != 2 {
		t.Error("a longer show's files were taken for this one's", a, b)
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
