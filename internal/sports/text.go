package sports

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

func spread(a, b string) float64 {
	x, err1 := time.Parse(time.DateOnly, a)
	y, err2 := time.Parse(time.DateOnly, b)
	if err1 != nil || err2 != nil {
		return 1e9
	}
	return y.Sub(x).Hours() / 24
}

var special = strings.NewReplacer("ø", "o", "Ø", "o", "ł", "l", "Ł", "l", "đ", "d", "Đ", "d", "ß", "ss", "æ", "ae", "Æ", "ae", "œ", "oe", "ð", "d", "þ", "th")

// fold gives plain lowercase letters: "Procházka" is "prochazka".
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(special.Replace(s)) {
		if r < 128 && r > 0 {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

var signs = regexp.MustCompile(`[\[\](){}/:,|+._\-]`)

// flat is a release name as words: "UFC.334.Gane.vs.Hokit.1080p" is "ufc 334 gane vs hokit 1080p".
func flat(s string) string {
	s = strings.NewReplacer("'", "", "’", "", "`", "").Replace(s)
	return strings.Join(strings.Fields(signs.ReplaceAllString(fold(s), " ")), " ")
}

func alnum(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

// has reports whether a phrase is in a text as words of its own.
func has(text, phrase string) bool { return at(text, phrase) >= 0 }

func at(text, phrase string) int {
	if phrase == "" {
		return -1
	}
	for from := 0; ; {
		n := strings.Index(text[from:], phrase)
		if n < 0 {
			return -1
		}
		n += from
		if end := n + len(phrase); (n == 0 || !alnum(text[n-1])) && (end == len(text) || !alnum(text[end])) {
			return n
		}
		from = n + 1
	}
}

func any(text string, phrases []string) string {
	for _, p := range phrases {
		if has(text, p) {
			return p
		}
	}
	return ""
}

func every(text string, words []string) bool {
	for _, w := range words {
		if !has(text, w) {
			return false
		}
	}
	return true
}

var (
	ymd     = regexp.MustCompile(`\b(20\d\d) (\d\d) (\d\d)\b`)
	dmy     = regexp.MustCompile(`\b(\d\d) (\d\d) (20\d\d)\b`)
	aYear   = regexp.MustCompile(`\b(20\d\d|19\d\d)\b`)
	compact = regexp.MustCompile(`\b(20\d\d)([01]\d)([0-3]\d)\b`)

	oldYMD     = regexp.MustCompile(`\b(19\d\d) (\d\d) (\d\d)\b`)
	oldDMY     = regexp.MustCompile(`\b(\d\d) (\d\d) (19\d\d)\b`)
	oldCompact = regexp.MustCompile(`\b(19\d\d)([01]\d)([0-3]\d)\b`)
)

// dates finds every date in a flat name. One with a day and month that could be either way round gives both.
func dates(text string) map[string]bool { return datesIn(text, ymd, dmy, compact) }

func datesIn(text string, ymd, dmy, compact *regexp.Regexp) map[string]bool {
	out := map[string]bool{}
	add := func(y, m, d string) {
		if _, err := time.Parse(time.DateOnly, y+"-"+m+"-"+d); err == nil {
			out[y+"-"+m+"-"+d] = true
		}
	}
	for _, m := range ymd.FindAllStringSubmatch(text, -1) {
		add(m[1], m[2], m[3])
	}
	for _, m := range compact.FindAllStringSubmatch(text, -1) {
		add(m[1], m[2], m[3])
	}
	if len(out) == 0 {
		for _, m := range dmy.FindAllStringSubmatch(text, -1) {
			add(m[3], m[2], m[1])
			add(m[3], m[1], m[2])
		}
	}
	return out
}

// Finds reports whether a name has all the words someone typed, or the start of them. Small numbers count as a whole,
// and may be in Roman numerals: "wrestlemania 3" is WrestleMania III, but not WrestleMania 13.
func Finds(name string, words []string) bool {
	have := strings.Fields(sameNumber(strings.ReplaceAll(flat(name), "#", "")))
	for _, w := range strings.Fields(strings.ReplaceAll(flat(strings.Join(words, " ")), "#", "")) {
		n := number(w)
		small := n > 0 && w[0] <= '9'
		if !slices.ContainsFunc(have, func(h string) bool {
			return n > 0 && number(h) == n || !small && (n > 0 && strings.HasPrefix(h, w) || n == 0 && strings.Contains(h, w))
		}) {
			return false
		}
	}
	return true
}

// number reads a number below 50, in digits or in Roman numerals. It's 0 for anything else.
func number(w string) int {
	if w == "x" || w == "v" || isRoman(w) {
		return arabic(w)
	}
	if n, err := strconv.Atoi(w); err == nil && len(w) < 3 && n < 50 {
		return n
	}
	return 0
}

// sameNumber adds the usual number to WrestleManias that were given another one.
func sameNumber(text string) string {
	for k, v := range map[string]string{"wrestlemania 2000": "16", "wrestlemania x seven": "17", "wrestlemania x8": "18"} {
		if has(text, k) {
			return text + " " + v
		}
	}
	return text
}

func years(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range aYear.FindAllString(text, -1) {
		out[m] = true
	}
	return out
}

// Names reports whether an event's name has all the words of someone's name, or just the last name beside a "vs".
func Names(event, who string) bool {
	text, name := flat(event), flat(who)
	if has(text, name) {
		return true
	}
	last := lastName(who)
	for _, side := range versus.Split(event, 2) { // some schedules give last names only
		words := strings.Fields(flat(side))
		if len(words) > 0 && strings.Contains(event, " vs") && (len(words) == 1 && words[0] == last || len(words) > 1 && !startsWithName(words, last) && words[len(words)-1] == last) {
			return true
		}
	}
	return false
}

// startsWithName reports whether the last name stands behind what may well be another first name.
func startsWithName(words []string, last string) bool {
	before := words[len(words)-2]
	return words[len(words)-1] == last && strings.Trim(before, "0123456789") != ""
}
