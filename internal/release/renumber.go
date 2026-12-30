package release

import (
	"slices"
	"time"

	"cachearr/internal/adapter"
)

// Hold says what an episode of another list is in ours: one episode, several, or a part of one.
type Hold struct {
	Refs     []Ref
	Part, Of int // 0 for all of it
}

// Renumber ties another site's list of a show's episodes, specials included, to ours. What's unclear is
// left out. The same two lists always give the same answer.
func Renumber(info *adapter.Show, ours []Slot, theirs []adapter.Numbered) map[Ref]Hold {
	s := NewSeries(info, "standard", ours)
	theirs = slices.Clone(theirs)
	for i := range theirs {
		theirs[i].TMDB = nil
	}
	out, taken := map[Ref]Hold{}, map[Ref]bool{}
	set := func(at Ref, h Hold) {
		out[at] = h
		for _, r := range h.Refs {
			taken[r] = true
		}
	}
	long := map[int]int{} // how many more episodes a season has here than there
	for _, x := range s.Slots {
		long[x.Season]++
	}
	for _, e := range theirs {
		long[e.Season]--
	}
	tied := s.tie(adapter.Order{Episodes: theirs}).at
	claims := map[Ref]int{}
	for _, h := range tied {
		for _, r := range h.refs {
			claims[r]++
		}
	}
	for at, h := range tied {
		// "Imaginationland (2)" isn't a part of our "Imaginationland" if we have one at that number too.
		if h.part > 1 && long[at.Season] == 0 && claims[at] == 0 && s.slot(at) != nil {
			h = hold{refs: []Ref{at}}
		}
		set(at, Hold{h.refs, h.part, h.of})
	}
	// Specials, and what's left, go by a title or a day that only one episode on each side has.
	only := func(key func(title, date string, r Ref) string) {
		a, b := map[string][]Ref{}, map[string][]Ref{}
		for _, x := range s.Slots {
			if k := key(x.Title, x.Date, x.Ref); k != "" && !taken[x.Ref] {
				a[k] = append(a[k], x.Ref)
			}
		}
		for _, e := range theirs {
			at := Ref{e.Season, e.Number}
			if _, ok := out[at]; ok {
				continue
			}
			if k := key(e.Title, e.Aired, at); k != "" {
				b[k] = append(b[k], at)
			}
		}
		for k, at := range b {
			if len(a[k]) == 1 && len(at) > 1 && slices.Contains(at, a[k][0]) {
				at = a[k] // it's listed twice there, once with our number
			}
			if len(at) == 1 && len(a[k]) == 1 {
				set(at[0], Hold{Refs: a[k]})
			}
		}
	}
	only(func(title, _ string, _ Ref) string {
		if k := titleKey(title); len(k) > 3 && !generic.MatchString(title) {
			return k
		}
		return ""
	})
	only(func(_, date string, r Ref) string {
		if len(date) == 10 && r.Season == 0 {
			return date
		}
		return ""
	})
	// The same number is the same episode if nothing speaks against it: both are still free, and they
	// aired within a few days of each other, or their seasons are equally long.
	when := map[Ref]string{}
	for _, x := range s.Slots {
		when[x.Ref] = x.Date
	}
	for _, e := range theirs {
		at := Ref{e.Season, e.Number}
		date, ok := when[at]
		if _, done := out[at]; ok && !done && !taken[at] && at.Season > 0 && (long[at.Season] == 0 || closeDays(date, e.Aired)) {
			set(at, Hold{Refs: []Ref{at}})
		}
	}
	// If one episode of a season is left on each side, and they aired within two weeks, it's the same one
	// by another title.
	a, b := map[int][]Slot{}, map[int][]adapter.Numbered{}
	for _, x := range s.Slots {
		if !taken[x.Ref] && x.Season > 0 {
			a[x.Season] = append(a[x.Season], x)
		}
	}
	for _, e := range theirs {
		if _, done := out[Ref{e.Season, e.Number}]; !done && e.Season > 0 {
			b[e.Season] = append(b[e.Season], e)
		}
	}
	for season, x := range a {
		if y := b[season]; len(x) == 1 && len(y) == 1 && x[0].Date != "" && within(x[0].Date, y[0].Aired, 14) {
			set(Ref{season, y[0].Number}, Hold{Refs: []Ref{x[0].Ref}})
		}
	}
	// Being called "(2)" doesn't make something a part, if nothing else is a part of the same episode.
	holds := map[Ref][]Ref{}
	for at, h := range out {
		for _, r := range h.Refs {
			holds[r] = append(holds[r], at)
		}
	}
	for _, list := range holds {
		slices.SortFunc(list, Ref.Compare)
		for n, at := range list {
			if h := out[at]; len(list) == 1 {
				h.Part, h.Of = 0, 0
				out[at] = h
			} else if len(h.Refs) == 1 {
				h.Part, h.Of = n+1, len(list)
				out[at] = h
			}
		}
	}
	return out
}

// closeDays reports whether two dates are within three days of each other, or both unknown.
func closeDays(a, b string) bool { return within(a, b, 3) }

func within(a, b string, days int) bool {
	x, err := time.Parse(time.DateOnly, a)
	y, err2 := time.Parse(time.DateOnly, b)
	if err != nil || err2 != nil {
		return a == b
	}
	return x.Sub(y).Abs() <= time.Duration(days)*24*time.Hour
}
