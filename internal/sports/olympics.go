package sports

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// OlympicSport is something to subscribe to: a sport of the Games, the ceremonies, or whole days.
type OlympicSport struct {
	Key     string         `json:"key"`
	Season  string         `json:"season"` // summer or winter
	Sport   string         `json:"sport"`
	Name    string         `json:"name"`
	Note    string         `json:"note"`
	Games   map[string]int `json:"games"`
	Leagues []string       `json:"-"` // where Sportarr has it
	Mixed   bool           `json:"mixed"`
	Only    string         `json:"only"` // men, women, mixed, or none where that makes no difference
}

const (
	OlympicDays    = "Whole-day coverage"
	OlympicNightly = "Daily highlights"
	OlympicOpening = "Opening and closing ceremonies"
)

func Olympics() []OlympicSport { return olympics }

// OlympicGames are the Games a schedule can be read for: when they start and end, qualifying days included.
var OlympicGames = map[string][4]string{"2024": {"Paris 2024", "summer", "2024-07-24", "2024-08-11"}, "2026": {"Milan Cortina 2026", "winter", "2026-02-04", "2026-02-22"},
	"2028": {"LA 2028", "summer", "2028-07-10", "2028-07-30"}, "2030": {"French Alps 2030", "winter", "2030-01-30", "2030-02-17"}, "2032": {"Brisbane 2032", "summer", "2032-07-21", "2032-08-08"}}

var (
	olderGames = map[int]string{2004: "Athens 2004", 2006: "Turin 2006", 2008: "Beijing 2008", 2010: "Vancouver 2010", 2012: "London 2012", 2014: "Sochi 2014", 2016: "Rio 2016", 2018: "PyeongChang 2018", 2020: "Tokyo 2020", 2022: "Beijing 2022"}
	hosts      = []struct {
		name string
		year int
	}{{"rio", 2016}, {"sochi", 2014}, {"pyeongchang", 2018}, {"vancouver", 2010}, {"athens", 2004}, {"paris", 2024}, {"tokyo", 2020}, {"beijing", 2022}, {"los angeles", 2028}, {"milan", 2026}, {"milano", 2026}, {"cortina", 2026}, {"brisbane", 2032}, {"french alps", 2030}, {"alpes", 2030}}
	seasonOf = map[int]string{2004: "summer", 2006: "winter", 2008: "summer", 2010: "winter", 2012: "summer", 2014: "winter", 2016: "summer", 2018: "winter", 2020: "summer", 2021: "summer", 2022: "winter", 2024: "summer", 2026: "winter", 2028: "summer", 2030: "winter", 2032: "summer"}

	previewToo  = regexp.MustCompile(`(?i)\+ ?preview\b`)
	looksCoded  = regexp.MustCompile(`(?i)\d{3,4}[pi]\b|web|hdtv|xvid|x26[45]`)
	groupName   = regexp.MustCompile(`-[A-Za-z0-9]+(\s*[\[(][^\])]*[\])])?(\.(mkv|mp4|ts))?$`)
	gamesNumber = regexp.MustCompile(`(?i)(olympics?)(\d)`)
	olySigns    = regexp.MustCompile(`[._\[\]()+]`)
	saysGames   = regexp.MustCompile(`(?i)\bolympics?\b|\bla ?28\b|\bcortina 2026\b|\b(french alps|alpes) 2030\b`)
	la28        = regexp.MustCompile(`(?i)\bla ?28\b`)
	olyYear     = regexp.MustCompile(`\b(20[0-3]\d)\b`)
	notGames    = regexp.MustCompile(`(?i)\b(flac|mp3|soundtrack|music|kbps|srpx|concert|warm[ -]?up|the tape|live @|paralympics?|special olympics|youth olympics?|trials?|qualifiers?|qualifying (tournament|event)|pre[ -]?olympic|road to|mario|sonic|video ?game|repack-\w+|documentary|the movie|preview|news|podcast|interview|torch|bid)\b`)
	timeTrial   = regexp.MustCompile(`(?i)\btime trials?\b`)
	olyShort    = regexp.MustCompile(`(?i)\b(samenvatting|reviews?|tonight at the games|a day at the|highlights?|recap|best of|condensed|top \d+)\b`)
	olyDay      = regexp.MustCompile(`(?i)\bday ?(\d+)\b`)
	olyPart     = regexp.MustCompile(`(?i)\bpart ?(\d+)\b`)
	coverage    = regexp.MustCompile(`(?i)live coverage|primetime`)
	songs       = regexp.MustCompile(`(?i)^[a-z][\w, ]*?-.*ceremony|\blive @|\bpop, rap`)
	notSongs    = regexp.MustCompile(`(?i)^(paris|tokyo|milan|olympic|winter|summer|beijing|rio|london|the |cctv)`)
	stageNames  = []string{"Heats and qualification", "Quarterfinal", "Semifinal", "Bronze medal match", "Final"}
	stageRules  = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(?:heats?|qualification|prelim\w*|round of \d+|group|pool|round robin|round \d)\b`),
		regexp.MustCompile(`(?i)\b(?:quarter[ -]?finals?|1/4 finals?)\b`),
		regexp.MustCompile(`(?i)\b(?:semi[ -]?finals?|1/2 finals?)\b`),
		regexp.MustCompile(`(?i)\b(?:bronze( medal)?|3rd place)\b`),
		regexp.MustCompile(`(?i)\b(?:finals?|gold( medal)?|medal (match|event|race))\b`),
	}
	notFinal = regexp.MustCompile(`(?i)(semi[ -]|quarter[ -]|1/\d+ |bronze )$`)
	women    = regexp.MustCompile(`(?i)\b(wom[ae]ns?|ladies)\b`)
	men      = regexp.MustCompile(`(?i)\bm[ae]ns?\b`)
	mixed    = regexp.MustCompile(`(?i)\bmixed\b`)

	olyRules = func() map[string]*regexp.Regexp {
		out := map[string]*regexp.Regexp{}
		for k, w := range olympicWords {
			out[k] = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])(` + w + `)(?:[^\pL\pN_]|$)`)
		}
		return out
	}()
)

// OlympicRelease is what a name says about a release from the Games.
type OlympicRelease struct {
	Key, Sport, Games string
	Year              int
	Stages            []string
	Who               string // Men, Women, Mixed, Men and women, or ""
	Highlights        bool
	Day, Part         int // of whole-day coverage, 0 if it isn't named
}

func find(r *regexp.Regexp, t string) (out [][2]int) {
	for from := 0; from <= len(t); {
		m := r.FindStringSubmatchIndex(t[from:])
		if m == nil {
			break
		}
		out = append(out, [2]int{from + m[2], from + m[3]})
		from += max(m[3], m[2]+1)
	}
	return
}

// Olympic says what an Olympic release is, or why it isn't one. Only the name counts, so it says no rather than guess.
func Olympic(name string) (*OlympicRelease, string) {
	t := strings.TrimSpace(previewToo.ReplaceAllString(name, ""))
	if looksCoded.MatchString(t) { // the group's name says nothing: one is called OLYMPIC
		t = groupName.ReplaceAllString(t, "")
	}
	t = gamesNumber.ReplaceAllString(t, "$1 $2")
	t = strings.NewReplacer("'", "", "’", "").Replace(strings.Join(strings.Fields(olySigns.ReplaceAllString(t, " ")), " "))
	if !saysGames.MatchString(t) {
		return nil, "The name doesn't say Olympics."
	}
	if bad := notGames.FindString(timeTrial.ReplaceAllString(t, "")); bad != "" {
		return nil, fmt.Sprintf("“%s” means it isn't an event of the Games.", bad)
	}
	year, years := 0, olyYear.FindAllString(t, -1)
	for _, y := range years {
		if n, _ := strconv.Atoi(y); year == 0 && seasonOf[n] != "" {
			year = n
		}
	}
	if year == 0 && la28.MatchString(t) {
		year = 2028
	}
	if len(years) > 0 && year == 0 {
		return nil, "There were no Games in " + years[0] + "."
	}
	low := strings.ToLower(t)
	for _, h := range hosts {
		if year == 0 && has(low, h.name) {
			year = h.year
		}
	}
	if year == 0 {
		return nil, "The name has no year, so it could be from any Games."
	}
	season := seasonOf[year]
	if year == 2021 {
		year = 2020
	}
	type hit struct {
		from, to int
		sport    *OlympicSport
	}
	var found, keep []hit
	for n := range olympics {
		if r := &olympics[n]; r.Season == season && olyRules[r.Key] != nil {
			for _, m := range find(olyRules[r.Key], t) {
				found = append(found, hit{m[0], m[1], r})
			}
		}
	}
	for _, f := range found { // "table tennis" beats the "tennis" inside it
		if !slices.ContainsFunc(found, func(g hit) bool {
			return g.sport != f.sport && g.from <= f.from && g.to >= f.to && g.to-g.from > f.to-f.from
		}) {
			keep = append(keep, f)
		}
	}
	var names []string
	for _, f := range keep {
		if !slices.Contains(names, f.sport.Name) {
			names = append(names, f.sport.Name)
		}
	}
	all := slices.Clone(names)
	names = slices.DeleteFunc(names, func(n string) bool {
		return slices.ContainsFunc(broader[n], func(x string) bool { return slices.Contains(all, x) })
	})
	if len(names) > 1 { // the name of a sport beats a word for one of its events: "Triathlon ... Marathon"
		var said []string
		for _, n := range names {
			if slices.ContainsFunc(keep, func(f hit) bool {
				return f.sport.Name == n && slices.ContainsFunc(sportWords[n], func(w string) bool { return strings.Contains(strings.ToLower(t[f.from:f.to]), w) })
			}) {
				said = append(said, n)
			}
		}
		if len(said) > 0 {
			names = said
		}
	}
	out := &OlympicRelease{Year: year, Games: olderGames[year], Highlights: olyShort.MatchString(t)}
	if g, ok := OlympicGames[fmt.Sprint(year)]; ok {
		out.Games = g[0]
	}
	if m := olyDay.FindStringSubmatch(t); m != nil {
		out.Day, _ = strconv.Atoi(m[1])
	}
	if m := olyPart.FindStringSubmatch(t); m != nil {
		out.Part, _ = strconv.Atoi(m[1])
	}
	if len(names) == 0 && (out.Highlights || coverage.MatchString(t)) {
		if out.Sport = OlympicDays; out.Highlights {
			out.Sport = OlympicNightly
		}
		out.Key = season + ":" + out.Sport
		return out, ""
	}
	if len(names) == 0 {
		return nil, "The name has no sport. It may be a whole day of mixed coverage."
	}
	if slices.Equal(names, []string{OlympicOpening}) && songs.MatchString(t) && !notSongs.MatchString(t) {
		return nil, "It looks like a song or concert from the ceremony."
	}
	if len(names) > 1 {
		return nil, "More than one sport fits: " + strings.Join(names, ", ") + "."
	}
	out.Sport, out.Key = names[0], season+":"+names[0]
	if n := slices.IndexFunc(olympics, func(r OlympicSport) bool { return r.Key == out.Key }); n >= 0 {
		if v, ok := olympics[n].Games[fmt.Sprint(year)]; ok && v == 0 {
			return nil, names[0] + " isn't on the " + out.Games + " program."
		}
	}
	for n, r := range stageRules {
		for _, m := range find(regexp.MustCompile(`(`+r.String()+`)`), t) {
			if n < len(stageRules)-1 || !notFinal.MatchString(t[:m[0]]) {
				out.Stages = append(out.Stages, stageNames[n])
				break
			}
		}
	}
	w := women.MatchString(t)
	switch m := men.MatchString(t); {
	case mixed.MatchString(t):
		out.Who = "Mixed"
	case w && m:
		out.Who = "Men and women"
	case w:
		out.Who = "Women"
	case m:
		out.Who = "Men"
	}
	return out, ""
}

func (s *Spec) matchOlympic(name, text string) (string, string) {
	r, why := Olympic(name)
	if why != "" {
		return "", why
	}
	key := ""
	for _, o := range olympics {
		for _, id := range o.Leagues {
			if id == s.league.Country { // the league's id, set by DescribeOlympic
				key = o.Key
			}
		}
	}
	if r.Key != key {
		return "", "It's another sport (" + r.Sport + ")."
	}
	if fmt.Sprint(r.Year) != s.year && !(r.Year == 2020 && s.year == "2021") {
		return "", "It's from " + r.Games + "."
	}
	if why := s.wrongDay(text); why != "" {
		return "", why
	}
	mine := OlympicWho(s.event.Name, r.Sport)
	if r.Who != "" && r.Who != "Men and women" && strings.ToLower(r.Who) != mine {
		return "", "It's the " + strings.ToLower(r.Who) + "'s event."
	}
	if s.event.game() {
		if !every(text, []string{flat(s.event.Home)}) || !every(text, []string{flat(s.event.Away)}) {
			return "", "These are other teams."
		}
	} else {
		for _, w := range s.words {
			if !slices.Contains([]string{"men", "mens", "women", "womens", "mixed", "final", "finals", "race"}, w) && !has(text, w) {
				return "", "It's another event."
			}
		}
		final := has(flat(s.event.Name), "final")
		if final && len(r.Stages) > 0 && !slices.Contains(r.Stages, "Final") {
			return "", "It's another stage (" + strings.ToLower(strings.Join(r.Stages, ", ")) + ")."
		}
		if !final && len(r.Stages) == 1 && r.Stages[0] == "Final" {
			return "", "It's the final."
		}
	}
	if r.Highlights {
		return Highlights, ""
	}
	return Whole, ""
}

// DescribeOlympic is Describe for an event of the Games. id is Sportarr's league.
func DescribeOlympic(e Event, id, sport string) *Spec {
	return Describe(e, League{Name: "Olympics " + sport, Sport: "Olympics", Country: id}, false)
}

var teamEvent = regexp.MustCompile(`(?i)^team |pair skating|ice dance`)
var onlyWomen = regexp.MustCompile(`\b([Ww]om[ae]ns?|W)\b`)

// OlympicWho says whose event it is: men, women or mixed.
func OlympicWho(name, sport string) string {
	only := ""
	if n := slices.IndexFunc(olympics, func(r OlympicSport) bool { return r.Name == sport }); n >= 0 {
		only = olympics[n].Only
	}
	switch {
	case mixed.MatchString(name) || sport == "Equestrian" || slices.Contains([]string{"Luge", "Figure skating", "Artistic swimming"}, sport) && teamEvent.MatchString(name):
		return "mixed"
	case onlyWomen.MatchString(name) || only == "women":
		return "women"
	}
	return "men"
}

var (
	earlyStage  = regexp.MustCompile(`(?i)heat|semi|quarter|qualif|prelim|round of|elimination|trial round|seeding|\b[12](st|nd) round|ranking|training|round \d|final [c-z]\b`)
	finalLetter = regexp.MustCompile(`(?i)final [c-z]\b`)
	aFinal      = regexp.MustCompile(`(?i)\bfinals?\b|gold medal|bronze medal`)
	lastDigits  = regexp.MustCompile(`\d+$`)
)

// Medals says which events decide medals. The list is one sport's at one Games, in the order they take place.
func Medals(events []Event, sport string) map[string]bool {
	out := map[string]bool{}
	for _, w := range []string{"men", "women", "mixed"} {
		var games, final []Event
		round, semis, golf := false, "", map[string]string{}
		for _, e := range events {
			if OlympicWho(e.Name, sport) != w {
				continue
			}
			if e.game() {
				games = append(games, e)
				round = round || e.Round != ""
				if e.Round == "200" {
					final = append(final, e)
				}
				if e.Round == "150" {
					semis = max(semis, e.Day)
				}
				continue
			}
			if sport == "Golf" { // the last round adds it all up
				golf[lastDigits.ReplaceAllString(e.Name, "")] = e.ID
				continue
			}
			if !finalLetter.MatchString(e.Name) && (e.Round == "200" || !earlyStage.MatchString(e.Name) && aFinal.MatchString(e.Name)) {
				out[e.ID] = true
			}
		}
		if len(final) == 0 && !round && len(games) > 1 { // no rounds at all: the last two are the final and the bronze match
			final = games[len(games)-2:]
		}
		bronze := ""
		for _, e := range games {
			if len(final) > 0 && semis != "" && e.Round != "150" && e.Round != "200" && e.Day >= semis {
				bronze = e.ID
			}
		}
		for _, e := range final {
			out[e.ID] = true
		}
		if bronze != "" {
			out[bronze] = true
		}
		for _, id := range golf {
			out[id] = true
		}
	}
	return out
}
