package release

import (
	"fmt"
	"testing"

	"cachearr/internal/adapter"
)

var guests = []string{"Joel Grey", "Rita Moreno", "Sandy Duncan", "Jim Nabors", "Ruth Buzzi", "Paul Williams"}

func puppets() *Series {
	var slots []Slot
	for n, g := range guests {
		slots = append(slots, Slot{Ref: Ref{1, n + 1}, Aired: true, Title: g, Runtime: 25})
	}
	for n, g := range []string{"George Burns", "Leo Sayer", "Pearl Bailey"} { // the last two are in others' season 3
		slots = append(slots, Slot{Ref: Ref{2, n + 1}, Aired: true, Title: g, Runtime: 25})
	}
	slots = append(slots, Slot{Ref: Ref{3, 1}, Aired: true, Title: "Kris Kristofferson & Rita Coolidge", Runtime: 25})
	return NewSeries(&adapter.Show{Title: "The Puppet Hour", Year: 1976, Language: "en", Runtime: 25}, "standard", slots)
}

func dsnp(season int, guests ...string) (out []string) {
	for n, g := range guests {
		out = append(out, fmt.Sprintf("The.Puppet.Hour.S%02dE%02d.Guest.%s.1080p.DSNP.WEB-DL.AAC2.0.H.264-WADU", season, n+1, g))
	}
	return
}

func TestEpisodeOrder(t *testing.T) {
	s := puppets()
	kept, changed := s.Learn(append(dsnp(1, "Ruth.Buzzi", "Joel.Grey", "Rita.Moreno", "Jim.Nabors", "Sandy.Duncan", "Paul.Williams"),
		dsnp(3, "Leo.Sayer", "Kris.Kristofferson.and.Rita.Coolidge", "Pearl.Bailey")...))
	if len(kept) != 9 || !changed || !s.Mixed(1) {
		t.Fatal(len(kept), changed, s.orders, s.mixed)
	}
	if _, again := s.Learn(append(kept, kept...)); again {
		t.Error("the same releases changed the order")
	}
	pack := func(place string) (out []adapter.File) {
		for n := range 6 {
			out = append(out, adapter.File{Name: fmt.Sprintf("The.Puppet.Hour.S01E%02d.1080p.%sWEB-DL.H.264-LAZY.mkv", n+1, place), Size: 1e9})
		}
		return
	}
	got := s.Files(pack("DSNP."), "The.Puppet.Hour.S01.1080p.DSNP.WEBRip.x264-LAZY[rartv]")
	for is, at := range map[int]int{1: 2, 2: 3, 3: 5, 4: 4, 5: 1, 6: 6} {
		if want := fmt.Sprintf("The.Puppet.Hour.S01E%02d.1080p.DSNP.WEB-DL.H.264-LAZY.mkv", at); got[Ref{1, is}].Name != want {
			t.Errorf("%s is %s", guests[is-1], got[Ref{1, is}].Name)
		}
	}
	// The release says where it's from when its files don't.
	if got := s.Files(pack(""), "The.Puppet.Hour.S01.1080p.DSNP.WEBRip.x264-LAZY"); got[Ref{1, 5}].Name != pack("")[0].Name {
		t.Error("files without a place", got)
	}
	// From somewhere else the numbers are all there is, so that's a doubt.
	if refs, doubt := s.Look("The.Puppet.Hour.S01E01.1080p.BluRay.mkv", "The.Puppet.Hour.S01.1080p.BluRay"); !doubt || refs[0] != (Ref{1, 1}) {
		t.Error(refs, doubt)
	}
	if got := s.ByNumber(pack("DSNP."), "The.Puppet.Hour.S01.1080p.DSNP"); got[Ref{1, 1}].Name != pack("DSNP.")[0].Name {
		t.Error("by number", got)
	}
	p := BuiltIn()[0]
	judge := func(title string) (Verdict, []Ref) {
		return s.Judge(adapter.Release{Title: title, Size: 1e9}, p, []string{"en"})
	}
	for title, want := range map[string]Ref{
		"The.Puppet.Hour.S01E01.1080p.DSNP.WEB-DL.H.264-X":                 {1, 5},
		"The.Puppet.Hour.S01E01.Joel.Grey.1080p.BluRay.x264-X":             {1, 1},
		"The.Puppet.Hour.S01E05.Guest.Star.Joel.Grey.1080p.BluRay.x264-X":  {1, 1},
		"The.Puppet.Hour.S03E01.Guest.Leo.Sayer.1080p.DSNP.WEB-DL.H.264-X": {2, 2},
		"The.Puppet.Hour.S03E03.1080p.DSNP.WEB-DL.H.264-X":                 {2, 3},
	} {
		if v, refs := judge(title); v.Rejected != "" || len(refs) != 1 || refs[0] != want {
			t.Error(title, v.Rejected, refs)
		}
	}
	if _, refs := judge("The.Puppet.Hour.S03.1080p.DSNP.WEB-DL.H.264-X"); len(refs) != 3 || refs[0] != (Ref{2, 2}) {
		t.Error("season 3 there", refs)
	}
	if _, refs := judge("The.Puppet.Hour.S02.1080p.DSNP.WEB-DL.H.264-X"); len(refs) != 1 {
		t.Error("season 2 there", refs)
	}
	a, _ := judge("The.Puppet.Hour.S01.1080p.DSNP.WEB-DL.H.264-X")
	b, _ := judge("The.Puppet.Hour.S01.1080p.AMZN.WEB-DL.H.264-X")
	if a.Score()-b.Score() != orderPoints {
		t.Error("doubt", a.Score(), b.Score())
	}
	if at := s.Elsewhere(Ref{2, 2}); len(at) != 1 || at[0] != (Ref{3, 1}) {
		t.Error("elsewhere", at)
	}
}

func TestOrderNeedsEvidence(t *testing.T) {
	name := func(n int, title, group string) string {
		return fmt.Sprintf("The.Puppet.Hour.S01E%02d.%s.1080p.AMZN.WEB-DL.H.264-%s", n, title, group)
	}
	for what, names := range map[string][]string{
		"one that's wrong":     {name(1, "Rita.Moreno", "A"), name(2, "Rita.Moreno", "A"), name(3, "Sandy.Duncan", "A")},
		"contradictions":       {name(1, "Rita.Moreno", "A"), name(1, "Joel.Grey", "B"), name(2, "Joel.Grey", "A"), name(2, "Rita.Moreno", "B")},
		"another show":         {"Other.Hour.S01E01.Rita.Moreno.1080p.AMZN.WEB", "Other.Hour.S01E02.Joel.Grey.1080p.AMZN.WEB"},
		"the same order":       {name(1, "Joel.Grey", "A"), name(2, "Rita.Moreno", "A")},
		"names without titles": {name(1, "", "A"), name(2, "PROPER", "A")},
	} {
		if s := puppets(); true {
			if s.Learn(names); len(s.orders) > 0 || s.Mixed(1) {
				t.Error(what, s.orders)
			}
		}
	}
	s := puppets() // two episodes that traded places are enough
	s.Learn([]string{name(1, "Rita.Moreno", "A"), name(2, "Joel.Grey", "A")})
	if refs := s.Holds("The.Puppet.Hour.S01E01.1080p.AMZN.WEB-DL.H.264-Z"); len(refs) != 1 || refs[0] != (Ref{1, 2}) {
		t.Error("swapped", refs)
	}
}

// One release that names its episodes isn't enough to go by, but it's enough to have a person look.
func TestNumbersThatOthersGiveToAnotherEpisode(t *testing.T) {
	s := puppets()
	s.Learn([]string{"The.Puppet.Hour.S01E01.Rita.Moreno.720p.HDTV.x264-A"})
	if refs, doubt := s.Look("a/The.Puppet.Hour.S01E01.2160p.WEB.X265-B.mkv", "a"); !doubt || len(refs) != 1 || refs[0] != (Ref{1, 1}) || len(s.orders) > 0 {
		t.Error(refs, doubt, s.orders)
	}
	for _, name := range []string{"The.Puppet.Hour.S01E01.Joel.Grey.2160p.WEB.X265-B.mkv", "The.Puppet.Hour.S01E03.2160p.WEB.X265-B.mkv", "The.Puppet.Hour.S01E02.2160p.WEB.X265-B.mkv"} {
		if _, doubt := s.Look("a/"+name, "a"); doubt {
			t.Error(name)
		}
	}
	s.Learn([]string{"The.Puppet.Hour.S01E01.Rita.Moreno.720p.HDTV.x264-A", "The.Puppet.Hour.S01E01.Joel.Grey.1080p.BluRay.x264-C"})
	if _, doubt := s.Look("a/The.Puppet.Hour.S01E01.2160p.WEB.X265-B.mkv", "a"); doubt {
		t.Error("as many agree with TMDB")
	}
}

func TestSpecialsNumberedAsEpisodes(t *testing.T) {
	slots := []Slot{{Ref: Ref{0, 6}, Aired: true, Title: "Saturday Morning Pinks"}, {Ref: Ref{0, 7}, Aired: true, Title: "Whales, Gods, and Pepto Bismol"}, {Ref: Ref{0, 8}, Aired: true, Title: "Special 8"}, {Ref: Ref{0, 9}, Aired: true, Title: "Lucy Loves Trek"},
		{Ref: Ref{1, 1}, Aired: true, Title: "Lucy Loves Trek"}, {Ref: Ref{1, 2}, Aired: true, Title: "Lost in Trek"}}
	s := NewSeries(&adapter.Show{Title: "The Captain's Chair", Year: 2021, Language: "en"}, "standard", slots)
	for title, want := range map[string][]Ref{
		"The.Captains.Chair.S01E05.Whales.Gods.and.Pepto.Bismol.1080p.WEB.h264-X": {{0, 7}},
		"The.Captains.Chair.S01E06.Saturday.Morning.Pinks.1080p.WEB.h264-X":       {{0, 6}},
		"The.Captains.Chair.S01E02.Saturday.Morning.Pinks.1080p.WEB.h264-X":       {{1, 2}}, // a number TMDB has
		"The.Captains.Chair.S01E08.Special.8.1080p.WEB.h264-X":                    nil,
		"The.Captains.Chair.S01E09.1080p.WEB.h264-X":                              nil,
		"The.Captains.Chair.S01E09.Lucy.Loves.Trek.1080p.WEB.h264-X":              {{1, 1}},
	} {
		if refs := s.Holds(title); fmt.Sprint(refs) != fmt.Sprint(want) {
			t.Error(title, refs)
		}
	}
	files := []adapter.File{{Name: "The.Captains.Chair.S01E01.Lucy.Loves.Trek.mkv", Size: 1e9}, {Name: "The.Captains.Chair.S01E05.Whales.Gods.and.Pepto.Bismol.mkv", Size: 1e9}}
	if got := s.Files(files, "The.Captains.Chair.S01.1080p.WEB.h264-X"); len(got) != 2 || got[Ref{0, 7}].Name != files[1].Name {
		t.Error(got)
	}
}

func TestShiftedSeason(t *testing.T) {
	name := func(n int, title string) string {
		return fmt.Sprintf("The.Puppet.Hour.S01E%02d.%s.720p.HDTV.x264-A", n, title)
	}
	for what, x := range map[string]struct {
		names []string
		want  bool
	}{
		"something extra in front": {[]string{name(2, "Joel.Grey"), name(3, "Rita.Moreno")}, true},
		"two that traded places":   {[]string{name(1, "Rita.Moreno"), name(2, "Joel.Grey")}, false},
		"one is missing in front":  {[]string{name(1, "Rita.Moreno")}, false},
		"the same order":           {[]string{name(1, "Joel.Grey")}, false},
	} {
		s := puppets()
		if s.Learn(x.names); s.Shifted(1) != x.want {
			t.Error(what)
		}
	}
}
