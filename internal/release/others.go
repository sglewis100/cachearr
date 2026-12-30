package release

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"

	"cachearr/internal/adapter"
)

// Releases often follow another site's numbers, which join or split episodes differently than TMDB. The
// lists of those sites say what such a number is on TMDB. A list is only an offer: the names of the files,
// how many there are, and how big they are decide which one a release follows.

// hold is what a number of another order stands for on TMDB: one episode, several, or a part of one.
type hold struct {
	refs     []Ref
	part, of int // 0 for all of it
}

func (h hold) equal(o hold) bool {
	return slices.Equal(h.refs, o.refs) && h.part == o.part && h.of == o.of
}

type other struct {
	source, name string
	shop         string // the service it's named after
	aired        bool
	at           map[Ref]hold
	last         map[int]int // the highest number in each season
	loose        map[int]int // how many of a season aren't on TMDB, as far as can be told
}

// shopOf recognizes the streaming service that an order is named after, as releases abbreviate it.
func shopOf(name string) string {
	k := Key(name)
	for _, x := range [][2]string{{"disney", "DSNP"}, {"amazon", "AMZN"}, {"primevideo", "AMZN"}, {"netflix", "NF"}, {"hulu", "HULU"}, {"hbomax", "HMAX"}, {"appletv", "ATVP"}, {"peacock", "PCOK"}, {"paramount", "PMTP"}, {"itunes", "IT"}} {
		if strings.Contains(k, x[0]) {
			return x[1]
		}
	}
	return ""
}

func (s *Series) by() string { return cmp.Or(s.By, adapter.ByTMDB) }

// Given notes other orders without preparing them, for LearnAs to compare.
func (s *Series) Given(list []adapter.Order) { s.given = list }

// Consider prepares other orders for use.
func (s *Series) Consider(list []adapter.Order) {
	s.others, s.past, s.looks = nil, map[int]bool{}, nil
	s.given = list
	if s.Kind != "standard" {
		return
	}
	for _, o := range list {
		if x := s.tie(o); len(x.at) > 0 {
			s.others = append(s.others, x)
		}
	}
}

// tie finds TMDB's episode for each one of another order: by what the order says itself, by title, by
// date, and by the gap between two that are known. What stays unclear is left out.
func (s *Series) tie(o adapter.Order) *other {
	out := &other{source: o.Source, name: o.Name, shop: shopOf(o.Name), aired: o.Aired, at: map[Ref]hold{}, last: map[int]int{}, loose: map[int]int{}}
	list := slices.Clone(o.Episodes)
	slices.SortStableFunc(list, func(a, b adapter.Numbered) int { return Ref{a.Season, a.Number}.Compare(Ref{b.Season, b.Number}) })
	list = slices.DeleteFunc(list, func(e adapter.Numbered) bool { return e.Season < 1 || e.Number < 1 })
	list = slices.CompactFunc(list, func(a, b adapter.Numbered) bool { return a.Season == b.Season && a.Number == b.Number })
	taken := map[Ref]int{} // by how many
	set := func(e adapter.Numbered, h hold) {
		out.at[Ref{e.Season, e.Number}] = h
		for _, r := range h.refs {
			taken[r]++
		}
	}
	if slices.ContainsFunc(list, func(e adapter.Numbered) bool { return len(e.TMDB) == 2 }) {
		times := map[Ref]int{}
		for _, e := range list {
			if len(e.TMDB) == 2 {
				times[Ref{e.TMDB[0], e.TMDB[1]}]++
			}
		}
		nth := map[Ref]int{}
		for _, e := range list {
			if len(e.TMDB) != 2 {
				continue
			}
			r := Ref{e.TMDB[0], e.TMDB[1]}
			if s.slot(r) == nil || times[r] > 4 {
				continue
			}
			h := hold{refs: []Ref{r}}
			if nth[r]++; times[r] > 1 {
				h.part, h.of = nth[r], times[r]
			}
			set(e, h)
		}
	} else {
		s.tieByTitle(list, set)
		for r, n := range taken { // two that claim the same whole episode are both unclear
			if n > 1 {
				for at, h := range out.at {
					if h.part == 0 && slices.Contains(h.refs, r) {
						delete(out.at, at)
					}
				}
			}
		}
		taken = map[Ref]int{}
		for _, h := range out.at {
			for _, r := range h.refs {
				taken[r]++
			}
		}
		s.tieByDate(list, out.at, taken, set)
		s.tieByGap(list, out.at, taken, set)
	}
	for _, e := range list {
		out.last[e.Season] = max(out.last[e.Season], e.Number)
		if _, ok := out.at[Ref{e.Season, e.Number}]; !ok {
			out.loose[e.Season]++
		}
	}
	return out
}

func (s *Series) tieByTitle(list []adapter.Numbered, set func(adapter.Numbered, hold)) {
	at := map[string][]Ref{}      // by title
	halves := map[string][]Slot{} // TMDB's own "Ghosts (1)" and "Ghosts (2)", by what they're parts of
	for _, x := range s.Slots {
		if len(x.key) > 1 && !generic.MatchString(x.Title) {
			at[x.key] = append(at[x.key], x.Ref)
			if k, n := partOf(x.Title); k != "" && n > 0 && x.Season > 0 {
				halves[k] = append(halves[k], x)
			}
		}
	}
	one := func(k string, season int) (Ref, bool) {
		refs := at[k]
		if in := slices.DeleteFunc(slices.Clone(refs), func(r Ref) bool { return r.Season != season }); len(in) > 0 {
			refs = in
		} else if in := slices.DeleteFunc(slices.Clone(refs), func(r Ref) bool { return r.Season == 0 }); len(in) > 0 {
			refs = in
		}
		if len(refs) != 1 {
			return Ref{}, false
		}
		return refs[0], true
	}
	// Which parts this order has of each title.
	parts := map[string]int{}
	for _, e := range list {
		if k, n := partOf(e.Title); k != "" {
			parts[k] = max(parts[k], n)
		}
	}
	for _, e := range list {
		k := titleKey(e.Title)
		if len(k) < 2 || generic.MatchString(e.Title) {
			continue
		}
		if r, ok := one(k, e.Season); ok {
			set(e, hold{refs: []Ref{r}})
			continue
		}
		if y, ok := s.stories[k]; ok {
			set(e, hold{refs: []Ref{y.Ref}, part: y.part, of: y.of})
			continue
		}
		if whole, n := partOf(e.Title); whole != "" { // "Ghosts, Part One" for "Ghosts (1)"
			if i := slices.IndexFunc(halves[whole], func(x Slot) bool { _, m := partOf(x.Title); return m == n && x.Season == e.Season }); i >= 0 {
				set(e, hold{refs: []Ref{halves[whole][i].Ref}})
				continue
			}
		}
		if whole, n := partOf(e.Title); whole != "" && n > 0 && parts[whole] > 1 && parts[whole] < 5 {
			if r, ok := one(whole, e.Season); ok {
				set(e, hold{refs: []Ref{r}, part: n, of: parts[whole]})
				continue
			}
		}
		if both := halves[k]; len(both) > 1 {
			var refs []Ref
			for _, x := range both {
				refs = append(refs, x.Ref)
			}
			if refs[len(refs)-1].Season == refs[0].Season && refs[len(refs)-1].Number == refs[0].Number+len(refs)-1 {
				set(e, hold{refs: refs})
			}
		}
	}
}

func (s *Series) tieByDate(list []adapter.Numbered, at map[Ref]hold, taken map[Ref]int, set func(adapter.Numbered, hold)) {
	theirs, ours := map[string][]adapter.Numbered{}, map[string][]Ref{}
	for _, e := range list {
		if _, ok := at[Ref{e.Season, e.Number}]; len(e.Aired) == 10 {
			theirs[e.Aired] = append(theirs[e.Aired], e)
			if ok {
				theirs[e.Aired] = append(theirs[e.Aired], e) // no longer the only one
			}
		}
	}
	for _, x := range s.Slots {
		if x.Season > 0 && len(x.Date) == 10 {
			ours[x.Date] = append(ours[x.Date], x.Ref)
		}
	}
	for day, e := range theirs {
		if r := ours[day]; len(e) == 1 && len(r) == 1 && taken[r[0]] == 0 && r[0].Season == e[0].Season {
			set(e[0], hold{refs: r})
		}
	}
}

func (s *Series) tieByGap(list []adapter.Numbered, at map[Ref]hold, taken map[Ref]int, set func(adapter.Numbered, hold)) {
	for i := 0; i < len(list); i++ {
		if _, ok := at[Ref{list[i].Season, list[i].Number}]; ok || i == 0 || list[i-1].Season != list[i].Season {
			continue
		}
		from, ok := at[Ref{list[i-1].Season, list[i-1].Number}]
		if !ok {
			continue
		}
		j := i
		for j < len(list) && list[j].Season == list[i].Season && len(at[Ref{list[j].Season, list[j].Number}].refs) == 0 {
			j++
		}
		if j == len(list) || list[j].Season != list[i].Season {
			continue
		}
		a, b := from.refs[len(from.refs)-1], at[Ref{list[j].Season, list[j].Number}].refs[0]
		if a.Season != list[i].Season || b.Season != a.Season || b.Number-a.Number-1 != j-i || from.of != from.part {
			continue
		}
		free := true
		for n := a.Number + 1; n < b.Number; n++ {
			free = free && s.slot(Ref{a.Season, n}) != nil && taken[Ref{a.Season, n}] == 0
		}
		for n := i; free && n < j; n++ {
			set(list[n], hold{refs: []Ref{{a.Season, a.Number + 1 + n - i}}})
		}
	}
}

// plan says which file, by its number in a season, is what.
type plan struct {
	at    map[int]hold
	other *other // where it's from, or nil for TMDB's own
	agree int    // files whose titles say the same
}

func same(a, b map[int]hold) bool { return maps.EqualFunc(a, b, hold.equal) }

// numbered is TMDB's own numbering, and long the same with each long episode in parts.
func (s *Series) numbered(season int) (plain, long map[int]hold) {
	plain, long = map[int]hold{}, map[int]hold{}
	next := 1
	for i := range s.Slots {
		x := &s.Slots[i]
		if x.Season != season || !x.Aired {
			continue
		}
		plain[x.Number] = hold{refs: []Ref{x.Ref}}
		k := s.count(x)
		for p := range k {
			h := hold{refs: []Ref{x.Ref}}
			if k > 1 {
				h.part, h.of = p+1, k
			}
			long[next] = h
			next++
		}
	}
	return plain, long
}

// of a season, as far as it has aired.
func (o *other) season(s *Series, n int) map[int]hold {
	if o.loose[n]*5 > o.last[n] { // too much of it is unknown
		return nil
	}
	out := map[int]hold{}
	used := map[Ref]bool{}
	for at, h := range o.at {
		if at.Season == n {
			for _, r := range h.refs {
				used[r] = true
			}
		}
	}
	for k := 1; k <= o.last[n]; k++ {
		h, ok := o.at[Ref{n, k}]
		if !ok {
			if x := s.slot(Ref{n, k}); x == nil || used[x.Ref] {
				out[k] = hold{}
			} else if x.Aired { // nothing speaks against TMDB's number
				out[k] = hold{refs: []Ref{x.Ref}}
			}
			continue
		}
		if x := s.slot(h.refs[0]); x.Aired {
			out[k] = h
		}
	}
	return out
}

// joins are the ways to get to a number of files by joining two-parters, "Ghosts (1)" and "Ghosts (2)", in one
// file each. The sizes have to show it: those files are far bigger than the rest.
func (s *Series) joins(base map[int]hold, by map[int]file) map[int]hold {
	gone := len(base) - len(by)
	if gone < 1 || gone > 6 {
		return nil
	}
	var pairs []int // the first number of each
	for n := 1; n < len(base); n++ {
		a, b := base[n], base[n+1]
		if len(a.refs) != 1 || len(b.refs) != 1 {
			continue
		}
		if a.of == 2 && a.part == 1 && b.part == 2 && a.refs[0] == b.refs[0] {
			pairs = append(pairs, n)
			continue
		}
		x, y := s.slot(a.refs[0]), s.slot(b.refs[0])
		if a.part > 0 || b.part > 0 || x == nil || y == nil {
			continue
		}
		k, p := partOf(x.Title)
		l, q := partOf(y.Title)
		if k != "" && k == l && p == 1 && q == 2 {
			pairs = append(pairs, n)
		}
	}
	if len(pairs) < gone || len(pairs) > 8 {
		return nil
	}
	var sizes []int64
	for _, f := range by {
		sizes = append(sizes, f.Size)
	}
	slices.Sort(sizes)
	middle := float64(sizes[len(sizes)/2])
	var found map[int]hold
	for bits := range 1 << len(pairs) {
		joined := map[int]bool{}
		for i, n := range pairs {
			if bits>>i&1 == 1 {
				joined[n] = true
			}
		}
		if len(joined) != gone {
			continue
		}
		try, k, fits := map[int]hold{}, 1, true
		for n := 1; n <= len(base) && fits; n++ {
			big := float64(by[k].Size) > 1.5*middle
			if joined[n] {
				h := hold{refs: slices.Concat(base[n].refs, base[n+1].refs)}
				if base[n].part > 0 {
					h = hold{refs: base[n].refs}
				}
				try[k], fits = h, big
				n++
			} else {
				try[k] = base[n]
				fits = !big || !slices.Contains(pairs, n) && !slices.Contains(pairs, n-1)
			}
			k++
		}
		if !fits {
			continue
		}
		if found != nil && !same(found, try) {
			return nil
		}
		found = try
	}
	return found
}

// agrees counts the files whose titles say the same as a plan, and is less than zero if any says otherwise.
func (s *Series) agrees(at map[int]hold, by map[int]file, season int) (n int) {
	for k, f := range by {
		h, name := at[k], stemOf(f)
		if y, ok := s.story(name); ok {
			if len(h.refs) != 1 || h.refs[0] != y.Ref || h.part != y.part && h.part != 0 {
				return -1
			}
			n++
		} else if said, sure := s.byTitle(name, Numbers{Season: season, Episodes: []int{k}}, nil); sure {
			if !slices.Contains(h.refs, said[0]) {
				return -1
			}
			n++
		} else if r, ok := s.mentioned(s.text(name)); ok { // "Guest Joel Grey"
			if !slices.Contains(h.refs, r) {
				return -1
			}
			n++
		}
	}
	return n
}

// follow finds out which order the files of a season are numbered in, and sorts them by it. It returns nil
// if TMDB's own does, or if nothing tells. Shop is where the release comes from.
func (s *Series) follow(by map[int]file, season int, origin string) *Sorted {
	if len(s.others) == 0 && len(by) < 3 {
		return nil
	}
	if s.learned(season, origin) {
		return s.confirmed(by, season, origin)
	}
	last, first := slices.Max(slices.Collect(maps.Keys(by))), slices.Min(slices.Collect(maps.Keys(by)))
	complete := first == 1 && last == len(by) && len(by) > 2
	plain, long := s.numbered(season)
	type base struct {
		at    map[int]hold
		other *other
	}
	bases := []base{{plain, nil}, {long, nil}}
	for _, o := range s.others {
		if at := o.season(s, season); len(at) > 0 {
			bases = append(bases, base{at, o})
		}
	}
	var fits []plan
	add := func(at map[int]hold, o *other) {
		n := s.agrees(at, by, season)
		if n < 0 {
			return
		}
		for i := range fits {
			if same(fits[i].at, at) {
				if o != nil && (fits[i].other == nil || o.aired || o.shop == origin) && !same(at, plain) {
					fits[i].other = o
				}
				return
			}
		}
		fits = append(fits, plan{at, o, n})
	}
	if complete {
		for _, b := range bases {
			if len(b.at) == len(by) {
				add(b.at, b.other)
			}
		}
		if len(fits) == 0 {
			for _, b := range bases {
				if at := s.joins(b.at, by); at != nil {
					add(at, b.other)
				}
			}
		}
	}
	own := slices.IndexFunc(fits, func(p plan) bool { return same(p.at, plain) })
	if len(fits) == 0 { // not all of it is there, but its numbers go past TMDB's last
		top := 0
		for n := range plain {
			top = max(top, n)
		}
		if last <= top || top == 0 {
			return nil
		}
		for _, o := range s.others {
			at := o.season(s, season)
			if o.aired && at != nil && last <= len(at) {
				add(at, o)
			}
		}
	}
	if len(fits) == 0 {
		return nil
	}
	best := 0
	for i, p := range fits {
		if p.agree > fits[best].agree {
			best = i
		}
	}
	pick, why := fits[best], ""
	others := slices.DeleteFunc(slices.Clone(fits), func(p plan) bool { return p.agree < pick.agree || same(p.at, pick.at) })
	if len(others) > 0 { // several fit just as well
		choice := own
		if pick.agree == 0 {
			if i := slices.IndexFunc(fits, func(p plan) bool { return p.other != nil && p.other.shop != "" && p.other.shop == origin }); i >= 0 {
				choice = i
			}
		}
		if choice < 0 {
			if choice = slices.IndexFunc(fits, func(p plan) bool { return p.other != nil && p.other.aired }); choice < 0 {
				choice = best
			}
		}
		pick = fits[choice]
		others = slices.DeleteFunc(fits, func(p plan) bool {
			return p.agree < pick.agree || same(p.at, pick.at) || p.other != nil && !p.other.aired && p.other.shop != origin
		})
		why = "Sites number this season in different orders, and the names of the files don't say which one they follow."
	}
	if len(others) == 0 && pick.agree == 0 && pick.other != nil && !pick.other.aired {
		out := s.arrange(by, pick.at, nil, "") // only the number of files speaks for it
		out.Sure = false
		for r := range out.Files {
			if out.Part[r] == "" {
				out.Part[r] = "It goes by another order of this season, which only the number of files points to."
			}
		}
		return out
	}
	if same(pick.at, plain) && len(others) == 0 {
		return nil
	}
	return s.arrange(by, pick.at, others, why)
}

// confirmed uses a list that says the same as everything named releases from the same place showed. Those
// give only some of a season's numbers, and the list the rest.
func (s *Series) confirmed(by map[int]file, season int, origin string) *Sorted {
	var pick map[int]hold
	for _, o := range s.others {
		at := o.season(s, season)
		if len(at) != len(by) || s.agrees(at, by, season) < 0 {
			continue
		}
		fits := true
		check := func(n Ref, is Ref) {
			if n.Season == season {
				fits = fits && len(at[n.Number].refs) == 1 && at[n.Number].refs[0] == is && at[n.Number].part < 2
			}
		}
		for n, is := range s.orders[origin] {
			check(n, is)
		}
		for n := range s.steady[origin] {
			check(n, n)
		}
		if !fits {
			continue
		}
		if pick != nil && !same(pick, at) {
			return nil
		}
		pick = at
	}
	for k := 1; k <= len(by); k++ {
		if by[k].Name == "" {
			return nil
		}
	}
	if pick == nil {
		return nil
	}
	out := s.arrange(by, pick, nil, "")
	if s.torn[origin][season] { // others from there use another one
		out.Sure = false
		for r := range out.Files {
			if out.Part[r] == "" {
				out.Part[r] = "Releases from the same service number this season in different ways, and the file's name doesn't say which one it follows."
			}
		}
	}
	return out
}

// arrange gives each file to what a plan says it is.
func (s *Series) arrange(by map[int]file, at map[int]hold, others []plan, why string) *Sorted {
	out := newSorted()
	out.Sure = len(others) == 0
	have := map[Ref][]file{}
	of := map[Ref]int{}
	for _, k := range slices.Sorted(maps.Keys(by)) {
		h := at[k]
		for _, r := range h.refs {
			if h.part == 0 {
				out.Files[r] = by[k]
			} else {
				if have[r] == nil {
					have[r], of[r] = make([]file, h.of), h.of
				}
				have[r][h.part-1] = by[k]
			}
			if slices.ContainsFunc(others, func(p plan) bool { return !p.at[k].equal(h) }) {
				if out.Part[r] == "" {
					out.Part[r] = why
				}
			}
		}
	}
	var sizes []int64
	for _, f := range by {
		sizes = append(sizes, f.Size)
	}
	slices.Sort(sizes)
	for r, list := range have {
		if out.Files[r].Name != "" || list[0].Name == "" {
			continue
		}
		alone := !slices.ContainsFunc(list[1:], func(f file) bool { return f.Name != "" })
		if out.Files[r] = list[0]; alone && len(by) > 2 && 2*list[0].Size > 3*sizes[len(sizes)/2] {
			continue // so big that it has all parts, whatever its name says
		}
		if slices.ContainsFunc(list, func(f file) bool { return f.Name == "" }) {
			out.Part[r] = onlyPart(1, of[r])
		} else {
			out.Parts[r] = list
		}
	}
	return out
}

// elsewhere says what the number of a single release means in the orders most of them follow. It's
// nothing if those don't have it, or don't agree.
func (s *Series) elsewhere(at Ref) (h hold, ok bool) {
	for _, o := range s.others {
		if x, has := o.at[at]; o.aired && has {
			if ok && !x.equal(h) {
				return hold{}, false
			}
			h, ok = x, true
		}
	}
	return h, ok
}

// beyond reports whether a season's numbers go past TMDB's last one there, but not past other orders'.
func (s *Series) beyond(at Ref) bool {
	if at.Season < 1 || s.slot(at) != nil || s.slot(Ref{at.Season, 1}) == nil {
		return false
	}
	_, ok := s.elsewhere(at)
	return ok
}

// span finds the one episode that several numbers in a name are the parts of, as in "S02E46-E48".
func (s *Series) span(n Numbers) (r Ref, ok bool) {
	for i, e := range n.Episodes {
		h, known := s.elsewhere(Ref{n.Season, e})
		if !known || len(h.refs) != 1 || h.of != len(n.Episodes) || i > 0 && h.refs[0] != r {
			return Ref{}, false
		}
		r = h.refs[0]
	}
	return r, len(n.Episodes) > 1
}

// anthology finds the episode whose stories a name lists, as in "S02E05-E08 A Death in the Family-The Merciful".
// The numbers then count the stories, so they say nothing here.
func (s *Series) anthology(name string, n Numbers) (Ref, bool) {
	if s.Kind != "standard" || len(n.Episodes) < 2 {
		return Ref{}, false
	}
	text := strings.ReplaceAll(Key(s.text(name)), " ", "")
	found, all := Ref{}, 0
	for _, x := range s.Slots {
		list := slashed.Split(x.Title, -1)
		if x.Season != n.Season || len(list) < 2 {
			continue
		}
		have := 0
		for _, t := range list {
			if k := titleKey(t); len(k) >= 4 && strings.Contains(text, k) {
				have++
			}
		}
		if have > 1 && (have == len(list) || len(n.Episodes) == len(list)) {
			found = x.Ref
			all++
		}
	}
	return found, all == 1
}

// Reading is what a file's name can mean, going by one site's numbers or by a title in it.
type Reading struct {
	From   []string // the sites whose numbers say so
	Titled bool     // its title is in the name
	Refs   []Ref
}

// Readings lists what the name of a file can mean, for a person to compare.
func (s *Series) Readings(name string) (out []Reading) {
	_, base := tidy(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	if r, ok := s.Mentions(name); ok {
		out = append(out, Reading{nil, true, []Ref{r}})
	}
	n := s.numbers(base)
	if len(n.Episodes) != 1 || n.Season == 0 {
		return out
	}
	at := Ref{n.Season, n.Episodes[0]}
	add := func(from string, refs []Ref) {
		for i := range out {
			if slices.Equal(out[i].Refs, refs) {
				if !slices.Contains(out[i].From, from) {
					out[i].From = append(out[i].From, from)
				}
				return
			}
		}
		out = append(out, Reading{[]string{from}, false, refs})
	}
	if s.slot(at) != nil {
		add(s.by(), []Ref{at})
	}
	for _, o := range s.others {
		if h, ok := o.at[at]; ok {
			from := o.source
			if !o.aired {
				from = `"` + o.name + `"`
			}
			add(from, h.refs)
		}
	}
	return out
}
