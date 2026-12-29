package release

import (
	"cmp"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"

	"cachearr/internal/adapter"
)

// TMDB sometimes has one long episode where releases have two or three files: a double-length finale as
// "Part 1" and "Part 2", or an opener of three stories, each with its own title and number.

// story is one part of an episode, as a file can hold it.
type story struct {
	Ref
	part, of int
}

var (
	partEnd = re(`^(.*?\S)[\s,:\-(\[]*(?:\b(?:part|pt|chapter) ?|\b)(\d|one|two|three|four|i{1,3}|iv)[)\]\s]*$`)
	partSay = re(`\b(?:part|pt|chapter) ?(?:\d|one|two|three|four|i{1,3}|iv)[)\]\s]*$|\(\d\)\s*$`)
	partNos = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "i": 1, "ii": 2, "iii": 3, "iv": 4}
	slashed = re(`\s+/\s+`)
)

// partOf reads "Zero Hour (2)" and "Zero Hour, Part Two" as part 2 of "Zero Hour".
func partOf(title string) (key string, n int) {
	title = strings.TrimSpace(title)
	if !partSay.MatchString(title) {
		return "", 0
	}
	m := partEnd.FindStringSubmatch(title)
	if m == nil {
		return "", 0
	}
	if n = partNos[strings.ToLower(m[2])]; n == 0 {
		n = number(m[2])
	}
	return titleKey(m[1]), n
}

// usual is how long a season's episodes normally run.
func (s *Series) usual(season int) int {
	var all []int
	for _, x := range s.Slots {
		if x.Season == season && x.Runtime > 0 {
			all = append(all, x.Runtime)
		}
	}
	if len(all) < 3 {
		return s.Runtime
	}
	slices.Sort(all)
	return all[(len(all)-1)/2]
}

// lengths is how many normal episodes would fit in one, or 1 if that isn't clear.
func (s *Series) lengths(x *Slot) int {
	u := s.usual(x.Season)
	if u < 5 || x.Season == 0 || float64(x.Runtime) < 1.6*float64(u) {
		return 1
	}
	r := float64(x.Runtime) / float64(u)
	if n := math.Round(r); n <= 4 && math.Abs(r-n) <= 0.35 {
		return int(n)
	}
	return 1
}

// count is how many files an episode would be in, if each of its stories has its own.
func (s *Series) count(x *Slot) int {
	if n := len(slashed.Split(x.Title, -1)); n > 1 && n < 5 && x.Season > 0 && s.usual(x.Season) > 4 && float64(x.Runtime) > 1.6*float64(s.usual(x.Season)) {
		return n
	}
	return s.lengths(x)
}

// tell prepares what the titles of files are compared with.
func (s *Series) tell() {
	s.stories = map[string]story{}
	keys, twice := map[string]int{}, map[string]bool{}
	for _, x := range s.Slots {
		if x.Season > 0 {
			keys[x.key]++
		}
	}
	add := func(k string, y story) {
		if _, there := s.stories[k]; there || len(k) < 3 || keys[k] > 0 {
			twice[k] = true
		}
		s.stories[k] = y
	}
	for i := range s.Slots {
		x := &s.Slots[i]
		if x.Season == 0 || generic.MatchString(x.Title) {
			continue
		}
		if list := slashed.Split(x.Title, -1); len(list) > 1 {
			for n, t := range list {
				add(titleKey(t), story{x.Ref, n + 1, len(list)})
			}
			continue
		}
		if n := s.lengths(x); n > 1 && keys[x.key] == 1 {
			if k, _ := partOf(x.Title); k == "" { // "Zero Hour (1)" is a part already
				for p := range n {
					add(x.key+"\x00"+string(rune('1'+p)), story{x.Ref, p + 1, n})
				}
			}
		}
	}
	for k := range twice {
		delete(s.stories, k)
	}
}

// story finds out whether a name is of one part of an episode, by its title.
func (s *Series) story(name string) (story, bool) {
	if s.Kind != "standard" || len(s.stories) == 0 {
		return story{}, false
	}
	if _, flat := tidy(name); len(s.numbers(flat).Episodes) > 1 { // "S01E01E02 Homecoming (1)" has both parts
		return story{}, false
	}
	t := strings.Trim(s.text(name), " -.([")
	if y, ok := s.stories[titleKey(t)]; ok {
		return y, true
	}
	if k, n := partOf(t); k != "" && n > 0 && n < 10 {
		y, ok := s.stories[k+"\x00"+string(rune('0'+n))]
		return y, ok
	}
	return story{}, false
}

// joined finds the long episode that a file with several numbers is, as in "S04E01E02 The Long Way Home".
func (s *Series) joined(name string) (Ref, bool) {
	_, flat := tidy(name)
	n := s.numbers(flat)
	if s.Kind != "standard" || len(n.Episodes) < 2 || n.Season == 0 {
		return Ref{}, false
	}
	t := strings.Trim(s.text(name), " -.([")
	k := titleKey(t)
	if whole, _ := partOf(t); whole != "" {
		k = whole
	}
	var found *Slot
	for i := range s.Slots {
		if x := &s.Slots[i]; x.Season > 0 && len(k) >= 3 && x.key == k && !generic.MatchString(x.Title) {
			if found != nil {
				return Ref{}, false
			}
			found = x
		}
	}
	if found == nil || found.Season != n.Season || s.lengths(found) != len(n.Episodes) {
		return Ref{}, false
	}
	return found.Ref, true
}

// alone reports whether a file that says it's a first part is followed by a gap in the numbers, as if
// it stands for both: S05E15 "Dark Harbor (1)", then S05E17.
func (s *Series) alone(first file, videos []file) bool {
	at := func(f file) (int, int) {
		_, flat := tidy(stemOf(f))
		if n := s.numbers(flat); len(n.Episodes) == 1 {
			return n.Season, n.Episodes[0]
		}
		return 0, 0
	}
	season, n := at(first)
	later := false
	for _, f := range videos {
		if x, m := at(f); n > 0 && x == season {
			if m == n+1 {
				return false
			}
			later = later || m > n+1
		}
	}
	return later
}

// Sorted says which files of a release are which episodes.
type Sorted struct {
	Files   map[Ref]adapter.File   // the first one of those in parts
	Parts   map[Ref][]adapter.File // all files, in order, of an episode that has several
	Part    map[Ref]string         // why an episode's file should be checked, such as that it's only a part
	Sure    bool                   // it took the whole release to tell; one file's name alone may mislead
	Strange bool                   // the files have titles, and none is one of this show's episodes
	doubts  map[Ref]bool
	told    map[Ref]bool // like Sure, for one episode
}

// Told reports whether it took the whole release to tell which file is an episode.
func (x *Sorted) Told(r Ref) bool { return x.Sure || x.told[r] }

// Size is how much there is of an episode.
func (x *Sorted) Size(r Ref) int64 {
	n := int64(0)
	for _, f := range x.Parts[r] {
		n += f.Size
	}
	return cmp.Or(n, x.Files[r].Size)
}

func newSorted() *Sorted {
	return &Sorted{Files: map[Ref]file{}, Parts: map[Ref][]file{}, Part: map[Ref]string{}, doubts: map[Ref]bool{}, told: map[Ref]bool{}}
}

func stemOf(f file) string { return strings.TrimSuffix(path.Base(f.Name), path.Ext(f.Name)) }

// apportion takes out the files that are parts of an episode, and returns the rest.
func (s *Series) apportion(out *Sorted, videos []file) (rest []file) {
	have := map[Ref][]file{}
	of := map[Ref]int{}
	mine := map[string]bool{}
	for _, f := range videos {
		if r, ok := s.joined(stemOf(f)); ok {
			if mine[f.Name] = true; f.Size > out.Files[r].Size {
				out.Files[r] = f
			}
			continue
		}
		y, ok := s.story(stemOf(f))
		if !ok {
			continue
		}
		mine[f.Name] = true
		if have[y.Ref] == nil {
			have[y.Ref] = make([]file, y.of)
			of[y.Ref] = y.of
		}
		if old := have[y.Ref][y.part-1]; f.Size > old.Size || old.Name == "" {
			have[y.Ref][y.part-1] = f
		}
	}
	for r, list := range have {
		if out.Files[r].Name != "" { // there's a whole one
			continue
		}
		if !slices.ContainsFunc(list, func(f file) bool { return f.Name == "" }) {
			out.Files[r], out.Parts[r] = list[0], list
		} else if list[0].Name != "" { // better than nothing
			if out.Files[r] = list[0]; !s.alone(list[0], videos) {
				out.Part[r] = onlyPart(1, of[r])
			}
		}
	}
	for _, f := range videos {
		if !mine[f.Name] {
			rest = append(rest, f)
		}
	}
	return rest
}

func onlyPart(n, of int) string {
	return "This is only part " + digit(n) + " of " + digit(of) + "."
}

func digit(n int) string { return string(rune('0' + n)) }

// byCount goes by how many files there are. If a season's files are numbered from 1 without a gap, and
// there are exactly as many as TMDB's episodes would make if each long one were in parts, that settles
// which is which, unless a title in any of the names says otherwise.
func (s *Series) byCount(videos []file, whole Numbers) *Sorted {
	if s.Kind != "standard" || len(videos) < 3 {
		return nil
	}
	season, by := 0, map[int]file{}
	for _, f := range videos {
		_, base := tidy(stemOf(f))
		n := s.numbers(base)
		in := n.Season
		if len(n.Episodes) != 1 {
			at := s.bare(base, n)
			if len(at) != 1 || len(whole.Seasons) != 1 || !n.none() && len(n.Running) == 0 {
				return nil
			}
			in, n.Episodes = whole.Seasons[0], at
		}
		if _, twice := by[n.Episodes[0]]; twice || in == 0 || season != 0 && in != season {
			return nil
		}
		season, by[n.Episodes[0]] = in, f
	}
	out, next, have, split := newSorted(), 1, 0, false
	for i := range s.Slots {
		x := &s.Slots[i]
		if x.Season != season {
			continue
		}
		have++
		if !x.Aired || x.Runtime == 0 {
			return nil
		}
		k := s.count(x)
		var list []file
		for range k {
			f, ok := by[next]
			if !ok {
				return nil
			}
			list = append(list, f)
			next++
		}
		for p, f := range list {
			if y, ok := s.story(stemOf(f)); ok && (y.Ref != x.Ref || y.part != p+1) {
				return nil
			} else if said, sure := s.byTitle(stemOf(f), Numbers{Season: season, Episodes: []int{next}}, nil); sure && !slices.Contains(said, x.Ref) {
				return nil
			}
		}
		out.Files[x.Ref] = list[0]
		if k > 1 {
			out.Parts[x.Ref], split = list, true
		}
	}
	if !split || next-1 != len(by) || have == 0 {
		return nil
	}
	out.Sure = true
	return out
}

// strange reports whether files that give titles besides their numbers never give one of this show's.
func (s *Series) strange(videos []file) bool {
	if s.Kind != "standard" {
		return false
	}
	named, all := 0, 0
	for _, x := range s.Slots {
		if x.Season > 0 {
			if all++; len(x.key) > 1 && !generic.MatchString(x.Title) {
				named++
			}
		}
	}
	if named*2 < all {
		return false
	}
	titles := map[string]bool{}
	for _, f := range videos {
		_, base := tidy(stemOf(f))
		n := s.numbers(base)
		if len(n.Episodes) == 0 {
			continue
		}
		text := strings.Trim(s.text(base), " -.([")
		if k := titleKey(text); len(k) >= 4 && !generic.MatchString(strings.ToLower(text)) {
			if _, ok := s.story(base); ok {
				return false
			} else if _, ok := s.byTitle(base, n, nil); ok {
				return false
			} else if _, ok := s.mentioned(text); ok {
				return false
			} else if slices.ContainsFunc(s.Slots, func(x Slot) bool { return x.key == k || len(x.key) >= 5 && strings.Contains(k, x.key) }) {
				return false
			}
			titles[k] = true
		}
	}
	return len(titles) >= 3
}

// PartOf says which part of which episode a file is, if its name tells.
func (s *Series) PartOf(name string) (r Ref, n int, ok bool) {
	y, ok := s.story(stemOf(file{Name: name}))
	return y.Ref, y.part, ok
}

// Extent says how much a release has, going by its name: the whole series, whole seasons or single
// episodes. It's empty if the name doesn't say.
func (s *Series) Extent(title string) (kind string, seasons []int) {
	_, n := s.parse(title)
	last := map[int]int{}
	for _, x := range s.Slots {
		if x.Season > 0 && x.Aired {
			last[x.Season] = max(last[x.Season], x.Number)
		}
	}
	switch {
	case n.Whole:
		for k := range last {
			seasons = append(seasons, k)
		}
		slices.Sort(seasons)
		return "series", seasons
	case len(n.Seasons) > 0:
		for k := range last {
			if !slices.Contains(n.Seasons, k) {
				return "season", n.Seasons
			}
		}
		if len(last) == 0 {
			return "season", n.Seasons
		}
		return "series", n.Seasons
	case len(n.Episodes) > 1 && last[n.Season] > 1 && n.Episodes[0] == 1 && n.Episodes[len(n.Episodes)-1] >= last[n.Season]:
		return "season", []int{n.Season}
	case len(n.Episodes) > 0 || n.Date != "" || len(n.Running) == 1:
		return "episodes", nil
	}
	return "", nil
}

// Says is what a file's own name says it is: its title if that's there, or else its numbers.
func (s *Series) Says(name string) string {
	base := stemOf(file{Name: name})
	if y, ok := s.story(base); ok {
		return fmt.Sprint("part ", y)
	}
	_, flat := tidy(base)
	n := s.numbers(flat)
	if refs, ok := s.byTitle(base, n, nil); ok {
		return fmt.Sprint("episode ", refs)
	}
	if len(n.Episodes) == 0 {
		return ""
	}
	return fmt.Sprint("number ", n.Season, n.Episodes)
}

// seasons sorts the files of each season that's numbered from its start in an order other than TMDB's, and
// returns the rest.
func (s *Series) seasons(out *Sorted, videos []file, whole Numbers, origin string) (rest []file) {
	by, unclear := map[int]map[int]file{}, map[int]bool{}
	in := map[string]int{}
	for _, f := range videos {
		_, base := tidy(stemOf(f))
		n := s.numbers(base)
		season := n.Season
		if len(n.Episodes) != 1 {
			at := s.bare(base, n)
			if len(at) != 1 || len(whole.Seasons) != 1 || !n.none() && len(n.Running) == 0 {
				if season > 0 { // a file with two numbers: they aren't one for each
					unclear[season] = true
				} else {
					return videos
				}
				continue
			}
			season, n.Episodes = whole.Seasons[0], at
		}
		if season == 0 {
			continue
		}
		if by[season] == nil {
			by[season] = map[int]file{}
		}
		if _, twice := by[season][n.Episodes[0]]; twice {
			unclear[season] = true
		}
		by[season][n.Episodes[0]], in[f.Name] = f, season
	}
	done := map[int]bool{}
	for season, list := range by {
		if unclear[season] || s.slot(Ref{season, 1}) == nil {
			continue
		}
		x := s.follow(list, season, origin)
		if x == nil {
			continue
		}
		done[season] = true
		for r, f := range x.Files {
			if _, twice := out.Files[r]; twice {
				continue
			}
			out.Files[r], out.told[r] = f, x.Sure
			if x.Parts[r] != nil {
				out.Parts[r] = x.Parts[r]
			}
			if x.Part[r] != "" {
				out.Part[r] = x.Part[r]
			}
		}
	}
	for _, f := range videos {
		if n, ok := in[f.Name]; !ok || !done[n] {
			rest = append(rest, f)
		}
	}
	return rest
}

// learned reports whether named releases from the same place showed their own order for a season.
func (s *Series) learned(season int, origin string) bool {
	for at := range s.orders[origin] {
		if at.Season == season {
			return true
		}
	}
	return false
}
