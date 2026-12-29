package release

import (
	"fmt"
	"testing"

	"cachearr/internal/adapter"
)

func seasonOf(n int, titles []string, long map[int]int, runtime int) (out []Slot) {
	for i, t := range titles {
		m := runtime
		if long[i+1] > 0 {
			m = long[i+1]
		}
		out = append(out, Slot{Ref: Ref{n, i + 1}, Runtime: m, Aired: true, Title: t})
	}
	return
}

func named2(format string, from, to int) (out []adapter.File) {
	for n := from; n <= to; n++ {
		out = append(out, adapter.File{Name: fmt.Sprintf(format, n), Size: 1e9 + int64(n)})
	}
	return
}

func pilots() *Series {
	slots := seasonOf(3, []string{"Steps in the Dark", "The Box of Fate", "The Long Way", "Ghosts (1)", "Ghosts (2)", "Last Day"}, map[int]int{1: 44}, 24)
	return NewSeries(&adapter.Show{Title: "Star Pilots", Year: 2014, Language: "en", Runtime: 24}, "standard", slots)
}

func crypt() *Series {
	slots := seasonOf(1, []string{"The Man of Death / And All Night Long / Dig That Dog... He's Gone", "Only Skin Deep", "Come Back to Me", "Collection Done"}, map[int]int{1: 76}, 28)
	return NewSeries(&adapter.Show{Title: "Tales of the Vault", Year: 1989, Language: "en", Runtime: 28}, "standard", slots)
}

func shown(x *Sorted) string {
	out := ""
	for n := 1; n < 30; n++ {
		for season := range 6 {
			r := Ref{season, n}
			if f, ok := x.Files[r]; ok {
				out += fmt.Sprintf("%d=%d", n, f.Size-1e9)
				for _, p := range x.Parts[r][min(1, len(x.Parts[r])):] {
					out += fmt.Sprintf("+%d", p.Size-1e9)
				}
				if x.Part[r] != "" {
					out += "?"
				}
				out += " "
			}
		}
	}
	return out
}

func TestEpisodesInSeveralFiles(t *testing.T) {
	f := func(names ...string) (out []adapter.File) {
		for n, name := range names {
			out = append(out, adapter.File{Name: name, Size: 1e9 + int64(n+1)})
		}
		return
	}
	for name, c := range map[string]struct {
		s     *Series
		title string
		files []adapter.File
		want  string
		sure  bool
	}{
		"part numbers": {pilots(), "Star.Pilots.S03.1080p.BluRay.REMUX.AVC-NOGRP", f("Star.Pilots.S03E01.Steps.in.the.Dark.Part.1.1080p.BluRay.mkv", "Star.Pilots.S03E02.Steps.in.the.Dark.Part2.1080p.BluRay.mkv", "Star.Pilots.S03E03.The.Box.of.Fate.1080p.BluRay.mkv", "Star.Pilots.S03E05.Ghosts.Part.1.1080p.BluRay.mkv", "Star.Pilots.S03E06.Ghosts.Part.2.1080p.BluRay.mkv"), "1=1+2 2=3 4=4 5=5 ", false},
		"brackets":     {pilots(), "Star Pilots Season 3", f("Star Pilots (2014) - S03E01 - Steps in the Dark (1) (1080p BluRay x265 RC).mkv", "Star Pilots (2014) - S03E02 - Steps in the Dark (2) (1080p BluRay x265 RC).mkv", "Star Pilots (2014) - S03E03 - The Box of Fate (1080p).mkv"), "1=1+2 2=3 ", false},
		"stories":      {crypt(), "Tales.of.the.Vault.S01.1080p.AMZN.WEB-DL", f("S01E01.The.Man.of.Death.mkv", "S01E02.And.All.Night.Long.mkv", "S01E03.Dig.That.Dog....Hes.Gone.mkv", "S01E04.Only.Skin.Deep.mkv", "S01E05.Come.Back.to.Me.mkv", "S01E06.Collection.Done.mkv"), "1=1+2+3 2=4 3=5 4=6 ", true},
		"one missing":  {crypt(), "Tales.of.the.Vault.S01.1080p.AMZN.WEB-DL", f("S01E01.The.Man.of.Death.mkv", "S01E02.And.All.Night.Long.mkv", "S01E04.Only.Skin.Deep.mkv"), "1=1? 2=3 ", false},
		"by count":     {pilots(), "Star.Pilots.S03.1080p.BluRay.x264-SPR", named2("star.pilots.s03e%02d.1080p.bluray.x264-spr.mkv", 1, 7), "1=1+2 2=3 3=4 4=5 5=6 6=7 ", true},
		"three each":   {crypt(), "Tales.of.the.Vault.S01.1080p.WEB.H264-OUT", named2("Tales.of.the.Vault.S01E%02d.1080p.WEB.H264-OUT.mkv", 1, 6), "1=1+2+3 2=4 3=5 4=6 ", true},
		"as on TMDB":   {pilots(), "Star.Pilots.S03.1080p.WEB-DL", named2("star.pilots.s03e%02d.1080p.web.mkv", 1, 6), "1=1 2=2 3=3 4=4 5=5 6=6 ", false},
		"wrong count":  {pilots(), "Star.Pilots.S03.1080p.WEB-DL", named2("star.pilots.s03e%02d.1080p.web.mkv", 1, 5), "1=1 2=2 3=3 4=4 5=5 ", false},
		"whole":        {crypt(), "Tales.of.the.Vault.S01.1080p.WEB", f("Tales.of.the.Vault.S01E01.The.Man.of.Death.And.All.Night.Long.Dig.That.Dog.Hes.Gone.1080p.mkv", "Tales.of.the.Vault.S01E02.Only.Skin.Deep.1080p.mkv"), "1=1 2=2 ", false},
	} {
		x := c.s.Sort(c.files, c.title)
		if got := shown(x); got != c.want || x.Sure != c.sure {
			t.Errorf("%s: %q %v, want %q", name, got, x.Sure, c.want)
		}
	}
	x := pilots().Sort(f("Star.Pilots.S03E01.Steps.in.the.Dark.Part.1.mkv", "Star.Pilots.S03E02.Steps.in.the.Dark.Part.2.mkv"), "Star.Pilots.S03")
	if x.Size(Ref{3, 1}) != 2e9+3 {
		t.Error(x.Size(Ref{3, 1}))
	}
}

func TestReleaseOfOnePart(t *testing.T) {
	p := Profile{MaxGB: 100}
	s := pilots()
	v, refs := s.Judge(adapter.Release{Title: "Star.Pilots.S03E01.Steps.in.the.Dark.Part.1.1080p.WEB-DL", Size: 2e9}, p, []string{"en"})
	if v.Rejected != "" || len(refs) != 1 || refs[0] != (Ref{3, 1}) || v.Points[len(v.Points)-1].Label != "Episode Parts" {
		t.Error(v, refs)
	}
	if v, _ := s.Judge(adapter.Release{Title: "Star.Pilots.S03E02.Steps.in.the.Dark.Part.2.1080p.WEB-DL", Size: 2e9}, p, []string{"en"}); v.Rejected != "This is only part 2 of 2." {
		t.Error(v)
	}
	if v, refs := s.Judge(adapter.Release{Title: "Star.Pilots.S03E04.Ghosts.Part.1.1080p.WEB-DL", Size: 2e9}, p, []string{"en"}); v.Rejected != "" || refs[0].Number != 4 {
		t.Error(v, refs)
	}
}

func TestShortTitlesBeatNumbers(t *testing.T) {
	slots := seasonOf(1, []string{"Emissary", "Past Prologue", "A Man Alone", "Babel", "Captive Pursuit", "Q-Less", "Dax", "The Passenger"}, nil, 45)
	s := NewSeries(&adapter.Show{Title: "Deep Station", Year: 1993, Language: "en", Runtime: 45}, "standard", slots)
	if refs, _ := s.Look("Deep Station - S01E08 - Dax.mkv", "Deep.Station.S01.1080p.WEB-DL"); len(refs) != 1 || refs[0].Number != 7 {
		t.Error(refs)
	}
	if refs, _ := s.Look("Deep Station - S01E02 - Past Prologue.mkv", "Deep.Station.S01.1080p.WEB-DL"); refs[0].Number != 2 {
		t.Error(refs)
	}
}

func TestYearsOfAnotherShow(t *testing.T) {
	slots := seasonOf(1, []string{"Shatterday", "Nightcrawlers"}, nil, 49)
	s := NewSeries(&adapter.Show{Title: "The Dusk Zone", Year: 1985, Language: "en", Runtime: 49, Namesakes: []adapter.Namesake{{Year: 2019}}}, "standard", slots)
	p := Profile{MaxGB: 100}
	for title, ok := range map[string]bool{"The Dusk Zone (2019-20).S01E01-E02.1080p": false, "The Dusk Zone (2019) S01E01 1080p": false, "The Dusk Zone (1985-1989) S01 1080p": true, "The Dusk Zone (1987-88) S01 1080p": true} {
		if v, _ := s.Judge(adapter.Release{Title: title, Size: 9e9}, p, []string{"en"}); (v.Rejected == "") != ok {
			t.Errorf("%s: %+v", title, v)
		}
	}
}

func TestOneFileWithBothParts(t *testing.T) {
	s := pilots()
	for name, want := range map[string][]string{
		"both numbers":            {"Star Pilots S03E01E02 Steps in the Dark (1) .mkv", "Star Pilots S03E03 The Box of Fate.mkv", "Star Pilots S03E04 The Long Way.mkv"},
		"both numbers, no part":   {"Star Pilots S03E01E02 Steps In Dark.mkv", "Star Pilots S03E03 The Box of Fate.mkv", "Star Pilots S03E04 The Long Way.mkv"},
		"a gap after the first":   {"Star Pilots - S03E01 - Steps in the Dark (1).mkv", "Star Pilots - S03E03 - The Box of Fate.mkv", "Star Pilots - S03E04 - The Long Way.mkv"},
		"only the first of a few": {"Star Pilots - S03E01 - Steps in the Dark (1).mkv"},
	} {
		var files []adapter.File
		for n, f := range want {
			files = append(files, adapter.File{Name: f, Size: 1e9 + int64(n+1)})
		}
		got, expect := shown(s.Sort(files, "Star.Pilots.S03.1080p.WEB")), "1=1 2=2 3=3 "
		switch name {
		case "both numbers, no part":
			expect = "2=2 3=3 " // not its title, so it can't be told
		case "only the first of a few":
			expect = "1=1? "
		}
		if got != expect {
			t.Errorf("%s: got %q, want %q", name, got, expect)
		}
	}
	if v, _ := s.Judge(adapter.Release{Title: "Star.Pilots.S03E01E02.Steps.in.the.Dark.(1).1080p.WEB.x264", Size: 2e9}, BuiltIn()[0], []string{"en"}); v.Rejected != "" {
		t.Error(v.Rejected)
	}
}
