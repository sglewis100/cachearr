package release

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

// said lists what each of their episodes is of ours.
func said(info *adapter.Show, ours, theirs []string) string {
	var slots []Slot
	var list []adapter.Numbered
	for _, x := range ours {
		var s Slot
		at, rest, _ := strings.Cut(x, " ")
		fmt.Sscanf(at, "%d.%d", &s.Season, &s.Number)
		s.Date, s.Title, _ = strings.Cut(rest, " ")
		s.Aired, s.Runtime = true, 45
		slots = append(slots, s)
	}
	for _, x := range theirs {
		var n adapter.Numbered
		at, rest, _ := strings.Cut(x, " ")
		fmt.Sscanf(at, "%d.%d", &n.Season, &n.Number)
		n.Aired, n.Title, _ = strings.Cut(rest, " ")
		n.Runtime = 45
		list = append(list, n)
	}
	var out []string
	for at, h := range Renumber(info, slots, list) {
		x := fmt.Sprintf("%d.%d=", at.Season, at.Number)
		for n, r := range h.Refs {
			if n > 0 {
				x += "+"
			}
			x += fmt.Sprintf("%d.%d", r.Season, r.Number)
		}
		if h.Of > 0 {
			x += fmt.Sprintf(" part %d of %d", h.Part, h.Of)
		}
		out = append(out, x)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

func TestRenumber(t *testing.T) {
	info := &adapter.Show{Title: "A Show", Year: 1990}
	for _, x := range []struct {
		name         string
		ours, theirs []string
		want         string
	}{
		{"a pilot in two parts",
			[]string{"1.1 1990-01-01 Far Point", "1.2 1990-01-08 The Naked Now", "1.3 1990-01-15 Code of Honor"},
			[]string{"1.1 1990-01-01 Far Point (1)", "1.2 1990-01-01 Far Point (2)", "1.3 1990-01-08 The Naked Now", "1.4 1990-01-15 Code of Honor"},
			"1.1=1.1 part 1 of 2, 1.2=1.1 part 2 of 2, 1.3=1.2, 1.4=1.3"},
		{"another order",
			[]string{"1.1 1990-01-01 Pilot", "1.2 1990-01-08 Fever", "1.3 1990-01-15 Last Days"},
			[]string{"1.1 1990-01-01 Pilot", "1.2 1990-01-08 Last Days", "1.3 1990-01-15 Fever"},
			"1.1=1.1, 1.2=1.3, 1.3=1.2"},
		{"equally many episodes, one of them numbered in its title",
			[]string{"1.1 1990-01-01 Imaginary Land", "1.2 1990-01-08 Imaginary Land: Episode II", "1.3 1990-01-15 Other"},
			[]string{"1.1 1990-01-01 Imaginary Land (1)", "1.2 1990-01-08 Imaginary Land (2)", "1.3 1990-01-15 Other"},
			"1.1=1.1, 1.2=1.2, 1.3=1.3"},
		{"titles that say nothing",
			[]string{"1.1 1990-01-01 Episode 1", "1.2 1990-01-08 Episode 2"},
			[]string{"1.1 1990-01-02 Episode 1", "1.2 1990-01-09 Episode 2"},
			"1.1=1.1, 1.2=1.2"},
		{"a special by its title", // and one that nobody can place
			[]string{"0.1 1991-01-01 Making of the Show", "1.1 1990-01-01 Pilot"},
			[]string{"0.4 1995-01-01 Making of the Show", "0.5 1996-01-01 Reunion", "1.1 1990-01-01 Pilot"},
			"0.4=0.1, 1.1=1.1"},
		{"a special that's listed twice",
			[]string{"0.8 2022-01-01 Eve of the Robots", "1.1 1990-01-01 Pilot"},
			[]string{"0.5 2022-01-01 Eve of the Robots", "0.8 2022-01-01 Eve of the Robots", "1.1 1990-01-01 Pilot"},
			"0.8=0.8, 1.1=1.1"},
		{"the only one left, by another title",
			[]string{"1.1 1990-01-01 Kermit", "1.2 1990-01-08 Mark H", "1.3 1990-01-15 Piggy"},
			[]string{"1.1 1990-01-02 The Stars of Space", "1.2 1990-01-09 Kermit", "1.3 1990-01-16 Piggy", "1.4 1999-01-01 Gonzo"},
			"1.2=1.1, 1.3=1.3"},
		{"the only one left on both sides",
			[]string{"1.1 1990-01-01 Kermit", "1.2 1990-01-08 Mark H", "1.3 1990-01-15 Piggy"},
			[]string{"1.1 1990-01-02 The Stars of Space", "1.2 1990-01-09 Kermit", "1.3 1990-01-16 Piggy"},
			"1.1=1.2, 1.2=1.1, 1.3=1.3"},
	} {
		if got := said(info, x.ours, x.theirs); got != x.want {
			t.Errorf("%s:\n got %s\nwant %s", x.name, got, x.want)
		}
	}
}
