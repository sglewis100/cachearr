package sports

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The parts of an event, and the versions of it that never stand in for it.
const (
	Whole        = "" // the event, or a card's main part where it has no parts
	Full         = "Full event"
	EarlyPrelims = "Early Prelims"
	Prelims      = "Prelims"
	MainCard     = "Main Card"
	Condensed    = "Condensed"
	Highlights   = "Highlights"
)

type kind int

const (
	aShow kind = iota // weekly, so its date tells which one it is
	aBig              // a big event, known by its name and year
	aFight
	aCard // a numbered fight card
	aGame
	aRace
	aRound // of golf
	olympic
)

// Spec is an event in the words its releases use.
type Spec struct {
	Queries []string // to search for, the best first
	Parts   []string // that it should have, in order; only Whole if it has none

	kind     kind
	event    Event
	league   League
	tags     []string
	days     map[string]bool // that a release may be dated
	near     bool            // a day more or less is fine too
	year     string
	words    []string // that its name must have
	sub      []string // of a weekly show's subtitle
	number   string
	fighters []string
	home     [2][]string // the names and abbreviations of the teams
	away     [2][]string
	session  string
	pre      bool // the event is itself a show before another one
	head     string
	old      bool // from the archives, where releases go by other names
}

var (
	fightName = regexp.MustCompile(`(?i)^(.*?)\s+(?:vs?\.?)\s+(.*?)(?:\s+(?:\d|[IV]+))?$`)
	cardName  = regexp.MustCompile(`^(\D*?)\s*#?\s*(\d{1,4})\b\s*(.*)$`)
	roman     = regexp.MustCompile(`^(?:x{0,3})(?:ix|iv|v?i{0,3})$|^xl(?:ix|iv|v?i{0,3})$`)
	dayNight  = regexp.MustCompile(`\b(?:mon|tues|wednes|thurs|fri)day night \b`)
	golfRound = regexp.MustCompile(`(?i)\b(?:r|round ?)([1-4])\b`)
	generic   = []string{"the", "a", "and", "of", "at", "in", "on", "special", "edition", "night", "show", "live", "presents", "wrestling"}
)

func isRoman(w string) bool { return w != "" && len(w) > 1 && roman.MatchString(w) }

// lastName is a fighter's last name as releases write it.
func lastName(s string) string {
	words := slices.DeleteFunc(strings.Fields(flat(s)), func(w string) bool { return w == "jr" || w == "sr" || isRoman(w) && w != "vi" })
	if len(words) == 0 {
		return ""
	}
	if raw := strings.Fields(fold(s)); len(raw) > 0 { // Billam-Smith stays whole
		if last := flat(raw[len(raw)-1]); strings.Contains(last, " ") {
			return last
		}
	}
	return words[len(words)-1]
}

func fighters(name string) []string {
	m := fightName.FindStringSubmatch(name)
	if m == nil {
		return nil
	}
	a, b := lastName(m[1]), lastName(m[2])
	if a == "" || b == "" {
		return nil
	}
	return []string{a, b}
}

// Describe turns an event into what to look for. weekly says that its program is a show.
func Describe(e Event, l League, weekly bool) *Spec {
	s := &Spec{event: e, league: l, tags: called(l), days: map[string]bool{}, Parts: []string{Whole}, old: l.Sport == "Combat" && e.Day != "" && e.Day < archives}
	if s.old && l.Name == "WWE" {
		s.tags = append(s.tags, "wwf") // its name until May 2002
	}
	name := strings.TrimSpace(hidden.ReplaceAllString(e.Name, ""))
	if e.Day != "" {
		s.days[e.Day], s.year = true, e.Day[:4]
	}
	if e.Starts > 0 {
		s.days[time.Unix(e.Starts, 0).UTC().Format(time.DateOnly)] = true
	}
	tag := strings.ToUpper(s.tags[0])
	if len(tag) > 5 {
		tag = l.Name
	}
	spaced := strings.ReplaceAll(e.Day, "-", " ")
	home, away, isGame := e.Home, e.Away, e.game()
	if !isGame && l.Sport != "Combat" {
		if x := versus.Split(name, 2); len(x) == 2 {
			home, away, isGame = x[0], x[1], true
		}
	}
	switch m := cardName.FindStringSubmatch(name); {
	case strings.HasPrefix(l.Name, "Olympics "):
		s.kind = olympic
		sport := strings.TrimPrefix(l.Name, "Olympics ")
		s.words = significant(flat(name))
		s.Queries = []string{"Olympics " + s.year + " " + sport, "Olympics " + s.year + " " + name}
	case isGame:
		s.kind = aGame
		var x [2][]string
		x[0], x[1] = team(l.Name, home)
		s.home = x
		x[0], x[1] = team(l.Name, away)
		s.away = x
		delete(s.days, "")
		if l.Sport == "Baseball" { // the same teams meet several nights running
			s.days = map[string]bool{e.Day: true}
		}
		short := func(n [2][]string) string { return n[0][len(n[0])-1] }
		s.Queries = []string{tag + " " + spaced, title(short(s.home) + " " + short(s.away) + " " + s.year)}
	case l.Sport == "Motorsport" || slices.Contains(oneGroup, l.Name):
		s.kind, s.session = aRace, sessionOf(flat(name))
		if slices.Contains(oneGroup, l.Name) {
			s.session = "race"
		}
		place := strings.TrimSpace(flat(regexp.MustCompile(`(?i)\s*grand prix\b.*$`).ReplaceAllString(sessions.ReplaceAllString(name, ""), "")))
		s.words = []string{place}
		for k, v := range places {
			if has(place, k) {
				s.words = v
			}
		}
		word := map[string]string{"race": "", "sprint": " Sprint", "qualifying": " Qualifying", "sprint qualifying": " Sprint Qualifying"}[s.session]
		if strings.HasPrefix(s.session, "practice") {
			word = " Practice"
		}
		other := tag
		if l.Name == "Formula 1" { // releases write it both ways, and many indexers want the exact words
			tag, other = "Formula1", "Formula 1"
		}
		s.Queries = []string{strings.Join(strings.Fields(tag+" "+s.year+" "+title(place)+map[bool]string{true: " Grand Prix"}[strings.Contains(strings.ToLower(name), "grand prix")]+word), " "), other + " " + s.year + " " + title(s.words[0]) + word}
	case l.Sport == "Golf":
		s.kind = aRound
		if m := golfRound.FindStringSubmatch(name); m != nil {
			s.number = m[1]
		} else if strings.Contains(strings.ToLower(name), "final round") {
			s.number = "4"
		}
		plain := golfRound.ReplaceAllString(name, "")
		s.words = significant(century.ReplaceAllString(flat(plain), ""))
		s.Queries = []string{strings.Join(strings.Fields(s.year+" "+plain), " ")}
	case m != nil && (weekly || tables[l.Name] != nil && strings.TrimSpace(m[1]) != "" && regexp.MustCompile(`#`).MatchString(name)):
		s.show(m[1], m[3], tag, spaced)
	case weekly && m == nil:
		s.show(name, "", tag, spaced)
	default:
		s.fighters = fighters(name)
		if m != nil && len(s.fighters) > 0 { // the names come after the number
			s.fighters = fighters(m[3])
		}
		switch {
		case l.Sport == "Combat" && m != nil && (len(s.fighters) == 2 || s.old && tables[l.Name] == nil && slices.Contains(s.tags, flat(m[1]))): // the first cards have no fighters in their name
			s.kind, s.number, s.head, s.near = aCard, m[2], s.untag(flat(m[1])), true
			s.Queries = []string{strings.TrimSpace(m[1]) + " " + m[2], title(strings.Join(s.fighters, " "))}
			if len(s.fighters) < 2 {
				s.Queries = []string{name, strings.TrimSpace(m[1]) + " " + m[2] + " " + s.year}
			}
			if l.Name == "UFC" {
				s.near = false
				switch { // what was shown before the main card, over the years
				case s.year != "" && s.year < "2011":
				case s.head != "" || s.year != "" && s.year < "2014":
					s.Parts = []string{Prelims, MainCard}
				default:
					s.Parts = []string{EarlyPrelims, Prelims, MainCard}
				}
			}
		case len(s.fighters) == 2:
			s.kind = aFight
			s.Queries = []string{title(strings.Join(s.fighters, " "))}
			if l.Name == "UFC" {
				s.Queries[0] = "UFC " + s.Queries[0]
				s.Parts = []string{Prelims, MainCard}
			}
		default:
			s.kind = aBig
			text := flat(name)
			s.pre = any(text, preShow) != "" // some leagues list these as events of their own
			for _, w := range significant(century.ReplaceAllString(s.untag(text), "")) {
				if isRoman(w) || s.old && l.Name == "WWE" && (w == "v" || w == "x") {
					s.number = fmt.Sprint(arabic(w))
				} else {
					s.words = append(s.words, w)
				}
			}
			if x := sameNumber(text); x != text && s.old && l.Name == "WWE" {
				s.words, s.number = []string{"wrestlemania"}, x[strings.LastIndex(x, " ")+1:]
			}
			q := name
			if !strings.HasPrefix(strings.ToLower(q), strings.ToLower(tag)) && any(text, s.tags) == "" {
				q = tag + " " + q
			}
			if !strings.Contains(q, s.year) {
				q += " " + s.year
			}
			s.Queries = []string{q}
			if l.Name == "WWE" && s.old {
				s.Queries = s.older(name, q)
			}
		}
	}
	return s
}

const (
	archives = "2016"       // events before this may match by the names and numbers of old releases, later ones never do
	wwf      = "2002-05-06" // when it became WWE
)

// Events that nobody else has, so a release may leave out whose they are.
var unmistakable = []string{"wrestlemania", "summerslam", "survivor series"}

// older gives the searches for a big event from before 2016, whose releases go by several names.
func (s *Spec) older(name, usual string) []string {
	text := flat(name)
	n := number(s.number)
	for _, w := range s.words {
		if n == 0 {
			n = number(w)
		}
	}
	switch {
	case has(text, "wrestlemania") && n > 0:
		return []string{fmt.Sprintf("WrestleMania %d %s", n, s.year), "WrestleMania " + strings.ToUpper(numeral(n)) + " " + s.year}
	case any(text, unmistakable) != "":
		return []string{strings.TrimSpace(strings.ReplaceAll(name, s.year, "")) + " " + s.year}
	case s.event.Day < wwf:
		return []string{usual, strings.Replace(usual, "WWE ", "WWF ", 1)}
	}
	return []string{usual}
}

// show describes one of a weekly show.
func (s *Spec) show(name, subtitle, tag, day string) {
	s.kind = aShow
	head := dayNight.ReplaceAllString(s.untag(flat(name)), "")
	s.words = strings.Fields(head)
	if len(s.words) == 0 {
		s.words = strings.Fields(flat(name))
	}
	for _, w := range strings.Fields(flat(subtitle)) {
		if len(w) > 3 && !slices.Contains(generic, w) {
			s.sub = append(s.sub, w)
		}
	}
	if s.league.Name == "WWE" && s.old && s.event.Day < wwf {
		tag = "WWF"
	}
	s.Queries = []string{tag + " " + title(strings.Join(s.words, " ")) + " " + day}
}

func numeral(n int) (out string) {
	for _, x := range []struct {
		n int
		s string
	}{{40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
		for ; n >= x.n; n -= x.n {
			out += x.s
		}
	}
	return
}

func title(s string) string {
	words := strings.Fields(s)
	for n, w := range words {
		words[n] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// untag drops the league's name from the start.
func (s *Spec) untag(text string) string {
	for _, t := range s.tags {
		if rest, ok := strings.CutPrefix(text+" ", t+" "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return text
}

func significant(text string) (out []string) {
	for _, w := range strings.Fields(text) {
		if !slices.Contains(generic[:7], w) && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return
}

func arabic(s string) (n int) {
	v := map[byte]int{'i': 1, 'v': 5, 'x': 10, 'l': 50}
	for i := range len(s) {
		if i+1 < len(s) && v[s[i]] < v[s[i+1]] {
			n -= v[s[i]]
		} else {
			n += v[s[i]]
		}
	}
	return
}

var (
	cyrillic = regexp.MustCompile(`[Ѐ-ӿ]`)
	// Never the event itself.
	never     = []string{"embedded", "vlog", "weigh in", "weigh ins", "weighin", "weighins", "press conference", "media day", "main event only", "preview", "promo", "trailer", "extras", "open workouts", "face offs", "faceoffs", "behind the scenes", "sample", "roundtable", "podcast"}
	languages = []string{"latino", "spanish", "espanol", "castellano", "portuguese", "brazilian", "rus", "russian", "ru", "french", "vf", "vostfr", "german", "deutsch", "italian", "ita", "polish", "czech", "turkish", "arabic", "hindi", "1tv", "channel one"}
	aboutIt   = []string{"rivals", "documentary", "docuseries", "docu", "all access", "road to", "fight camp", "gloves are off", "face off", "the build up", "the story of", "making of", "inside story", "full circle", "tale of the tape", "press tour"}
	preShow   = []string{"countdown", "kickoff", "kick off", "buy in", "zero hour", "pre show", "preshow", "countdown to"}
	postShow  = []string{"post show", "postshow", "post fight", "post event", "post match", "post game", "postgame"}
	raceExtra = []string{"analysis", "show", "notebook", "teds", "kids", "f1kids", "academy", "startline", "finishline", "turg", "turlari", "yaris", "ozetler", "paddock", "press", "parade", "documentary", "formula 2", "formula 3", "formula2", "formula3", "f2", "f3", "porsche", "onboard", "onboards", "pit lane", "driver tracker", "testing", "warm up"}
	gameExtra = []string{"shorts", "game review", "1st half", "first half", "2nd half", "second half", "radio", "all 22", "coaches film", "tonight", "pregame", "pre game", "postgame", "post game", "pre match", "post match", "u18", "u19", "u21", "u23", "diema"}
	short     = []string{"highlights", "highlight", "extended highlights", "recap", "recaps", "best of", "samenvatting"}
	condensed = []string{"condensed", "condensed game", "cg", "mini match", "game in 40", "in 40"}
	bundled   = regexp.MustCompile(`\+\s*(?:countdown|kick ?off|buy ?in|zero hour|pre ?show)`)
	live      = regexp.MustCompile(`\blive (?:match )?highlights\b`)
	roundUp   = regexp.MustCompile(`\b(?:all games|week \d+|round \d+|matchday \d+|goals of|top \d+)\b`)

	// Formula 1: words in the schedule's name, and what releases call the place.
	places = map[string][]string{"abu dhabi": {"abu dhabi"}, "australian": {"australia", "australian", "melbourne"}, "austrian": {"austria", "austrian"}, "azerbaijan": {"azerbaijan", "baku"},
		"bahrain": {"bahrain"}, "barcelona": {"barcelona", "catalunya"}, "belgian": {"belgium", "belgian"}, "british": {"great britain", "british", "silverstone"}, "canadian": {"canada", "canadian"},
		"chinese": {"china", "chinese"}, "dutch": {"netherlands", "dutch"}, "emilia": {"emilia romagna", "imola"}, "hungarian": {"hungary", "hungarian"}, "italian": {"italy", "italian", "monza"},
		"japanese": {"japan", "japanese"}, "las vegas": {"las vegas"}, "mexico": {"mexico"}, "miami": {"miami"}, "monaco": {"monaco"}, "qatar": {"qatar"}, "saudi": {"saudi arabia", "saudi arabian"},
		"singapore": {"singapore"}, "spanish": {"spain", "spanish", "madrid"}, "sao paulo": {"brazil", "sao paulo", "brazilian"}, "united states": {"united states", "austin", "cota", "usa"}}
	practiceNo = regexp.MustCompile(`\b(?:practice|fp|free practice) ?(one|two|three|1|2|3)\b`)
	beforeGP   = regexp.MustCompile(`\b[a-z]+ (grand prix|gp)\b`)
	afterRound = regexp.MustCompile(`\b(?:round ?|r)\d+ (spain|italy|[a-z]+)\b`)
	pair       = regexp.MustCompile(`\b([a-z]{2,3}) ?(?:@|at|vs?) ?([a-z]{2,3})\b`)
)

func sessionOf(text string) string {
	sprint := has(text, "sprint")
	switch {
	case any(text, []string{"qualifying", "shootout", "quali"}) != "":
		if sprint {
			return "sprint qualifying"
		}
		return "qualifying"
	case sprint:
		return "sprint"
	}
	if m := practiceNo.FindStringSubmatch(text); m != nil {
		return "practice " + strings.NewReplacer("one", "1", "two", "2", "three", "3").Replace(m[1])
	}
	if any(text, []string{"practice", "testing", "shakedown", "warm up", "warmup"}) != "" {
		return "practice"
	}
	return "race"
}

// Match says which part of the event a release is, or why it isn't one.
func (s *Spec) Match(name string) (part, why string) {
	raw := name
	text := flat(name)
	if cyrillic.MatchString(raw) {
		return "", "The name is in another language."
	}
	version := Whole
	if s.kind != olympic {
		if live.MatchString(text) {
			return "", "It's a broadcast that jumps between games."
		}
		if w := any(text, short); w != "" {
			if roundUp.MatchString(text) && s.kind != aShow {
				return "", "It's a roundup of several events."
			}
			version = Highlights
		} else if w := any(text, condensed); w != "" && s.kind == aGame {
			version = Condensed
		}
		for _, w := range append(slices.Clone(short), condensed...) {
			for version != Whole && has(text, w) {
				n := at(text, w)
				text = strings.Join(strings.Fields(text[:n]+" "+text[n+len(w):]), " ")
			}
		}
	}
	spoken := text
	if s.kind == aRace { // "Spanish Grand Prix" is a place, not a language
		spoken = afterRound.ReplaceAllString(beforeGP.ReplaceAllString(text, "$1"), "")
	}
	if w := any(text, never); w != "" && !has(flat(s.event.Name), w) {
		return "", fmt.Sprintf("It's an extra, not the event (%s).", w)
	}
	if s.kind != aGame && s.kind != olympic && version == Whole && has(text, "full match") {
		return "", "It's one match, not the event."
	}
	if w := any(spoken, languages); w != "" && !has(text, "multi") {
		return "", fmt.Sprintf("The audio is in another language (%s).", w)
	}
	switch s.kind {
	case aShow:
		why = s.matchShow(text)
	case aBig:
		why = s.matchBig(text, fold(raw))
	case aFight:
		part, why = s.matchFight(text)
	case aCard:
		part, why = s.matchCard(text)
	case aGame:
		why = s.matchGame(text, strings.NewReplacer(".", " ", "_", " ").Replace(fold(raw)))
	case aRace:
		why = s.matchRace(text)
	case aRound:
		why = s.matchRound(text)
	case olympic:
		return s.matchOlympic(name, text)
	}
	if why != "" {
		return "", why
	}
	if version != Whole {
		return version, ""
	}
	return part, ""
}

func list(m map[string]bool) string { return strings.Join(slices.Sorted(maps.Keys(m)), " or ") }

// dates finds the dates in a name, for the archives also those of the last century.
func (s *Spec) dates(text string) map[string]bool {
	got := dates(text)
	if s.old && len(got) == 0 {
		got = datesIn(text, oldYMD, oldDMY, oldCompact)
	}
	return got
}

// wrongDay says so if the name has dates, and none of them fits.
func (s *Spec) wrongDay(text string) string {
	got := s.dates(text)
	if len(got) == 0 || s.dated(got) {
		return ""
	}
	return "It has another date (" + list(got) + ")."
}

func (s *Spec) dated(got map[string]bool) bool {
	for d := range got {
		if s.days[d] || s.near && (spread(s.event.Day, d) == 1 || spread(d, s.event.Day) == 1) {
			return true
		}
	}
	return false
}

func (s *Spec) wrongYear(text string) string {
	if got := years(text); len(got) > 0 && !got[s.year] {
		return "It's from another year (" + list(got) + ")."
	}
	return ""
}

func (s *Spec) matchShow(text string) string {
	if any(text, s.tags) == "" {
		return "It isn't " + s.league.Name + "."
	}
	if !every(text, s.words) && !(len(s.sub) > 1 && every(text, s.sub)) {
		return "It's another show."
	}
	if slices.Equal(s.words, []string{"raw"}) && has(text, "raw talk") {
		return "It's Raw Talk, not Raw."
	}
	got := s.dates(text)
	if len(got) == 0 {
		return "The name has no date, so it could be any week."
	}
	if !s.dated(got) {
		return "It has another date (" + list(got) + ")."
	}
	if any(text, preShow) != "" || any(text, postShow) != "" {
		return "It's a show before or after this one."
	}
	return ""
}

func (s *Spec) hasWord(text, w string) bool {
	switch w {
	case "saturday":
		return any(text, []string{w, "night 1", "night one", "day 1", "part 1"}) != ""
	case "sunday":
		return any(text, []string{w, "night 2", "night two", "day 2", "part 2"}) != ""
	}
	n := number(w)
	return has(text, w) || s.old && n > 0 && w[0] <= '9' && hasNumeral(text, n)
}

func hasNumeral(text string, n int) bool {
	return slices.ContainsFunc(strings.Fields(text), func(w string) bool { return isRoman(w) && arabic(w) == n })
}

func (s *Spec) matchBig(text, raw string) string {
	if s.old && s.league.Name == "WWE" {
		text = sameNumber(text)
	}
	if any(text, s.tags) == "" && (!s.old || s.league.Name != "WWE" || any(text, unmistakable) == "") {
		return "It isn't " + s.league.Name + "."
	}
	for _, w := range s.words {
		if !s.hasWord(text, w) {
			return "It's another event."
		}
	}
	others := []string{"tailgate", "backlash", "nxt"}
	if s.old {
		others = append(others, "marquee matches", "all access", "wwe 24")
	}
	for _, w := range others { // names that go with another event's
		if has(text, w) && !has(flat(s.event.Name), w) && !has(flat(s.league.Name), w) {
			return "It's another event (" + w + ")."
		}
	}
	for _, d := range []string{"saturday", "sunday"} { // one night of two
		if other := map[string]string{"saturday": "sunday", "sunday": "saturday"}[d]; slices.Contains(s.words, d) && s.hasWord(text, other) && !has(text, d) {
			return "It's the other night."
		}
	}
	if why := s.wrongDay(text); why != "" {
		return why
	}
	if why := s.wrongYear(text); why != "" {
		return why
	}
	if s.number != "" {
		for _, w := range strings.Fields(text) {
			if isRoman(w) && fmt.Sprint(arabic(w)) != s.number {
				return "It has another number (" + strings.ToUpper(w) + ")."
			}
		}
	}
	digits := slices.ContainsFunc(s.words, func(w string) bool { return strings.Trim(w, "0123456789") == "" }) || s.number != "" && (has(text, s.number) || s.old && hasNumeral(text, number(s.number)))
	if len(years(text)) == 0 && !digits {
		return "The name has no year, so it could be any of them."
	}
	if any(text, postShow) != "" {
		return "It's the show after the event."
	}
	if before := any(text, preShow) != ""; s.pre && !before {
		return "It's the event, not the show before it."
	} else if before && !s.pre && !bundled.MatchString(strings.ReplaceAll(raw, ".", " ")) {
		return "It's the show before the event."
	}
	return ""
}

// cardPart reads which part of a fight card a name says it is.
func (s *Spec) cardPart(text string) (string, string) {
	pre, main, full := any(text, []string{"prelims", "prelim", "undercard"}) != "", has(text, "main card"), has(text, "full event") || has(text, "full card") || has(text, "complete event")
	if len(s.Parts) < 2 {
		if pre && !main && !full {
			return "", "It's only the fights before the main card."
		}
		return Whole, ""
	}
	switch {
	case full || pre && main:
		return Full, ""
	case has(text, "early prelims") || has(text, "early prelim"):
		if !slices.Contains(s.Parts, EarlyPrelims) {
			return "", "Fight Nights have no early prelims."
		}
		return EarlyPrelims, ""
	case pre:
		return Prelims, ""
	}
	return MainCard, "" // no label means the main card
}

func (s *Spec) matchCard(text string) (string, string) {
	named := len(s.fighters) > 0 && every(text, s.fighters)
	head := s.head
	if head != "" && s.league.Name != "" && any(text, s.tags) == "" && !named {
		return "", "It isn't " + s.league.Name + "."
	}
	fightNight := has(text, "fight night")
	if s.league.Name == "UFC" {
		if !has(text, "ufc") {
			return "", "It isn't UFC."
		}
		if head == "" && (fightNight || has(text, "contender series")) {
			return "", "It's a Fight Night, not UFC " + s.number + "."
		}
	}
	// The number after the name: "ufc 334", "fight night 294".
	lead := s.tags
	if head != "" {
		lead = []string{head}
	}
	numbered := false
	for _, t := range lead {
		if n := at(text, t); n >= 0 {
			next := strings.Fields(text[n+len(t):])
			if len(next) > 0 && len(next[0]) <= 4 && strings.Trim(next[0], "0123456789") == "" && !(len(next[0]) == 4 && next[0][:2] == "20") && !(len(next) > 2 && len(next[2]) == 4 && next[2][:2] == "20" && len(next[0]) == 2) {
				if next[0] != s.number && (!s.old || strings.TrimLeft(next[0], "0") != s.number) {
					return "", "It's another event (" + strings.ToUpper(t) + " " + next[0] + ")."
				}
				numbered = true
				if s.old && len(next) > 1 && len(next[1]) < 4 && strings.Trim(next[1], "0123456789") == "" && !(len(next) > 3 && len(next[3]) == 4 && strings.Trim(next[3], "0123456789") == "") {
					return "", "It's a pack of several events."
				}
			}
		}
	}
	if head != "" && !numbered && !named {
		return "", "It's another event."
	}
	if !numbered && !named {
		return "", "It's another event."
	}
	if any(text, preShow) != "" || any(text, postShow) != "" {
		return "", "It's a show before or after the fights."
	}
	if why := s.wrongDay(text); why != "" {
		return "", why
	}
	if why := s.wrongYear(text); why != "" {
		return "", why
	}
	return s.cardPart(text)
}

func (s *Spec) matchFight(text string) (string, string) {
	if !every(text, s.fighters) {
		return "", "It's another fight."
	}
	if why := s.wrongDay(text); why != "" {
		return "", why
	}
	if why := s.wrongYear(text); why != "" {
		return "", why
	}
	if w := any(text, aboutIt); w != "" && !has(flat(s.event.Name), w) {
		return "", "It's a program about the fight, not the fight (" + w + ")."
	}
	if any(text, preShow) != "" || any(text, postShow) != "" {
		return "", "It's a show before or after the fight."
	}
	if has(text, "music") || has(text, "album") {
		return "", "It isn't a fight."
	}
	return s.cardPart(text)
}

func (s *Spec) matchGame(text, raw string) string {
	tagged := any(text, s.tags) != ""
	full := any(text, s.home[0][:1]) != "" && any(text, s.away[0][:1]) != ""
	names := any(text, s.home[0]) != "" && any(text, s.away[0]) != ""
	if !full && !(tagged && names) {
		short := false
		for _, m := range pair.FindAllStringSubmatch(raw, -1) {
			short = short || slices.Contains(s.home[1], m[1]) && slices.Contains(s.away[1], m[2]) || slices.Contains(s.away[1], m[1]) && slices.Contains(s.home[1], m[2])
		}
		if !tagged {
			return "It isn't " + s.league.Name + "."
		}
		if !short {
			return "These are other teams."
		}
	}
	if w := any(text, gameExtra); w != "" {
		return "It isn't the whole game (" + w + ")."
	}
	women := strings.Contains(strings.ToLower(s.league.Name), "women") || strings.HasPrefix(s.league.Name, "WNBA") || strings.HasPrefix(s.league.Name, "NWSL")
	if w := any(text, []string{"women", "womens", "wsl", "ladies"}); w != "" && !women && !strings.Contains(flat(s.event.Name), "women") {
		return "It's the women's game."
	}
	got := s.dates(text)
	if len(got) == 0 {
		return "The name has no date, so it could be another game of these teams."
	}
	if !s.dated(got) {
		return "It has another date (" + list(got) + ")."
	}
	return ""
}

func (s *Spec) matchRace(text string) string {
	if any(text, s.tags) == "" {
		return "It isn't " + s.league.Name + "."
	}
	if got := years(text); !got[s.year] {
		return "It isn't from the " + s.year + " season."
	}
	for _, w := range raceExtra {
		if has(text, w) && !has(flat(s.event.Name), w) && !(w == "show" && has(text, "sprint")) {
			return "It's an extra (" + w + ")."
		}
	}
	found := any(text, s.words) != ""
	if !found && s.league.Name != "Formula 1" {
		words := significant(s.words[0])
		found = len(words) > 1 && every(text, words)
	}
	if !found || s.words[0] == "united states" && any(text, []string{"las vegas", "miami"}) != "" || s.words[0] == "spain" && has(text, "barcelona") {
		return "It's another race."
	}
	if got := sessionOf(text); got != s.session {
		return "It's another session (" + got + ")."
	}
	return s.wrongDay(text)
}

func (s *Spec) matchRound(text string) string {
	if !every(text, s.words) {
		return "It's another tournament."
	}
	if got := years(text); !got[s.year] {
		return "It isn't from " + s.year + "."
	}
	if s.number != "" && len(dates(text)) == 0 {
		m := golfRound.FindStringSubmatch(text)
		switch {
		case m != nil && m[1] != s.number:
			return "It's round " + m[1] + "."
		case m == nil && !(s.number == "4" && has(text, "final round")):
			return "The name doesn't say which round it is."
		}
	}
	return s.wrongDay(text)
}

// Feed says whose broadcast of a game a release is: "home", "away", "national", or "" if its name doesn't say.
func (s *Spec) Feed(name string) string {
	if s.kind != aGame {
		return ""
	}
	text := flat(name)
	of := func(t [2][]string, side string) bool {
		for _, w := range append(slices.Clone(t[0]), t[1]...) {
			if any(text, []string{w + " feed", w + " broadcast", w + " tv feed", "feed " + w}) != "" {
				return true
			}
		}
		return any(text, []string{side + " feed", side + " broadcast", "feed " + side, side + " tv"}) != ""
	}
	switch {
	case of(s.home, "home"):
		return "home"
	case of(s.away, "away"):
		return "away"
	case any(text, []string{"national feed", "national broadcast", "espn", "fox", "fs1", "tbs", "tnt", "abc", "nbc", "cbs", "peacock", "amzn", "prime video", "appletv", "apple tv", "nbatv", "mlbn", "nfln", "nhln"}) != "":
		return "national"
	}
	return ""
}
