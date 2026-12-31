package sports

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	Regular      = "Regular games"
	Playoffs     = "Playoffs and knockouts"
	EarlyRounds  = "Early knockout rounds"
	Finals       = "Finals"
	Preseason    = "Preseason"
	Qualifiers   = "Qualifiers"
	Matchups     = "Single matchups (A vs B)"
	OneOffs      = "Big events and one-offs"
	Extras       = "Countdowns and extras"
	golfRounds   = "Tournament rounds"
	practiceDays = "Practice rounds"
	races        = "Races"

	seriesFrom = 5 // events of one name that make a program
)

// Sportarr's numbers for rounds that aren't weeks.
var rounds = map[string]string{"500": Preseason, "400": Qualifiers, "125": Playoffs, "150": Playoffs, "160": Playoffs, "170": Playoffs, "180": Playoffs, "200": Finals}

var gameKinds = []string{Regular, Playoffs, EarlyRounds, Finals, Preseason, Qualifiers}

var (
	sessions  = regexp.MustCompile(`(?i)\b(free practice|practice|sprint qualifying|sprint shootout|qualifying|sprint|warm[ -]?up|shakedown|testing)\b[ \d]*$`)
	versus    = regexp.MustCompile(`(?i)\s+(?:vs?\.?|@)\s+`)
	extra     = regexp.MustCompile(`(?i)\b(countdown|kick[ -]?off show|pre[ -]?show|post[ -]?show|press conference|weigh[ -]?ins?|face[ -]?offs?|media day|embedded)\b`)
	hidden    = regexp.MustCompile("[\u200b-\u200f\u2060\ufeff]")
	century   = regexp.MustCompile(`\b(19|20)\d\d\b`)
	practice  = regexp.MustCompile(`(?i)\bpractice\b`)
	raceName  = regexp.MustCompile(`(?i)grand prix$|\brace\b[ \d]*$`)
	numbered  = regexp.MustCompile(`^(\D*?)[\s#]*\d`)
	counted   = regexp.MustCompile(`(?i)\s+(season|week|episode|round|day)$`)
	weekNight = regexp.MustCompile(`(?i)\b(mon|tues|wednes|thurs|fri|satur|sun)day night (\S)`)
	leadWWE   = regexp.MustCompile(`(?i)^wwe\s+`)
	marks     = regexp.MustCompile("[\u200b-\u200f\u2060\ufeff'’]")
	oneGroup  = []string{"SuperMotocross World Championship", "AMA Supercross Championship"} // named by city, which is no program of its own
	extrasRun = []string{"TNA Wrestling"}                                                    // leagues whose countdown shows have matches
	optional  = []string{"AAA"}
	grabAll   = []string{"Basketball All-Star Games", "Baseball All-Star Games"}
	side      = map[string][]string{"UFC": {"Dana Whites Contender Series", "Road to UFC"}}
)

type row struct {
	name, group string
	rule        *regexp.Regexp
	action      string
}

// tables are leagues whose programs were sorted by hand. The first match wins; names are without apostrophes and a leading "WWE".
var tables = map[string][]row{"WWE": wwe()}

func wwe() (out []row) {
	const shows, ples, nxt, rest = "Shows", "Premium Live Events", "NXT Premium Live Events", "Countdowns and Other Events"
	add := func(name, group, rule, action string) {
		out = append(out, row{name, group, regexp.MustCompile("(?i)" + rule), action})
	}
	add("Countdowns", rest, `countdown|kick ?-?off|pre-?show`, Optional)
	add("Raw", shows, `^raw\b`, Grab)
	add("SmackDown", shows, `^smackdown\b`, Grab)
	add("NXT", shows, `^nxt ?#\d`, Grab)
	add("Main Event", shows, `^main event\b`, Grab)
	add("Saturday Night's Main Event", shows, `^(satur|sun)day nights? main event\b`, Grab)
	for _, x := range [][2]string{{"Backlash", "(wrestlemania )?backlash"}, {"Royal Rumble", "royal rumble"}, {"Elimination Chamber", "elimination chamber"}, {"WrestleMania", "wrestlemania"},
		{"King and Queen of the Ring", "king (and queen )?of the ring"}, {"Night of Champions", "night of champions"}, {"SummerSlam", "summerslam"}, {"Money in the Bank", "money in the bank"},
		{"Crown Jewel", "crown jewel"}, {"Survivor Series", "survivor series"}, {"Wrestlepalooza", "wrestlepalooza"}, {"Clash in Paris / Italy", "clash (in|at)"}, {"Evolution", "evolution"}} {
		add(x[0], ples, "^"+x[1]+`\b`, Grab)
	}
	for _, x := range [][2]string{{"New Year's Evil", "new years evil"}, {"Vengeance Day", "vengeance day"}, {"Roadblock", "roadblock"}, {"Stand & Deliver", "stand (and|&) deliver"},
		{"The Great American Bash", "(the )?great american bash"}, {"Heatwave", "heatwave"}, {"No Mercy", "no mercy"}, {"Halloween Havoc", "halloween havoc"}, {"Deadline", "deadline"}, {"NXT TLC", "tlc"}} {
		add(x[0], nxt, "^(nxt )?"+x[1]+`\b`, Optional)
	}
	add("Other events", rest, "", Optional)
	return
}

// ByHand reports whether a league's programs were sorted by hand.
func ByHand(l League) bool { return tables[l.Name] != nil }

// Loose is the program of an event that's no part of any other.
func Loose(e Event) string {
	if versus.MatchString(e.Name) {
		return Matchups
	}
	return OneOffs
}

func session(name string) string {
	name = strings.TrimSpace(century.ReplaceAllString(hidden.ReplaceAllString(name, ""), ""))
	if m := sessions.FindStringSubmatch(name); m != nil {
		return strings.ToUpper(m[1][:1]) + strings.ToLower(m[1][1:])
	}
	if raceName.MatchString(name) {
		return "Race"
	}
	return ""
}

// afterSeason finds games that must be playoffs although their round doesn't say so: they come after the regular
// season's last numbered round, in a season that has playoffs. Sportarr leaves some rounds empty, and uses 16, 32
// and 64 for "round of 16" as well as for week 16.
func afterSeason(events []Event) map[int]bool {
	type game struct {
		day, round string
		n          int
	}
	found, seasons := map[int]bool{}, map[string][]game{}
	for n, e := range events {
		if e.game() && e.Day != "" {
			seasons[e.Season] = append(seasons[e.Season], game{e.Day, e.Round, n})
		}
	}
	for _, games := range seasons {
		var knock, weeks, of64 []string
		type week struct {
			round int
			day   string
		}
		var regular []week
		top := 0
		for _, g := range games {
			if r := rounds[g.round]; r == Playoffs || r == Finals {
				knock = append(knock, g.day)
			}
			if r, err := strconv.Atoi(g.round); err == nil && 1 < r && r < 100 {
				regular = append(regular, week{r, g.day})
				if r != 16 && r != 32 && r != 64 {
					top = max(top, r)
				}
			}
		}
		if len(knock) == 0 {
			continue
		}
		for _, w := range regular {
			if w.round != 16 && w.round != 32 && w.round != 64 || w.round == top+1 {
				weeks = append(weeks, w.day)
			}
			if w.round == 64 {
				of64 = append(of64, w.day)
			}
		}
		start := ""
		if len(weeks) > 0 {
			start = slices.Max(weeks)
		} else {
			start = slices.Min(append(knock, of64...))
		}
		for _, g := range games {
			_, special := rounds[g.round]
			if (!special || g.round == "400" && len(weeks) > 0) && (g.day > start || len(weeks) == 0 && g.day == start) {
				found[g.n] = true
			}
		}
	}
	return found
}

// earlyRounds splits a cup, where a third or more of the games are knockouts: those before the quarterfinals,
// or the first late round there is, are only for followed teams.
func earlyRounds(events []Event, out []string) {
	games, knock := 0, []int{}
	for n, k := range out {
		if slices.Contains(gameKinds, k) {
			games++
			if k == Playoffs || k == Finals {
				knock = append(knock, n)
			}
		}
	}
	if games < 20 || len(knock)*3 < games {
		return
	}
	seasons := map[string][]int{}
	for _, n := range knock {
		seasons[events[n].Season] = append(seasons[events[n].Season], n)
	}
	for _, ns := range seasons {
		late := ""
		for _, r := range []string{"125", "150", "200"} {
			for _, n := range ns {
				if events[n].Round == r && (late == "" || events[n].Day < late) {
					late = events[n].Day
				}
			}
			if late != "" {
				break
			}
		}
		for _, n := range ns {
			if late != "" && events[n].Day < late && out[n] != Finals {
				out[n] = EarlyRounds
			}
		}
	}
}

func isPlain(k string) bool {
	switch k {
	case "Race", "Practice", "Free practice", "Qualifying", "Sprint", "Sprint qualifying", "Sprint shootout", Matchups, Extras, OneOffs:
		return true
	}
	return slices.Contains(gameKinds, k)
}

// Programs sorts events into programs, one for each event. A show with a number (RAW #1753) is one once it has
// 5 events; what's left are the big ones.
func Programs(events []Event, l League) []string {
	out := make([]string, len(events))
	if table := tables[l.Name]; table != nil {
		for n, e := range events {
			name := leadWWE.ReplaceAllString(strings.TrimSpace(marks.ReplaceAllString(e.Name, "")), "")
			out[n] = table[slices.IndexFunc(table, func(r row) bool { return r.rule.MatchString(name) })].name
		}
		return out
	}
	if group := map[bool]string{true: golfRounds}[l.Sport == "Golf"]; group != "" || slices.Contains(oneGroup, l.Name) {
		if group == "" {
			group = races
		}
		for n, e := range events {
			if out[n] = group; practice.MatchString(e.Name) {
				out[n] = practiceDays
			}
		}
		return out
	}
	heads, both := map[string]int{}, 0
	for _, e := range events {
		if e.game() {
			both++
		} else if versus.MatchString(e.Name) {
			words := beforeFighter(e.Name)
			for n := 2; n <= len(words); n++ {
				heads[strings.Join(words[:n], " ")]++
			}
		}
	}
	playoffs, teams := afterSeason(events), both*2 > len(events)
	for n, e := range events {
		name := strings.TrimSpace(century.ReplaceAllString(hidden.ReplaceAllString(e.Name, ""), ""))
		first := versus.Split(name, 2)[0]
		number := numbered.FindStringSubmatch(first)
		k := OneOffs
		switch s := session(e.Name); {
		case e.game() || teams && versus.MatchString(name): // some games miss a team
			if k = rounds[e.Round]; playoffs[n] {
				k = Playoffs
			} else if k == "" {
				k = Regular
			}
		case extra.MatchString(name) && !slices.Contains(extrasRun, l.Name):
			k = Extras
		case s != "":
			k = s
		case number != nil && strings.TrimSpace(number[1]) != "":
			k = counted.ReplaceAllString(strings.TrimSpace(number[1]), "")
		case versus.MatchString(name):
			k = Matchups
			words := beforeFighter(name)
			for x := len(words); x > 1; x-- {
				if h := strings.Join(words[:x], " "); heads[h] >= seriesFrom {
					k = h
					break
				}
			}
		}
		out[n] = k
	}
	if l.Country != "United States" { // there, every playoff game is wanted
		earlyRounds(events, out)
	}
	// The same show under another spelling: "TNA Thursday Night iMPACT", "TNA iMPACT" and "TNA Thursday Night IMPACT"
	for n, k := range out {
		if !isPlain(k) {
			out[n] = weekNight.ReplaceAllString(k, "$2")
		}
	}
	count, order := tally(out)
	best := map[string]string{}
	for _, k := range order {
		if low := strings.ToLower(k); best[low] == "" {
			best[low] = k
		}
	}
	names := map[string]string{}
	for k := range count {
		names[k] = best[strings.ToLower(k)]
		if isPlain(k) {
			continue
		}
		for _, head := range []string{strings.ToLower(l.Name), strings.ToLower(strings.Split(l.Name, " ")[0])} { // "WWE Main Event" is Main Event
			low := strings.ToLower(k)
			if rest, ok := strings.CutPrefix(low, head+" "); head != "" && ok && best[strings.TrimSpace(rest)] != "" {
				names[k] = best[strings.TrimSpace(rest)]
			}
		}
	}
	for n, k := range out {
		out[n] = names[k]
	}
	count, order = tally(out)
	var series []string
	for _, k := range order {
		if !isPlain(k) && count[k] >= seriesFrom {
			series = append(series, k)
		}
	}
	sort.SliceStable(series, func(a, b int) bool { return len(series[a]) > len(series[b]) })
	for n, k := range out {
		if !isPlain(k) && count[k] < seriesFrom {
			k = OneOffs
		}
		if out[n] = k; k == OneOffs { // NXT Stand and Deliver is one of NXT's own big events
			for _, x := range series {
				if strings.HasPrefix(strings.ToLower(events[n].Name), strings.ToLower(x)+" ") {
					out[n] = x + " big events"
					break
				}
			}
		}
	}
	count, _ = tally(out)
	for n, k := range out {
		if strings.HasSuffix(k, " big events") && count[k] < 2 {
			out[n] = OneOffs
		}
	}
	return out
}

// beforeFighter gives the words before the first fighter's last name.
func beforeFighter(name string) []string {
	words := strings.Fields(versus.Split(name, 2)[0])
	return words[:max(len(words)-1, 0)]
}

// tally counts names, and lists them with the most common first.
func tally(list []string) (map[string]int, []string) {
	count, order := map[string]int{}, []string{}
	for _, k := range list {
		if count[k]++; count[k] == 1 {
			order = append(order, k)
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return count[order[a]] > count[order[b]] })
	return count, order
}

// Group is the heading a program goes under.
func Group(program string, l League, show bool) string {
	if table := tables[l.Name]; table != nil {
		if n := slices.IndexFunc(table, func(r row) bool { return r.name == program }); n >= 0 {
			return table[n].group
		}
	}
	switch {
	case slices.Contains(gameKinds, program):
		return "Games"
	case program == Extras || program == practiceDays:
		return "Extras"
	case show:
		return "Shows"
	}
	return "Events"
}

// Default is what happens with a program before anyone chooses. teams says whether the league has games of two teams.
func Default(program string, l League, teams bool) string {
	if table := tables[l.Name]; table != nil {
		if n := slices.IndexFunc(table, func(r row) bool { return r.name == program }); n >= 0 {
			return table[n].action
		}
	}
	switch {
	case slices.Contains(optional, l.Name):
		return Optional
	case slices.Contains([]string{"Qualifying", "Sprint qualifying", "Sprint shootout"}, program) && l.Sport == "Motorsport" && l.Name != "Formula 1":
		return Optional
	case program == Extras || program == practiceDays:
		return Skip
	case slices.Contains(grabAll, l.Name):
		return Grab
	case slices.Contains([]string{Preseason, "Practice", "Free practice", "Testing", "Shakedown", "Warm-up", "Warm up", "Warmup"}, program) || strings.HasSuffix(program, " Testing"):
		return Optional
	case program == Finals || program == Playoffs:
		return Grab
	case program == Matchups || slices.Contains(side[l.Name], program):
		return Optional
	case teams && slices.Contains(gameKinds, program):
		return Teams
	}
	return Grab
}

var heat = regexp.MustCompile(`(?i)\s+(?:(?:250|450)\s*(?:SX|MX|SMX)?|SMX Next|SX Next)\b.*$`)

// Nights joins the heats and main events of one night, which motocross lists by themselves, into one event.
// The ID stays the same however many entries a night has.
func Nights(events []Event, l League) []Event {
	if !slices.Contains(oneGroup, l.Name) {
		return events
	}
	at, out := map[string]int{}, []Event{}
	days := map[string]map[string]int{}
	for _, e := range events {
		key := e.Season + " " + e.Round
		if e.Round == "" {
			key = e.Season + " " + e.Day
		}
		if days[key] == nil {
			days[key] = map[string]int{}
			at[key] = len(out)
			x := e
			x.ID = "night " + l.Name + " " + key
			out = append(out, x)
		}
		days[key][e.Day]++
		o := &out[at[key]]
		o.Name = heat.ReplaceAllString(o.Name, "")
		if o.Starts == 0 || e.Starts > 0 && e.Starts < o.Starts {
			o.Starts = e.Starts
		}
	}
	for key, n := range at {
		for d, c := range days[key] {
			if c > days[key][out[n].Day] {
				out[n].Day = d
			}
		}
	}
	return out
}

// Shows says whether a program fits a TV show in a media server better than movies: games, races and whatever
// comes every week or so. Fight cards and big events are movies.
func Shows(events []Event, sport string) bool {
	if len(events) == 0 {
		return false
	}
	days, fights := []string{}, 0
	for _, e := range events {
		if e.game() {
			return true
		}
		if versus.MatchString(e.Name) {
			fights++
		}
		days = append(days, e.Day)
	}
	switch {
	case sport == "Combat" && fights*2 > len(events):
		return false
	case sport != "Combat" && sport != "":
		return true
	case len(days) < seriesFrom:
		return false
	}
	slices.Sort(days)
	return spread(days[0], days[len(days)-1])/float64(len(days)-1) <= 25
}
