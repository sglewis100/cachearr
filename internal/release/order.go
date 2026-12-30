package release

import (
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// Sites and streaming services don't always number a season the way TMDB does. Releases that give an
// episode's title besides its number show which order they follow. With enough of them, releases from
// the same place that have numbers only can be read the same way.

var shop = re(`\b(amzn|dsnp|dsny|nf|hulu|hmax|max|atvp|pcok|pmtp|itunes|it|stan|crav|cr|roku|tubi|ip|stz|sho|bbc|red|play|vudu|pbs|cc|nick)\b`)

// origin is where a release comes from, as far as the numbering goes.
func (i Info) origin() string {
	if m := i.shop(); m != "" {
		return m
	}
	switch i.Source {
	case "Remux", "BluRay":
		return "BluRay"
	case "WEB-DL", "WEBRip":
		return "WEB"
	}
	return i.Source
}

func (i Info) shop() string { return strings.ToUpper(shop.FindString(i.tags)) }

type claim struct {
	of     string // where the release comes from
	at, is Ref    // its number, and the episode whose title it gives
	exact  bool
}

// text is what a name says between its numbers and its quality.
func (s *Series) text(name string) string {
	_, flat := tidy(name)
	own := s.own(flat)
	_, _, end := numbering(flat[own:])
	text := flat[own+end:]
	if m := firstTag.FindStringIndex(text); m != nil {
		text = text[:m[0]]
	}
	return text
}

func apart(t string) string {
	var out []string
	for _, w := range strings.Fields(Words(t)) {
		if k := Key(w); k != "" && k != "and" {
			out = append(out, k)
		}
	}
	return " " + strings.Join(out, " ") + " "
}

// mentioned finds the one episode whose title is somewhere in a text, as in "Guest Joel Grey".
func (s *Series) mentioned(text string) (Ref, bool) {
	text = apart(text)
	best, found, clash := "", Ref{}, false
	var all []string
	for _, x := range s.Slots {
		k := x.words
		if x.Season == 0 || len(k) < 7 || generic.MatchString(x.Title) || !strings.Contains(text, k) {
			continue
		}
		all = append(all, k)
		if len(k) > len(best) {
			best, found, clash = k, x.Ref, false
		} else if k == best {
			clash = true
		}
	}
	if best == "" || clash || slices.ContainsFunc(all, func(k string) bool { return !strings.Contains(best, k) }) {
		return Ref{}, false
	}
	return found, true
}

// Mentions finds the one episode whose title is somewhere in a file's name. That's only a hint, for a
// person to check.
func (s *Series) Mentions(name string) (Ref, bool) {
	_, base := tidy(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	return s.mentioned(base[s.own(base):])
}

// claims reads which number a release gives to which episode.
func (s *Series) claims(name string) (claim, bool) {
	i, n := s.parse(name)
	if len(n.Episodes) != 1 || n.Season == 0 || n.Date != "" {
		return claim{}, false
	}
	if why, _ := s.named(i, false); why != "" {
		return claim{}, false
	}
	c := claim{of: i.origin(), at: Ref{n.Season, n.Episodes[0]}}
	if c.of == "" {
		return c, false
	}
	k := titleKey(strings.Trim(s.text(name), " -."))
	var here, all []Ref
	for _, x := range s.Slots {
		if len(k) >= 4 && x.key == k && !generic.MatchString(x.Title) {
			all = append(all, x.Ref)
			if x.Season == n.Season {
				here = append(here, x.Ref)
			}
		}
	}
	switch {
	case len(here) == 1:
		c.is, c.exact = here[0], true
	case len(here) == 0 && len(all) == 1:
		c.is, c.exact = all[0], true
	case len(all) == 0:
		var ok bool
		c.is, ok = s.mentioned(s.text(name))
		return c, ok
	default:
		return c, false
	}
	return c, true
}

// Learn works out the orders in use from the names of releases. It returns the names worth keeping,
// one for each thing they show, and whether the orders are different now.
func (s *Series) Learn(names []string) (kept []string, changed bool) {
	was, before := s.orders, s.past
	s.read, s.looks = slices.Clone(names), &sync.Map{}
	s.Names, s.orders, s.steady, s.mixed, s.torn = nil, map[string]map[Ref]Ref{}, map[string]map[Ref]bool{}, map[int]bool{}, map[string]map[int]bool{}
	s.contest, s.drift = map[Ref]int{}, map[int]map[int]bool{}
	if s.Kind != "standard" {
		return nil, false
	}
	s.past = map[int]bool{}
	for _, name := range names {
		if _, n := s.parse(name); len(n.Episodes) == 1 && s.beyond(Ref{n.Season, n.Episodes[0]}) && !s.past[n.Season] {
			s.past[n.Season] = true
			kept = append(kept, name)
		}
	}
	seen := map[string]map[Ref]map[Ref]bool{}
	votes := map[int]int{} // for another order than TMDB's, minus those for the same
	active := map[int]bool{}
	for _, name := range names {
		c, ok := s.claims(name)
		if !ok {
			continue
		}
		if seen[c.of] == nil {
			seen[c.of] = map[Ref]map[Ref]bool{}
		}
		if seen[c.of][c.at] == nil {
			seen[c.of][c.at] = map[Ref]bool{}
		}
		if exact, again := seen[c.of][c.at][c.is]; !again || c.exact && !exact {
			seen[c.of][c.at][c.is] = c.exact
			if !again && !slices.Contains(kept, name) {
				kept = append(kept, name)
			}
		}
	}
	for of, all := range seen {
		for at, says := range all {
			for is, exact := range says {
				n := 1
				if at == is {
					n = -1
				}
				if votes[at.Season] += n; exact {
					s.contest[at] += n
					if is.Season == at.Season && is != at {
						if s.drift[at.Season] == nil {
							s.drift[at.Season] = map[int]bool{}
						}
						s.drift[at.Season][at.Number-is.Number] = true
					}
				}
			}
		}
		// One number is one episode, and the other way around. Where releases contradict each other, nobody knows.
		order, exact, from := map[Ref]Ref{}, map[Ref]bool{}, map[Ref][]Ref{}
		for at, says := range all {
			if len(says) > 1 {
				if s.torn[of] == nil {
					s.torn[of] = map[int]bool{}
				}
				s.torn[of][at.Season] = true
			} else {
				for is, ok := range says {
					order[at], exact[at] = is, ok
					from[is] = append(from[is], at)
				}
			}
		}
		for is, ats := range from {
			if len(ats) > 1 {
				for _, at := range ats {
					if at != is {
						delete(order, at)
					}
				}
			}
		}
		weight, moved := map[int]int{}, map[int]int{}
		s.steady[of] = map[Ref]bool{}
		for at, is := range order {
			if at == is {
				s.steady[of][at] = true
				continue
			}
			if s.slot(at) != nil {
				moved[at.Season]++
			}
			if weight[at.Season] += 2; exact[at] {
				weight[at.Season]++
			}
		}
		maps.DeleteFunc(order, func(at, _ Ref) bool { return weight[at.Season] < 6 }) // two sure ones, or three
		if len(order) > 0 {
			s.orders[of] = order
			for at := range order {
				if moved[at.Season] > 1 {
					active[at.Season] = true
				}
			}
		}
	}
	for n := range active {
		if votes[n] > 0 {
			s.mixed[n] = true
		}
	}
	s.Names = kept
	alike := func(a, b map[Ref]Ref) bool { return maps.Equal(a, b) }
	return kept, !maps.EqualFunc(was, s.orders, alike) || !maps.Equal(before, s.past)
}

// LearnAs takes over what another copy of the same show learned from the same names, if nothing it
// depends on has changed.
func (s *Series) LearnAs(o *Series, names []string) bool {
	if o == nil || o.Kind != s.Kind || o.By != s.By || o.Title != s.Title || o.Listed != s.Listed || o.Original != s.Original || o.Romaji != s.Romaji || o.Year != s.Year || !slices.Equal(o.Aliases, s.Aliases) || !slices.Equal(o.Countries, s.Countries) || !slices.Equal(o.read, names) || !reflect.DeepEqual(o.given, s.given) || o.Picked != s.Picked || !reflect.DeepEqual(o.Matched, s.Matched) || len(o.Namesakes) != len(s.Namesakes) ||
		!slices.EqualFunc(o.Slots, s.Slots, func(a, b Slot) bool { return a.Ref == b.Ref && a.Title == b.Title }) {
		return false
	}
	s.Names, s.orders, s.steady, s.mixed, s.read, s.looks, s.others, s.past, s.torn, s.contest, s.drift = o.Names, o.orders, o.steady, o.mixed, o.read, o.looks, o.others, o.past, o.torn, o.contest, o.drift
	return true
}

// Mixed reports whether most releases that name a season's episodes number them differently than TMDB.
func (s *Series) Mixed(season int) bool { return s.mixed[season] }

// Shifted reports whether other orders only count something extra before a season. A release in such an
// order has numbers past the season's last one, so a whole season without those follows TMDB.
func (s *Series) Shifted(season int) bool {
	if len(s.drift[season]) != 1 {
		return false
	}
	for by := range s.drift[season] {
		return by > 0
	}
	return false
}

// Elsewhere lists the other numbers that releases give an episode.
func (s *Series) Elsewhere(r Ref) (out []Ref) {
	for _, order := range s.orders {
		for at, is := range order {
			if is == r && at != r && !slices.Contains(out, at) {
				out = append(out, at)
			}
		}
	}
	for _, o := range s.others {
		for at, h := range o.at {
			if o.aired && h.part < 2 && h.refs[0] == r && at != r && !slices.Contains(out, at) {
				out = append(out, at)
			}
		}
	}
	slices.SortFunc(out, Ref.Compare)
	return out
}

type basis int

const (
	byNumber basis = iota
	byDoubt        // by number, though others number this season differently
	byOrder        // by the order that releases from the same place follow
	bySaid         // by its title
)

// find says which episodes a name stands for. N is what the name says itself, and at the numbers to
// go by, which can come from its folder. Refs is what those mean on TMDB.
func (s *Series) find(name, of string, n, at Numbers, refs []Ref) ([]Ref, basis) {
	if r, ok := s.anthology(name, n); ok {
		return []Ref{r}, bySaid
	}
	if refs, sure := s.byTitle(name, n, refs); sure {
		return refs, bySaid
	}
	if y, ok := s.story(name); ok && len(n.Episodes) == 1 {
		if y.part > 1 { // whatever its number is on TMDB, it isn't that one
			return nil, bySaid
		}
		return []Ref{y.Ref}, bySaid
	}
	if s.Kind != "standard" || n.Date != "" || n.Whole {
		return refs, byNumber
	}
	if out, how := s.known(name, of, n, at, refs); how != byNumber || len(s.others) == 0 || s.pack && len(n.Episodes) < 2 || len(n.Episodes) == 0 || n.Season == 0 || s.learned(n.Season, of) {
		return out, how
	}
	if len(n.Episodes) > 1 {
		if r, ok := s.span(n); ok && (len(refs) == 0 || s.past[n.Season]) {
			return []Ref{r}, byOrder
		}
		return refs, byNumber
	}
	h, ok := s.elsewhere(Ref{n.Season, n.Episodes[0]})
	switch {
	case !ok || slices.Equal(h.refs, refs):
		return refs, byNumber
	case len(refs) > 0 && !s.past[n.Season]:
		return refs, byDoubt
	case h.part > 1:
		return nil, bySaid
	}
	return h.refs, byOrder
}

// known is what named releases showed about the numbers.
func (s *Series) known(name, of string, n, at Numbers, refs []Ref) ([]Ref, basis) {
	if len(s.orders) == 0 {
		return refs, byNumber
	}
	order := s.orders[of]
	if len(at.Seasons) == 1 && len(at.Episodes) == 0 {
		in := at.Seasons[0]
		some := false
		for a, is := range order {
			if a.Season == in { // some of its episodes may be elsewhere on TMDB
				some = true
				if !slices.Contains(refs, is) {
					refs = append(refs, is)
				}
			}
		}
		refs = slices.DeleteFunc(refs, func(r Ref) bool { // and some of TMDB's in another season there
			for a, is := range order {
				if is == r && a.Season != in {
					return true
				}
			}
			return false
		})
		slices.SortFunc(refs, Ref.Compare)
		if some {
			return refs, byOrder
		}
		if s.mixed[in] {
			return refs, byDoubt
		}
		return refs, byNumber
	}
	if len(at.Episodes) == 0 || at.Season == 0 {
		return refs, byNumber
	}
	known := s.mixed[at.Season] || slices.ContainsFunc(slices.Collect(maps.Keys(order)), func(a Ref) bool { return a.Season == at.Season })
	if known && len(at.Episodes) == 1 && len(n.Episodes) == 1 {
		if r, ok := s.mentioned(s.text(name)); ok {
			return []Ref{r}, bySaid
		}
	}
	var out []Ref
	steady := true
	for _, e := range at.Episodes {
		if is, ok := order[Ref{at.Season, e}]; ok {
			out = append(out, is)
		}
		steady = steady && s.steady[of][Ref{at.Season, e}]
	}
	switch {
	case len(out) == len(at.Episodes):
		return out, byOrder
	case s.mixed[at.Season] && !steady:
		return refs, byDoubt
	}
	return refs, byNumber
}

// contested reports whether a file has only a number to go by, one that releases with titles give to
// another episode more often than to TMDB's.
func (s *Series) contested(name string, as Ref) bool {
	if len(s.contest) == 0 {
		return false
	}
	base := strings.TrimSuffix(path.Base(name), path.Ext(name))
	i, n := s.parse(base)
	if len(n.Episodes) != 1 || n.Date != "" || len(titleKey(strings.Trim(s.text(base), " -."))) >= 4 {
		return false
	}
	at := Ref{n.Season, n.Episodes[0]}
	return at == as && s.contest[at] > 0 && !s.steady[i.origin()][at]
}

// Look says which episodes a linked file holds, and whether that's only a guess.
func (s *Series) Look(name, title string) (refs []Ref, doubt bool) {
	type look struct {
		refs  []Ref
		doubt bool
	}
	key := name + "\x00" + title
	if s.looks != nil {
		if x, ok := s.looks.Load(key); ok {
			return x.(look).refs, x.(look).doubt
		}
	}
	found := s.files([]file{{Name: name, Size: 1}}, title)
	for r := range found.Files {
		refs = append(refs, r)
		doubt = doubt || found.doubts[r]
	}
	if len(refs) == 1 && !doubt {
		doubt = s.contested(name, refs[0])
	}
	if s.looks != nil {
		s.looks.Store(key, look{refs, doubt})
	}
	return refs, doubt
}
