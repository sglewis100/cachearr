package release

import (
	"fmt"
	"slices"
	"testing"

	"cachearr/internal/adapter"
)

func listed(source string, season int, titles ...string) adapter.Order {
	o := adapter.Order{Source: source, Name: "Aired order", Aired: true}
	for n, t := range titles {
		o.Episodes = append(o.Episodes, adapter.Numbered{Season: season, Number: n + 1, Title: t})
	}
	return o
}

func grouped(name string, season int, is ...Ref) adapter.Order {
	o := adapter.Order{Source: "TMDB", Name: name}
	for n, r := range is {
		o.Episodes = append(o.Episodes, adapter.Numbered{Season: season, Number: n + 1, TMDB: []int{r.Season, r.Number}})
	}
	return o
}

func showOf(title string, runtime int, slots []Slot, orders ...adapter.Order) *Series {
	s := NewSeries(&adapter.Show{Title: title, Year: 1990, Language: "en", Runtime: runtime}, "standard", slots)
	s.Consider(orders)
	s.Learn(nil)
	return s
}

func letters(n int) (out []string) {
	for i := range n {
		out = append(out, fmt.Sprintf("Story of %c%c", 'A'+i, 'a'+i))
	}
	return
}

func seq(season, from, to int) (out []Ref) {
	for n := from; n <= to; n++ {
		out = append(out, Ref{season, n})
	}
	return
}

func TestOtherOrders(t *testing.T) {
	// Tales from the Crypt, season 6: 67 minutes for three stories of about 26 isn't a whole number.
	six := []string{"Fit the Crime / Only Skin Deep / Whirlpool", "Operation Friendship", "Revenge Is the Nuts", "The Bribe", "The Pit"}
	vault := func(o ...adapter.Order) *Series {
		return showOf("Vault", 26, seasonOf(6, six, map[int]int{1: 67}, 26), o...)
	}
	vaultTVDB := listed("TheTVDB", 6, "Fit the Crime", "Only Skin Deep", "Whirlpool", "Operation Friendship", "Revenge is the Nuts", "The Bribe", "The Pit")

	// Night Gallery, season 2: no episode is longer than the others, but each has several stories.
	three := []string{"The Boy / Miss Craft / The Hand", "Death in the Family / The Merciful", "Aunt Ada / Mr. Hyde / Flip-Side", "A Lone Tale"}
	gallery := func(o ...adapter.Order) *Series { return showOf("Gallery", 51, seasonOf(2, three, nil, 51), o...) }
	galleryTVDB := listed("TheTVDB", 2, "The Boy", "Miss Craft", "The Hand", "Death in the Family", "The Merciful", "Aunt Ada", "Mr. Hyde", "Flip-Side", "A Lone Tale")

	// Star Wars Rebels, season 2: the movie is a special on TMDB, and the finale is one long episode.
	rebels := func() *Series {
		slots := append(seasonOf(2, letters(6), map[int]int{6: 44}, 24), Slot{Ref: Ref{0, 6}, Title: "The Siege", Runtime: 44, Aired: true})
		return showOf("Rebels", 24, slots, grouped("Disney+", 2, Ref{0, 6}, Ref{0, 6}, Ref{2, 1}, Ref{2, 2}, Ref{2, 3}, Ref{2, 4}, Ref{2, 5}, Ref{2, 6}, Ref{2, 6}),
			listed("TheTVDB", 2, append(letters(5), "Story of Ff (1)", "Story of Ff (2)")...))
	}

	// The Muppet Show: as many episodes, in another sequence.
	shuffled := grouped("Disney Plus", 1, Ref{1, 4}, Ref{1, 5}, Ref{1, 1}, Ref{1, 2}, Ref{1, 3})
	puppets := func(o ...adapter.Order) *Series { return showOf("Puppets", 25, seasonOf(1, letters(5), nil, 25), o...) }

	// TMDB has 20, another site 19, and the release 18: two two-parters are one file each.
	twenty := letters(20)
	twenty[0], twenty[1], twenty[18], twenty[19] = "Pilot Light (1)", "Pilot Light (2)", "Farewell (1)", "Farewell (2)"
	nineteen := append([]string{"Pilot Light"}, twenty[2:]...)
	user := func() *Series {
		return showOf("Example", 45, seasonOf(1, twenty, nil, 45), listed("TheTVDB", 1, nineteen...))
	}
	sized := func(n int, big ...int) (out []adapter.File) {
		for i := 1; i <= n; i++ {
			f := adapter.File{Name: fmt.Sprintf("example.s01e%02d.1080p.web.mkv", i), Size: 1e9 + int64(i)}
			if slices.Contains(big, i) {
				f.Size += 1e9
			}
			out = append(out, f)
		}
		return
	}
	for name, c := range map[string]struct {
		s     *Series
		title string
		files []adapter.File
		want  map[Ref]string // by the numbers of the files
		sure  bool
		doubt bool
	}{
		"stories counted, without another site": {vault(), "Vault.S06.1080p.WEB.H264-OUT", named2("Vault.S06E%02d.1080p.WEB.H264-OUT.mkv", 1, 7), map[Ref]string{{6, 1}: "1+2+3", {6, 2}: "4", {6, 5}: "7"}, true, false},
		"stories":                               {vault(vaultTVDB), "Vault.S06.1080p.WEB.H264-OUT", named2("Vault.S06E%02d.1080p.WEB.H264-OUT.mkv", 1, 7), map[Ref]string{{6, 1}: "1+2+3", {6, 2}: "4", {6, 5}: "7"}, true, false},
		"some missing":                          {vault(vaultTVDB), "Vault.S06.1080p.WEB.H264-OUT", named2("Vault.S06E%02d.1080p.WEB.H264-OUT.mkv", 3, 7), map[Ref]string{{6, 1}: "", {6, 2}: "4", {6, 5}: "7"}, true, false},
		"stories of a normal length":            {gallery(galleryTVDB), "Gallery.S02.720p.BluRay.x264-NTb", named2("Gallery.S02E%02d.720p.BluRay.x264-NTb.mkv", 1, 9), map[Ref]string{{2, 1}: "1+2+3", {2, 2}: "4+5", {2, 3}: "6+7+8", {2, 4}: "9"}, true, false},
		"as on TMDB":                            {gallery(galleryTVDB), "Gallery.S02.720p.BluRay.x264-NTb", named2("Gallery.S02E%02d.720p.BluRay.x264-NTb.mkv", 1, 4), map[Ref]string{{2, 1}: "1", {2, 4}: "4"}, false, false},
		"a movie among the episodes":            {rebels(), "Rebels.S02.1080p.BluRay.REMUX-NOGRP", named2("Rebels.S02E%02d.1080p.BluRay.REMUX.mkv", 1, 9), map[Ref]string{{0, 6}: "1+2", {2, 1}: "3", {2, 5}: "7", {2, 6}: "8+9"}, false, true},
		"without the movie":                     {rebels(), "Rebels.S02.1080p.WEB-DL", named2("Rebels.S02E%02d.1080p.WEB-DL.mkv", 1, 7), map[Ref]string{{2, 1}: "1", {2, 6}: "6+7"}, true, false},
		"a service's sequence":                  {puppets(shuffled), "Puppets.S01.1080p.DSNP.WEB-DL-LAZY", named2("Puppets.S01E%02d.1080p.DSNP.WEB-DL.mkv", 1, 5), map[Ref]string{{1, 4}: "1", {1, 1}: "3", {1, 3}: "5"}, false, true},
		"another service":                       {puppets(shuffled), "Puppets.S01.1080p.AMZN.WEB-DL-X", named2("Puppets.S01E%02d.1080p.AMZN.WEB-DL.mkv", 1, 5), map[Ref]string{{1, 1}: "1", {1, 4}: "4"}, false, false},
		"two joined":                            {user(), "Example.S01.1080p.WEB-GRP", sized(18, 1, 18), map[Ref]string{{1, 1}: "1", {1, 2}: "1", {1, 3}: "2", {1, 18}: "17", {1, 19}: "18", {1, 20}: "18"}, true, false},
		"one joined, by size":                   {showOf("Example", 45, seasonOf(1, twenty, nil, 45)), "Example.S01.1080p.WEB-GRP", sized(19, 19), map[Ref]string{{1, 1}: "1", {1, 2}: "2", {1, 19}: "19", {1, 20}: "19"}, true, false},
		"only the first so far":                 {showOf("Example", 45, seasonOf(1, twenty, nil, 45)), "Example.S01.1080p.WEB-GRP", sized(18), map[Ref]string{{1, 1}: "1", {1, 18}: "18", {1, 19}: ""}, false, false},
	} {
		got := c.s.Sort(c.files, c.title)
		of := func(f adapter.File) string {
			for n, x := range c.files {
				if x.Name == f.Name {
					_, m, _ := numberIn(x.Name)
					_ = n
					return fmt.Sprint(m)
				}
			}
			return ""
		}
		doubt := false
		for r, want := range c.want {
			have := of(got.Files[r])
			for _, p := range got.Parts[r][min(1, len(got.Parts[r])):] {
				have += "+" + of(p)
			}
			if have != want {
				t.Errorf("%s: %v is %q, not %q", name, r, have, want)
			}
			if got.Files[r].Name != "" && got.Told(r) != c.sure {
				t.Errorf("%s: %v told %v", name, r, got.Told(r))
			}
			doubt = doubt || got.Part[r] != ""
		}
		if doubt != c.doubt {
			t.Errorf("%s: doubt %v %v", name, doubt, got.Part)
		}
	}

	// A single release: past TMDB's last number it can only be the other site's.
	s := vault(vaultTVDB)
	judge := func(title string) ([]Ref, basis, string) {
		v, refs := s.Judge(adapter.Release{Title: title, Size: 1e9}, Profile{MaxGB: 100}, []string{"en"})
		_, n := s.parse(title)
		_, how := s.find(title, "WEB", n, n, s.covers(n))
		return refs, how, v.Rejected
	}
	if refs, _, why := judge("Vault.S06E07.1080p.WEB.H264-OUT"); why != "" || !slices.Equal(refs, seq(6, 5, 5)) {
		t.Error("past the last", refs, why)
	}
	if refs, how, _ := judge("Vault.S06E04.1080p.WEB.H264-OUT"); how != byDoubt || !slices.Equal(refs, seq(6, 4, 4)) {
		t.Error("unclear", refs, how)
	}
	if refs, _, _ := judge("Vault.S06E04.Operation.Friendship.1080p.WEB.H264-OUT"); !slices.Equal(refs, seq(6, 2, 2)) {
		t.Error("titled", refs)
	}
	if kept, changed := s.Learn([]string{"Vault.S06E07.1080p.WEB.H264-OUT"}); !changed || len(kept) != 1 {
		t.Error("learned", kept, changed)
	}
	if refs, how, _ := judge("Vault.S06E04.1080p.WEB.H264-OUT"); how != byOrder || !slices.Equal(refs, seq(6, 2, 2)) {
		t.Error("clear", refs, how)
	}
	if refs, _, why := judge("Vault.S06E02.1080p.WEB.H264-OUT"); len(refs) > 0 || why == "" {
		t.Error("a part", refs, why)
	}
	g := gallery()
	for title, want := range map[string][]Ref{
		"Gallery.S02E04-E05.Death.in.the.Family-The.Merciful.1080p.BluRay.x264-NTb": seq(2, 2, 2),
		"Gallery.S02E01-E03.The.Boy-Miss.Craft-The.Hand.1080p.BluRay.x264-NTb":      seq(2, 1, 1),
		"Gallery.S02E01-E02.1080p.BluRay.x264-NTb":                                  seq(2, 1, 2),
	} {
		if _, refs := g.Judge(adapter.Release{Title: title, Size: 1e9}, Profile{MaxGB: 100}, []string{"en"}); !slices.Equal(refs, want) {
			t.Error(title, refs)
		}
	}
	g = gallery(galleryTVDB)
	if _, refs := g.Judge(adapter.Release{Title: "Gallery.S02E06-E08.1080p.BluRay.x264-NTb", Size: 1e9}, Profile{MaxGB: 100}, []string{"en"}); !slices.Equal(refs, seq(2, 3, 3)) {
		t.Error("numbers of stories", refs)
	}
	if got := s.Elsewhere(Ref{6, 2}); !slices.Equal(got, seq(6, 4, 4)) {
		t.Error("elsewhere", got)
	}
}

func TestLearnedWithList(t *testing.T) {
	list := grouped("Disney Plus", 1, Ref{1, 4}, Ref{1, 5}, Ref{1, 1}, Ref{1, 2}, Ref{1, 3})
	names := []string{"Puppets.S01E01.Story.of.Dd.1080p.DSNP.WEB-DL-X", "Puppets.S01E03.Story.of.Aa.1080p.DSNP.WEB-DL-X"}
	files := named2("Puppets.S01E%02d.1080p.DSNP.WEB-DL.mkv", 1, 5)
	s := showOf("Puppets", 25, seasonOf(1, letters(5), nil, 25), list)
	s.Learn(names)
	got := s.Sort(files, "Puppets.S01.1080p.DSNP.WEB-DL-LAZY")
	for r, n := range map[int]int{4: 0, 5: 1, 1: 2, 2: 3, 3: 4} {
		if x := (Ref{1, r}); got.Files[x].Name != files[n].Name || !got.Told(x) || got.Part[x] != "" {
			t.Error(x, got.Files[x].Name, got.Part[x])
		}
	}
	// What the names of the files say comes first, also when a list has as many.
	var guests []adapter.File
	for n, c := range []string{"B.Bb", "A.Aa", "C.Cc", "E.Ee", "D.Dd"} {
		guests = append(guests, adapter.File{Name: fmt.Sprintf("Puppets.S01E%02d.Guest.Story.of.%s.1080p.DSNP.WEB-DL.mkv", n+1, c[2:]), Size: 1e9})
	}
	s = showOf("Puppets", 25, seasonOf(1, letters(5), nil, 25), list)
	got = s.Sort(guests, "Puppets.S01.1080p.DSNP.WEB-DL-LAZY")
	if got.Told(Ref{1, 4}) && got.Files[Ref{1, 4}].Name == guests[0].Name {
		t.Error("a list over names", got.Files)
	}
	// Nothing but the number of files points to a service's list.
	s = showOf("Puppets", 25, seasonOf(1, letters(6), nil, 25), list)
	if got = s.Sort(files, "Puppets.S01.1080p.DSNP.WEB-DL-LAZY"); got.Files[Ref{1, 4}].Name != files[0].Name || got.Part[Ref{1, 4}] == "" || got.Told(Ref{1, 4}) {
		t.Error("too sure", got.Part)
	}
	// A list that contradicts them isn't used.
	s = showOf("Puppets", 25, seasonOf(1, letters(5), nil, 25), grouped("Disney Plus", 1, Ref{1, 5}, Ref{1, 4}, Ref{1, 1}, Ref{1, 2}, Ref{1, 3}))
	s.Learn(names)
	if got := s.Sort(files, "Puppets.S01.1080p.DSNP.WEB-DL-LAZY"); got.Told(Ref{1, 5}) && got.Files[Ref{1, 5}].Name == files[0].Name {
		t.Error("followed", got.Files)
	}
}

// "Dark Frontier (1)" can be the whole of it, with the next number left out.
func TestBothPartsInFirst(t *testing.T) {
	titles := []string{"Story of Aa", "Dark Frontier", "Story of Cc", "Story of Dd"}
	s := showOf("Ship", 45, seasonOf(5, titles, map[int]int{2: 89}, 45), listed("TVmaze", 5, "Story of Aa", "Dark Frontier (1)", "Dark Frontier (2)", "Story of Cc", "Story of Dd"))
	for size, half := range map[int64]bool{21e8: false, 11e8: true} {
		got := s.Sort([]adapter.File{{Name: "Ship.S05E01.mkv", Size: 1e9}, {Name: "Ship.S05E02.Dark.Frontier.(1).mkv", Size: size}, {Name: "Ship.S05E04.mkv", Size: 1e9}, {Name: "Ship.S05E05.mkv", Size: 1e9}}, "Ship S05 1080p")
		if got.Files[Ref{5, 2}].Size != size || (got.Part[Ref{5, 2}] != "") != half || got.Files[Ref{5, 4}].Name != "Ship.S05E05.mkv" {
			t.Error(size, got.Files, got.Part)
		}
	}
}

// Releases from one service that contradict each other leave a doubt.
func TestTornService(t *testing.T) {
	s := showOf("Puppets", 25, seasonOf(1, letters(5), nil, 25), grouped("Disney Plus", 1, Ref{1, 4}, Ref{1, 5}, Ref{1, 1}, Ref{1, 2}, Ref{1, 3}))
	s.Learn([]string{"Puppets.S01E01.Story.of.Dd.1080p.DSNP.WEB-DL-X", "Puppets.S01E03.Story.of.Aa.1080p.DSNP.WEB-DL-X", "Puppets.S01E05.Story.of.Cc.1080p.DSNP.WEB-DL-X", "Puppets.S01E05.Story.of.Bb.1080p.DSNP.WEB-DL-Y"})
	got := s.Sort(named2("Puppets.S01E%02d.1080p.DSNP.WEB-DL.mkv", 1, 5), "Puppets.S01.1080p.DSNP.WEB-DL-LAZY")
	if got.Told(Ref{1, 4}) || got.Part[Ref{1, 4}] == "" || got.Files[Ref{1, 4}].Name != "Puppets.S01E01.1080p.DSNP.WEB-DL.mkv" {
		t.Error(got.Files, got.Part)
	}
}

func TestTitlesBeforeSDTV(t *testing.T) {
	s := showOf("Gallery", 25, seasonOf(3, []string{"Rare Things", "The Other Way", "Fright Night"}, nil, 25))
	got := s.Sort([]adapter.File{{Name: "Gallery.S03E02.Rare.Things.SDTV.m4v", Size: 1}, {Name: "Gallery.S03E03.The.Other.Way.SDTV.m4v", Size: 1}}, "Gallery Complete")
	if got.Files[Ref{3, 1}].Name == "" || got.Files[Ref{3, 2}].Name != "Gallery.S03E03.The.Other.Way.SDTV.m4v" {
		t.Error(got.Files)
	}
}

func numberIn(name string) (int, int, bool) {
	_, n := ParseShow(name)
	if len(n.Episodes) == 0 {
		return 0, 0, false
	}
	return n.Season, n.Episodes[0], true
}

func TestTie(t *testing.T) {
	slots := seasonOf(1, []string{"Alpha Dawn", "Beta Song", "Gamma Ray", "Delta Blues", "Echo Park"}, nil, 40)
	for i := range slots {
		slots[i].Date = fmt.Sprintf("2001-01-%02d", 7*i+1)
	}
	o := listed("TheTVDB", 1, "Alpha Dawn", "Another Name", "Yet Another", "Delta Blues", "TBA")
	o.Episodes[1].Aired, o.Episodes[4].Aired = "2001-01-08", "2001-01-29"
	x := showOf("Letters", 40, slots, o).others[0]
	for n := 1; n <= 5; n++ {
		if h := x.at[Ref{1, n}]; len(h.refs) != 1 || h.refs[0] != (Ref{1, n}) {
			t.Error(n, h)
		}
	}
	o.Episodes[2].Title, o.Episodes[1].Aired = "Alpha Dawn", ""
	if x := showOf("Letters", 40, slots, o).others[0]; len(x.at[Ref{1, 1}].refs) != 0 {
		t.Error("two claim the same", x.at)
	}
}
