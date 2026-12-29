package release

import (
	"slices"
	"strings"
)

const otherNames = 3

// FullNames are longer names that tell a title from others called the same, best first: a search for
// "Star Trek" finds every such show, and the animated one gets lost among them.
func FullNames(title string, aliases []string) []string {
	var out []string
	seen := map[string]bool{}
	plain := func(s string) string { return strings.ToLower(Words(s)) }
	for _, a := range aliases {
		k := Key(a)
		foreign := strings.ContainsFunc(a, func(r rune) bool { return r > 127 && r != '’' && r != '–' && r != '—' })
		if !foreign && !seen[k] && plain(title) != "" && strings.HasPrefix(plain(a), plain(title)+" ") {
			seen[k] = true
			out = append(out, a)
		}
	}
	rank := func(a string) int { // releases mostly use the name that ends like this
		if strings.HasSuffix(plain(a), " series") {
			return 0
		}
		return len(a)
	}
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out[:min(len(out), 2)]
}

// OtherNames picks the names worth searching for when the title itself didn't find enough, best first.
// Sites often shorten a long title, as in "Law and Order SVU". Most other names are translations,
// which share few words with the title. A longer name isn't worth a search, as the title finds it too.
func OtherNames(title string, aliases []string) []string {
	split := func(s string) []string {
		return slices.DeleteFunc(strings.Fields(strings.ToLower(Words(s))), func(w string) bool { return slices.Contains([]string{"the", "a", "an", "and"}, w) })
	}
	mine := split(title)
	known := slices.Clone(mine)
	for from := range mine { // the initials of any words in a row
		initials := ""
		for n, w := range mine[from:] {
			if initials += string([]rune(w)[:1]); n > 0 {
				known = append(known, initials)
			}
		}
	}
	type name struct {
		text  string
		share int
	}
	var out []name
	seen := map[string]bool{"": true, Key(title): true}
	for _, a := range aliases {
		words, shared := split(a), 0
		for _, w := range words {
			if slices.Contains(known, w) {
				shared++
			}
		}
		foreign := strings.ContainsFunc(a, func(r rune) bool { return r > 127 && r != '’' && r != '–' && r != '—' })
		longer := !slices.ContainsFunc(mine, func(w string) bool { return !slices.Contains(words, w) })
		if k := Key(a); !seen[k] && !foreign && !longer && 2*shared >= len(words) && shared > 0 {
			seen[k] = true
			out = append(out, name{a, 100 * shared / len(words)})
		}
	}
	slices.SortStableFunc(out, func(a, b name) int { return b.share - a.share })
	var list []string
	for _, n := range out[:min(len(out), otherNames)] {
		list = append(list, n.text)
	}
	return list
}
