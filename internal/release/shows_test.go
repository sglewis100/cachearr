package release

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

func TestParseShow(t *testing.T) {
	for name, want := range map[string]struct {
		title string
		n     Numbers
		info  Info
	}{
		"Severance.S02E05.Trojans.Horse.2160p.ATVP.WEB-DL.DDP5.1.Atmos.DV.HDR.H.265-FLUX": {"Severance", Numbers{Season: 2, Episodes: []int{5}}, Info{Resolution: 2160, Source: "WEB-DL", HDR: "DV + HDR", Codec: "H.265", Audio: "Atmos", Group: "FLUX"}},
		"The.Office.US.S03.1080p.BluRay.x265-Silence":                                     {"The Office US", Numbers{Seasons: []int{3}}, Info{Resolution: 1080, Source: "BluRay", Codec: "H.265", Group: "Silence"}},
		"Show Name S01-S05 Complete 720p WEB-DL x264":                                     {"Show Name", Numbers{Seasons: []int{1, 2, 3, 4, 5}}, Info{Resolution: 720, Source: "WEB-DL", Codec: "H.264"}},
		"Show.Name.S01E01E02.1080p.WEB.h264-ETHEL":                                        {"Show Name", Numbers{Season: 1, Episodes: []int{1, 2}}, Info{Resolution: 1080, Source: "WEB-DL", Codec: "H.264", Group: "ETHEL"}},
		"Show.Name.S01E01-E03.1080p.HDTV.x264":                                            {"Show Name", Numbers{Season: 1, Episodes: []int{1, 2, 3}}, Info{Resolution: 1080, Source: "HDTV", Codec: "H.264"}},
		"Show.Name.S01E05-720p.WEBRip":                                                    {"Show Name", Numbers{Season: 1, Episodes: []int{5}}, Info{Resolution: 720, Source: "WEBRip"}},
		"Show Name 4x07 HDTV XviD-LOL":                                                    {"Show Name", Numbers{Season: 4, Episodes: []int{7}}, Info{Resolution: 480, Source: "HDTV", Codec: "Old", Group: "LOL"}},
		"The.Daily.Show.2026.12.17.Guest.Name.1080p.WEB.h264-EDITH":                       {"The Daily Show", Numbers{Date: "2026-12-17"}, Info{Resolution: 1080, Source: "WEB-DL", Codec: "H.264", Group: "EDITH"}},
		"[SubsPlease] Sousou no Frieren - 28 (1080p) [A1B2C3D4]":                          {"Sousou no Frieren", Numbers{Running: []int{28}}, Info{Resolution: 1080}},
		"[Group] Some Anime S2 - 05 (BD 1080p HEVC)":                                      {"Some Anime", Numbers{Season: 2, Episodes: []int{5}}, Info{Resolution: 1080, Source: "BluRay", Codec: "H.265"}},
		"[Group] Some Anime (01-24) [BD 1080p x265]":                                      {"Some Anime", Numbers{Running: span(1, 24)}, Info{Resolution: 1080, Source: "BluRay", Codec: "H.265"}},
		"Battlestar Galactica (2004) Season 1 Complete 1080p BluRay":                      {"Battlestar Galactica (2004)", Numbers{Seasons: []int{1}}, Info{Year: 2004, Resolution: 1080, Source: "BluRay"}},
		"Show.Name.S02.DD5.1x264.1080p.WEB":                                               {"Show Name", Numbers{Seasons: []int{2}}, Info{Resolution: 1080, Source: "WEB-DL", Audio: "Surround"}},
		"1923.S01E02.1080p.WEB-DL":                                                        {"1923", Numbers{Season: 1, Episodes: []int{2}}, Info{Resolution: 1080, Source: "WEB-DL"}},
		"Show Name The Complete Series 1080p WEB-DL":                                      {"Show Name", Numbers{Whole: true}, Info{Resolution: 1080, Source: "WEB-DL"}},
		"Show Name 1080p WEB-DL":                                                          {"Show Name", Numbers{}, Info{Resolution: 1080, Source: "WEB-DL"}},
	} {
		i, n := ParseShow(name)
		w := want.info
		if i.Title != want.title || fmt.Sprint(n) != fmt.Sprint(want.n) || i.Year != w.Year || i.Resolution != w.Resolution || i.Source != w.Source || i.HDR != w.HDR || i.Codec != w.Codec || w.Audio != "" && i.Audio != w.Audio || i.Group != w.Group {
			t.Errorf("%s\n got %q %+v %+v\nwant %q %+v %+v", name, i.Title, n, i, want.title, want.n, w)
		}
	}
}

// series makes a show with the given number of episodes per season; the last one hasn't aired.
func series(s adapter.Show, kind string, counts ...int) *Series {
	var slots []Slot
	for n, c := range counts {
		for e := 1; e <= c; e++ {
			slots = append(slots, Slot{Ref: Ref{n + 1, e}, Date: fmt.Sprintf("2024-%02d-%02d", n+1, e), Runtime: 45, Aired: n < len(counts)-1 || e < c})
		}
	}
	return NewSeries(&s, kind, slots)
}

func TestJudgeShow(t *testing.T) {
	office := series(adapter.Show{TMDB: 2316, Title: "The Office", Language: "en", Countries: []string{"US"}, Year: 2005, Runtime: 22, Namesakes: []adapter.Namesake{{Year: 2001, First: "2001-07-09", Last: "2003-12-27", Seasons: 2, Ended: true}}, Leading: true}, "standard", 6, 22)
	british := series(adapter.Show{TMDB: 2996, Title: "The Office", Language: "en", Countries: []string{"GB"}, Year: 2001, Runtime: 30, Namesakes: []adapter.Namesake{{Year: 2005, Votes: 9}}}, "standard", 6, 6)
	gb := int64(1e9)
	for _, c := range []struct {
		s    *Series
		name string
		size int64
		want string // part of the reason, or empty if allowed
		refs int
	}{
		{office, "The.Office.US.S02E03.1080p.WEB-DL", gb, "", 1},
		{office, "The Office (2005) S02E03 1080p WEB-DL", gb, "", 1},
		{office, "The.Office.S02E03.1080p.WEB-DL", gb, "", 1},
		{office, "The.Office.UK.S02E03.1080p.WEB-DL", gb, "UK show", 1},
		{office, "The.Office.2001.S02E03.1080p.WEB-DL", gb, "2001 show", 1},
		{office, "The.Office.Australia.S01E03.1080p.WEB-DL", gb, "title", 1},
		{office, "The.Office.US.S02.1080p.BluRay", 60 * gb, "", 22},
		{office, "The.Office.US.S02.2160p.BluRay.REMUX", 6000 * gb, "per episode", 22},
		{office, "The.Office.US.S02E22.1080p.WEB-DL", gb, "hasn't aired", 1},
		{office, "The.Office.US.S09E01.1080p.WEB-DL", gb, "TMDB", 0},
		{office, "The.Office.US.1080p.WEB-DL", gb, "which episode", 0},
		{office, "The.Office.US.S02E03.The.French.Test.1080p.WEB-DL", gb, "", 1},
		{office, "The.Office.US.S02E03.FRENCH.1080p.WEB-DL", gb, "language", 1},
		{office, "The.Office.US.S02E03.The.Test.GERMAN.1080p.WEB-DL", gb, "language", 1},
		{office, "The.Office.US.S02E03.MULTi.FRENCH.1080p.WEB-DL", gb, "", 1},
		{office, "The.Office.US.S02E03.1080p.WEB-DL", 3e6, "small", 1},
		{british, "The.Office.S01E03.1080p.WEB-DL", gb, "same name", 1},
		{british, "The.Office.UK.S01E03.1080p.WEB-DL", gb, "", 1},
	} {
		v, refs := c.s.Judge(adapter.Release{Title: c.name, Size: c.size}, BuiltIn()[0], []string{"en"})
		if (v.Rejected == "") != (c.want == "") || !strings.Contains(v.Rejected, c.want) || len(refs) != c.refs {
			t.Errorf("%s: %q covers %d, want %q covers %d", c.name, v.Rejected, len(refs), c.want, c.refs)
		}
	}
	sixty := series(adapter.Show{TMDB: 651, Title: "60 Minutes", Language: "en", Countries: []string{"US"}, Year: 1968, Runtime: 44}, "daily", 3, 4)
	for name, want := range map[string]Ref{
		"60.Minutes.S02E03.1080p.WEB.h264-GRP":                      {2, 3},
		"60 Minutes S02E03 720p HDTV x264-GRP":                      {2, 3},
		"60.Minutes.US.S02E03.1080p.WEB.h264-GRP":                   {2, 3},
		"60 Minutes (1968) S02E03 Up in Smoke, Singapore 1080p WEB": {2, 3},
		"60.Minutes.2024.02.03.1080p.WEB.h264-GRP":                  {2, 3},
		"60.Minutes.S02E01.2024.02.03.1080p.WEB.h264-GRP":           {2, 3}, // the date is surer than the number
		"60.Minutes.S02E03.2031.02.03.1080p.WEB.h264-GRP":           {2, 3},
	} {
		if v, refs := sixty.Judge(adapter.Release{Title: name, Size: gb}, BuiltIn()[0], []string{"en"}); v.Rejected != "" || len(refs) != 1 || refs[0] != want {
			t.Error(name, v.Rejected, refs)
		}
	}
	score := func(name string, size int64) int {
		v, _ := office.Judge(adapter.Release{Title: name, Size: size}, BuiltIn()[0], []string{"en"})
		return v.Score()
	}
	if a, b := score("The.Office.US.S02E03.1080p.BluRay", 2*gb), score("The.Office.US.S02.1080p.BluRay", 42*gb); a != b {
		t.Error("a season scores differently from its episodes", a, b)
	}
	if a, b := office.Current("The.Office.US.S02.1080p.BluRay", 2*gb, Ref{2, 3}, BuiltIn()[0], []string{"en"}), score("The.Office.US.S02.1080p.BluRay", 42*gb); a.Rejected != "" || a.Score() != b {
		t.Error("an episode from a season release scores differently once linked", a.Rejected, a.Score(), b)
	}
	if a, b := score("The.Office.US.S02E03.1080p.WEB-DL", gb), score("The.Office.S02E03.1080p.WEB-DL", gb); a-b != namesakePoints {
		t.Error("an unclear title isn't penalized", a, b)
	}
}

func TestEpisodeFiles(t *testing.T) {
	std := series(adapter.Show{Title: "Show"}, "standard", 3, 4)
	anime := series(adapter.Show{Title: "Anime"}, "anime", 3, 4)
	for _, c := range []struct {
		s     *Series
		title string
		files string
		want  string
	}{
		{std, "Show.S01.1080p", "Show.S01.1080p/Show.S01E01.mkv,Show.S01.1080p/Show.S01E02.mkv,Show.S01.1080p/Sample/show.s01e02.sample.mkv,Show.S01.1080p/info.nfo", "1x1=0 1x2=1"},
		{std, "Show.S01-S02.1080p", "Season 1/01 - First.mkv,Season 2/01 - Other.mkv,Season 2/Episode 02.mkv", "1x1=0 2x1=1 2x2=2"},
		{std, "Show.S02E03.1080p.WEB", "abcdef.mkv", "2x3=0"},
		{std, "Show.S02.1080p", "abcdef.mkv", ""},
		{std, "Extras.S01.1080p", "Extras.S01.1080p/Extras.S01E01.mkv,Extras.S01.1080p/Extras/Extras.S01E02.mkv,Extras.S01.1080p/Show.S01E03.The.Trailer.mkv,Extras.S01.1080p/Bonus 01.mkv", "1x1=0 1x3=2"},
		{std, "Show.S01E01E02.1080p", "Show.S01E01E02.mkv", "1x1=0 1x2=0"},
		{std, "Show.2024.02.03.1080p.WEB", "Show.2024.02.03.1080p.WEB.mkv", "2x3=0"},
		{anime, "[G] Anime (01-07) [BD]", "[G] Anime - 02 [BD].mkv,[G] Anime - 05 [BD].mkv", "1x2=0 2x2=1"},
		{anime, "[G] Anime S2 (BD 1080p)", "[G] Anime - 02 [BD].mkv", "2x2=0"},
		{anime, "[G] Anime - 05 (1080p)", "[G] Anime - 05 (1080p).mkv", "2x2=0"},
	} {
		var list []adapter.File
		for n, f := range strings.Split(c.files, ",") {
			list = append(list, adapter.File{Name: f, Size: int64(n)})
		}
		var got []string
		for r, f := range c.s.Files(list, c.title) {
			got = append(got, fmt.Sprintf("%dx%d=%d", r.Season, r.Number, f.Size))
		}
		slices.Sort(got)
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %q, want %q", c.title, got, c.want)
		}
	}
}

func TestSpecialsGoByTitle(t *testing.T) {
	s := NewSeries(&adapter.Show{Title: "Star Fleet", Year: 2004, Language: "en"}, "standard", []Slot{
		{Ref: Ref{0, 1}, Title: "The Story So Far", Aired: true}, {Ref: Ref{0, 2}, Title: "The Resistance (1)", Aired: true},
		{Ref: Ref{0, 11}, Title: "The Resistance (10)", Aired: true}, {Ref: Ref{0, 12}, Title: "Special 3", Aired: true}, {Ref: Ref{1, 1}, Title: "33", Aired: true}})
	for name, want := range map[string]Ref{
		"Star.Fleet.S00E01.The.Story.So.Far.1080p.WEB":     {0, 1},
		"Star.Fleet.S00E03.The.Resistance.Part.1.720p.WEB": {0, 2}, // numbered differently
		"Star.Fleet.S00E12.The.Resistance.Part.10.WEB":     {0, 11},
		"Star.Fleet.S00E01.1080p.BluRay.x264":              {},
		"Star.Fleet.S00E12.Special.3.1080p.WEB":            {},
	} {
		v, refs := s.Judge(adapter.Release{Title: name, Size: 1e9}, BuiltIn()[0], []string{"en"})
		if want == (Ref{}) != (v.Rejected != "") || v.Rejected == "" && (len(refs) != 1 || refs[0] != want) {
			t.Error(name, v.Rejected, refs)
		}
	}
	pack := []adapter.File{{Name: "Star.Fleet.S00E01.1080p.mkv", Size: 1}, {Name: "Star.Fleet.S00E02.1080p.mkv", Size: 1}, {Name: "Star.Fleet.S00E05.The.Story.So.Far.mkv", Size: 1}}
	if got := s.Files(pack, "Star.Fleet.S00.Miniseries.1080p"); len(got) != 1 || got[Ref{0, 1}].Name != pack[2].Name {
		t.Error(got)
	}
	s.Picked = true
	if got := s.Files(pack, "Star.Fleet.S00.Miniseries.1080p"); len(got) != 2 {
		t.Error("a release someone picked goes by its numbers", got)
	}
}

// TMDB tells versions of a special apart with a remark that releases leave out.
func TestSpecialsWithRemarks(t *testing.T) {
	s := NewSeries(&adapter.Show{Title: "Star Fleet", Year: 1966, Runtime: 50}, "standard", []Slot{
		{Ref: Ref{0, 1}, Title: "The Cage (Original Pilot)", Aired: true, Runtime: 60}, {Ref: Ref{0, 2}, Title: "The Cage (Extended Version)", Aired: true, Runtime: 60},
		{Ref: Ref{0, 3}, Title: "Star Fleet (Pilot)", Aired: true}, {Ref: Ref{0, 4}, Title: "Early Cuts (Chapter 4)", Aired: true}, {Ref: Ref{1, 1}, Title: "The Man Trap", Aired: true}})
	for name, want := range map[string]Ref{
		"Star Fleet S00E01 The Cage 1080p AMZN WEB-DL DDP5 1 H 264-Kitsune":       {0, 1},
		"Star.Fleet.S00E01.The.Cage.Original.Pilot.1080p.H265-Zero00":             {0, 1},
		"Star.Fleet.S00E02.The.Cage.1080p.WEB":                                    {0, 2},
		"Star.Fleet.S00E07.The.Cage.Extended.Version.1080p.WEB":                   {0, 2},
		"Star.Fleet.S00E05.The.Cage.1080p.WEB":                                    {}, // either version
		"Star.Fleet.S00E03.Star.Fleet.Presents.Something.1080p.WEB":               {},
		"Star.Fleet.S00E04.Early.Cuts.1080p.WEB":                                  {},
		"Star.Fleet.S00E01.Fan.Day.Panel.The.Cage.1080p.WEB":                      {},
		"Star Fleet The Original Series (1966) S00E01 UNAIRED-PILOT 1080p WEB-DL": {},
	} {
		v, refs := s.Judge(adapter.Release{Title: name, Size: 4e9}, BuiltIn()[0], []string{"en"})
		if want == (Ref{}) {
			if v.Rejected == "" {
				t.Errorf("%s: taken for %v", name, refs)
			}
		} else if v.Rejected != "" || len(refs) != 1 || refs[0] != want {
			t.Errorf("%s: %q %v", name, v.Rejected, refs)
		}
	}
	for r, want := range map[Ref]string{{0, 1}: "The Cage", {0, 3}: "", {0, 4}: "Early Cuts", {1, 1}: ""} {
		if got := s.Findable(r); got != want {
			t.Errorf("%v: %q", r, got)
		}
	}
}

func season13(title string, year int, seasons ...[]string) *Series {
	var slots []Slot
	for n, list := range seasons {
		for e, t := range list {
			slots = append(slots, Slot{Ref: Ref{n + 1, e + 1}, Title: t, Aired: true, Runtime: 22})
		}
	}
	return NewSeries(&adapter.Show{Title: title, Year: year, Runtime: 22, Language: "en"}, "standard", slots)
}

var bunny = [][]string{
	{"Welcome to Sweetknuckle Junction", "SK-2.0", "Jewel Heist", "Greg Gets Puppish", "The Singing Mailman", "Rabbit Redux", "Surprise!", "Father & Son Reunion", "Piddler on the Roof", "Blah Bawls", "Dottie Heat", "Sock Like Me", "Jimmy Drives Gil Crazy"},
	{"Bunnie Hall", "The 13th Step", "Sleazy Rider", "Dead Puppet Storage", "Blah!"},
}

// A DVD's order often isn't the one it aired in, so a pack's numbers can mean other episodes.
func TestTitlesBeatNumbers(t *testing.T) {
	s := season13("Greg the Bunny", 2002, bunny...)
	dvd := map[int]string{1: "Welcome to Sweetknuckle Junction", 2: "Sock Like Me", 3: "Dottie Heat", 4: "S.K. 2.0", 5: "Piddler on the Roof", 6: "Rabbit Redux", 7: "Father & Son Reunion", 8: "Jimmy Drives Gil Crazy", 9: "Greg Gets Puppish", 10: "Surprise!", 11: "The Jewel Heist", 12: "The Singing Mailman", 13: "Blah Bawls"}
	want := map[int]int{1: 1, 2: 12, 3: 11, 4: 2, 5: 9, 6: 6, 7: 8, 8: 13, 9: 4, 10: 7, 11: 3, 12: 5, 13: 10}
	for _, form := range []string{"Greg the Bunny - Episode %d - %s.m4v", "Season 1/Greg the Bunny - Episode %d - %s.m4v", "Greg the Bunny/Greg.the.Bunny.S01E%02d.%s.DVDRip.x264-GRP.mkv", "Greg the Bunny - S01xE%02d - %s [DVD].avi"} {
		var pack []adapter.File
		for n, title := range dvd {
			pack = append(pack, adapter.File{Name: fmt.Sprintf(form, n, title), Size: 1e8})
		}
		pack = append(pack, adapter.File{Name: fmt.Sprintf(form, 14, "Something Else"), Size: 1e8})
		got := s.Files(pack, "Greg the Bunny (Complete TV Series) [13 Episodes - 2 DVD Extras]")
		if len(got) != 13 {
			t.Errorf("%s: %d files", form, len(got))
		}
		for n, e := range want {
			if f := got[Ref{1, e}]; f.Name != fmt.Sprintf(form, n, dvd[n]) {
				t.Errorf("%s: episode %d is %q", form, e, f.Name)
			}
		}
	}
	// In a pack that's in the usual order, files without a known title still go by their number.
	usual := []adapter.File{{Name: "Greg.the.Bunny.S01E01.Welcome.to.Sweetknuckle.Junction.mkv", Size: 1}, {Name: "Greg.the.Bunny.S01E02.SK2.mkv", Size: 1}, {Name: "Greg.the.Bunny.S01E03.mkv", Size: 1}}
	if got := s.Files(usual, "Greg.the.Bunny.S01.DVDRip"); len(got) != 3 || got[Ref{1, 2}].Name != usual[1].Name {
		t.Error(got)
	}
	// Without titles of their own, files in the other order say nothing about which they are.
	mixed := []adapter.File{{Name: "Greg.the.Bunny.S01E02.Sock.Like.Me.mkv", Size: 1}, {Name: "Greg.the.Bunny.S01E03.Dottie.Heat.mkv", Size: 1}, {Name: "Greg.the.Bunny.S01E04.mkv", Size: 1}}
	if got := s.Files(mixed, "Greg.the.Bunny.S01.DVDRip"); len(got) != 2 || got[Ref{1, 12}].Name != mixed[0].Name {
		t.Error(got)
	}
	for name, want := range map[string][]Ref{
		"Greg.the.Bunny.S01E02.Sock.Like.Me.DVDRip.XviD-GRP":       {{1, 12}},
		"Greg.the.Bunny.S01E02.DVDRip.XviD-GRP":                    {{1, 2}},
		"Greg.The.Bunny.s02e05.Blah":                               {{2, 5}},
		"Greg the Bunny - S01xE03 - Dottie Heat":                   {{1, 11}},
		"Greg.the.Bunny.s01e06.Rabbit.Redux.DVDRip.XviD-Something": {{1, 6}},
	} {
		if _, got := s.Judge(adapter.Release{Title: name, Size: 2e8}, BuiltIn()[0], []string{"en"}); !slices.Equal(got, want) {
			t.Error(name, got)
		}
	}
	if v, _ := s.Judge(adapter.Release{Title: "Greg.The.Bunny.S01.EXTRAS.DVDRip.XviD-OSiRiS", Size: 9e8}, BuiltIn()[0], []string{"en"}); !strings.Contains(v.Rejected, "extras") {
		t.Error(v.Rejected)
	}
	if v, _ := s.Judge(adapter.Release{Title: "Greg.The.Bunny.S01.Extras.Included.DVDRip.XviD-OSiRiS", Size: 3e9}, BuiltIn()[0], []string{"en"}); v.Rejected != "" {
		t.Error(v.Rejected)
	}
}

// "Series" can be part of a show's name, with its year right behind it. Elsewhere it means a season.
func TestSeriesInTheName(t *testing.T) {
	ep := func(n int) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprintf("Tale %c", 'A'+i))
		}
		return
	}
	friday := season13("Friday the 13th: The Series", 1987, ep(26), ep(26), ep(20))
	british := season13("Taskmaster", 2015, ep(6), ep(5), ep(5))
	yearly := NewSeries(&adapter.Show{Title: "Digs", Year: 2012, Runtime: 22, Language: "en"}, "standard", []Slot{{Ref: Ref{2019, 1}, Title: "Tale A", Aired: true, Runtime: 22}})
	for _, x := range []struct {
		s    *Series
		name string
		want Ref
		n    int
	}{
		{friday, "Friday the 13th The Series 1987 S03 DVDRip x264 [i", Ref{3, 1}, 20},
		{friday, "Friday the 13th The Series 1987 Season 1 Complete DVDRip x264 [i ...", Ref{1, 1}, 26},
		{friday, "Friday the 13th The Series 1987 Season 2 Complete DVDRip x264 [i ...", Ref{2, 1}, 26},
		{friday, "Friday the 13th / Friday the 13th, Friday the 13th: The Series / Complete Season 1, Episodes 1-26 [1987, Canada, horror, mysticism, DVDRip]", Ref{1, 1}, 26},
		{friday, "Friday the 13th the Series, Season 2 (complete, DVDrip)", Ref{2, 1}, 26},
		{friday, "Friday.the.13th.The.Series.S03E01-The.Prophecies.DVDRip.XviD-MaG-Obfuscated", Ref{3, 1}, 1},
		{friday, "Friday the 13th The Series Series 2 DVDRip", Ref{2, 1}, 26},
		{british, "Taskmaster Series 3 1080p WEB-DL", Ref{3, 1}, 5},
		{british, "Taskmaster.Series.2.720p.HDTV", Ref{2, 1}, 5},
		{yearly, "Digs Series 2019 1080p WEB", Ref{2019, 1}, 1},
	} {
		v, refs := x.s.Judge(adapter.Release{Title: x.name, Size: 4e8 * int64(x.n)}, BuiltIn()[0], []string{"en"})
		if v.Rejected != "" || len(refs) != x.n || refs[0] != x.want {
			t.Errorf("%s: %q, %d episodes %v", x.name, v.Rejected, len(refs), refs[:min(1, len(refs))])
		}
	}
	if got := friday.Files([]adapter.File{{Name: "Friday the 13th The Series 1987 S03/05 - Tale E.mkv", Size: 1}}, "Friday the 13th The Series 1987"); got[Ref{3, 5}].Name == "" {
		t.Error(got)
	}
}
