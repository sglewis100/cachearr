package release

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"cachearr/internal/adapter"
)

// Ref points at one episode. Season 0 holds the specials.
type Ref struct{ Season, Number int }

func (r Ref) Compare(o Ref) int {
	if r.Season != o.Season {
		return r.Season - o.Season
	}
	return r.Number - o.Number
}

// Slot is an episode as far as matching names is concerned.
type Slot struct {
	Ref
	Date    string // when it aired, YYYY-MM-DD
	Runtime int
	Aired   bool
	Title   string
	running int    // its place counted over all seasons, as anime releases do
	key     string // its title, comparable
	words   string // and word by word
}

// Series is a show together with its episodes.
type Series struct {
	*adapter.Show
	Kind  string // standard, daily or anime
	Slots []Slot
	By    string // whose list that is, for people to read; TMDB's if empty
	// Picked means a person chose the release, so its numbers are taken at their word.
	Picked bool
	// Matched is what a person said about the files of releases, by their titles.
	Matched map[string]map[Ref][]adapter.File
	// Names are releases that showed which order they follow. See Learn.
	Names   []string
	orders  map[string]map[Ref]Ref  // by where releases come from: what their numbers mean
	steady  map[string]map[Ref]bool // numbers known to mean the same as on TMDB
	mixed   map[int]bool            // seasons that most number differently
	torn    map[string]map[int]bool // seasons that releases from one place number in different ways
	drift   map[int]map[int]bool    // for each season, how far releases with titles are from TMDB's numbers
	contest map[Ref]int             // how many places name another episode at a number, minus those that agree with TMDB
	read    []string                // what Learn was given
	looks   *sync.Map               // what Look said before
	called  map[string]bool         // its names, comparable
	longest int
	stories map[string]story // titles that are only a part of an episode
	plain   bool             // only TMDB's own numbers count
	given   []adapter.Order  // see Consider
	others  []*other
	past    map[int]bool // seasons whose releases go past TMDB's last number, as in another order
	pack    bool         // the files of a whole season are being sorted
}

type file = adapter.File

func NewSeries(show *adapter.Show, kind string, slots []Slot) *Series {
	slots = slices.Clone(slots)
	slices.SortFunc(slots, func(a, b Slot) int { return a.Compare(b.Ref) })
	n := 0
	for i := range slots {
		if slots[i].Season > 0 {
			n++
			slots[i].running = n
		}
		slots[i].key, slots[i].words = titleKey(slots[i].Title), apart(slots[i].Title)
	}
	s := &Series{Show: show, Kind: kind, Slots: slots}
	s.called, s.longest = s.calls()
	s.tell()
	return s
}

func (s *Series) slot(r Ref) *Slot {
	for i := range s.Slots {
		if s.Slots[i].Ref == r {
			return &s.Slots[i]
		}
	}
	return nil
}

// Running is an episode's place counted over all seasons, or 0 for a special.
func (s *Series) Running(r Ref) int {
	if x := s.slot(r); x != nil {
		return x.running
	}
	return 0
}

// Numbers is what a name says about which episodes it holds.
type Numbers struct {
	Season   int
	Episodes []int  // of that season
	Seasons  []int  // whole seasons
	Date     string // YYYY-MM-DD
	Running  []int  // counted over all seasons, or of a season stated elsewhere
	Whole    bool   // the complete show
}

func (n Numbers) none() bool {
	return len(n.Episodes) == 0 && len(n.Seasons) == 0 && n.Date == "" && len(n.Running) == 0 && !n.Whole
}

var (
	sxe        = re(`\bs(\d{1,4}) ?-? ?x?e(\d{1,4})((?: ?-? ?e\d{1,4})+|-\d{1,3}\b)?`)
	spelled    = re(`\bseason ?(\d{1,2}),? ?-? ?episodes? ?(\d{1,3})(-\d{1,3}\b)?`)
	cross      = re(`\b(\d{1,2})x(\d{2,3})(-(?:\d{1,2}x)?\d{2,3})?\b`)
	dashed     = re(`\bs(\d{1,2}) - (\d{1,3})(?:v\d)?\b`)
	dated      = re(`\b((?:19|20)\d\d)[ -](0[1-9]|1[0-2])[ -](0[1-9]|[12]\d|3[01])\b`)
	seasons    = re(`\b(?:s(\d{1,2}) ?(?:-|to) ?s(\d{1,2})|s(\d{1,2})-(\d{1,2})|(?:seasons?|series) ?(\d{1,2}) ?(?:-|to|&|and|thru) ?(?:season ?)?(\d{1,2}))\b`)
	season     = re(`\b(?:s|season ?|series ?)(\d{1,4})\b`)
	batch      = re(`[ \[(](\d{1,4}) ?[-~] ?(\d{1,4})(?:[ \])]|$)`)
	running    = re(`(?: - | #| ep? ?| episode )(\d{1,4})(?:v\d)?(?:[ \[(]|$)`)
	bare       = re(` (\d{2,4})(?:v\d)? ?[\[(]`)
	complete   = re(`\b(?:the )?complete\b`)
	firstTag   = re(tag.String()[4:] + `|\b(sdtv|hdr|hdr10|dv|dovi|bd|bdrip|dts|ddp?a? ?[257] [01]|atmos|repack|proper)\b`)
	inFull     = re(`^(.*?\S)[\s\-(\[]+(?:the )?complete(?: series)?$`) // "complete", before the seasons
	started    = re(`[\[(] ?((?:19|20)\d\d)(?: ?- ?(?:(?:19|20)?\d\d)?)? ?[\])]`)
	numbered   = re(` *\((?:part |chapter |pt ?)?\d+\) *$`)
	part       = re(`\b(part|pt)\b`)
	generic    = re(`^(episode|special) ?#?\d*$`)
	quality    = re(`^(2160p|1080[pi]|720p|576p|480p)`)
	digits     = re(`\d+`)
	article    = re(`^(?:the|an?) `)
	onlyExtras = re(`^[\s\-]*(?:dvd |bluray |blu-ray )?(?:extras?|bonus(?: features| disc)?|featurettes?)\b(?: only)?(?:$|[\s\-]*(?:dvd|bd|blu|web|hdtv|\d{3,4}p|x26|xvid))`)
	lastYear   = re(`^(.*\S)[\s\[(]+((?:19|20)\d\d)(?: ?- ?(?:(?:19|20)?\d\d)?)?[\s\])]*$`) // "(2019-20)" too
	yearSpan   = re(`(?:19|20)\d\d ?- ?(?:(?:19|20)?\d\d)?[\s\])]*$`)
	country    = re(`^(.*\S)[\s\[(]+(us|usa|uk|gb|au|nz|ca|ie|jp|kr)[\s\])]*$`)
	leading    = re(`^(\d{1,3})(?:\b|v\d)`)
	named      = re(`\b(?:e|ep|episode) ?(\d{1,3})\b`)
	counted    = re(`^\W*(\d{1,3})(?:v\d)? *(?:[-–:](?: |\pL)|[\[(]|\d{3,4}p\b|$)`) // "27 - Title", after the show's name
	sample     = re(`\bsample\b`)
	bonus      = re(`\b(trailer|featurette|bonus|extras?|behind the scenes|ncop\d*|nced\d*)\b`)
	remark     = re(`^(.*?\S) *\([^()\d]*\) *$`) // "(Original Pilot)" after a title, but not "(Part 1)"
	aside      = re(`^(samples?|trailers?|featurettes?|bonus|extras?|behind the scenes)$`)
)

// span lists a to b. Backward or very long spans aren't really spans, so only a counts.
func span(a, b int) []int {
	if b <= a || b-a > 400 {
		return []int{a}
	}
	out := []int{}
	for ; a <= b; a++ {
		out = append(out, a)
	}
	return out
}

func number(s string) int { n, _ := strconv.Atoi(s); return n }

// numbering finds the episode numbers in a name, and where in it they are.
func numbering(flat string) (n Numbers, start, end int) {
	group := func(m []int, i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return flat[m[2*i]:m[2*i+1]]
	}
	for _, r := range []struct {
		re   func(string) []int
		more bool
	}{{sxe.FindStringSubmatchIndex, true}, {spelled.FindStringSubmatchIndex, true}, {cross.FindStringSubmatchIndex, true}, {dashed.FindStringSubmatchIndex, false}} {
		m := r.re(flat)
		if m == nil || group(m, 2) == "264" || group(m, 2) == "265" { // "DD5.1x264" is a format
			continue
		}
		n.Season = number(group(m, 1))
		from, to := number(group(m, 2)), 0
		if r.more {
			if all := digits.FindAllString(group(m, 3), -1); len(all) > 0 {
				to = number(all[len(all)-1])
			}
		}
		n.Episodes = span(from, to)
		if d := dated.FindStringSubmatch(flat); d != nil {
			n.Date = d[1] + "-" + d[2] + "-" + d[3]
		}
		return n, m[0], m[1]
	}
	if m := dated.FindStringSubmatchIndex(flat); m != nil && m[0] > 0 {
		n.Date = group(m, 1) + "-" + group(m, 2) + "-" + group(m, 3)
		return n, m[0], m[1]
	}
	if m := seasons.FindStringSubmatchIndex(flat); m != nil {
		for i := 1; i < 6; i += 2 {
			if a := group(m, i); a != "" {
				n.Seasons = span(number(a), number(group(m, i+1)))
			}
		}
		return n, m[0], m[1]
	}
	for _, m := range season.FindAllStringSubmatchIndex(flat, -1) {
		if m[0] > 0 && !dates(flat[m[0]:m[1]]) {
			n.Seasons = []int{number(group(m, 1))}
			return n, m[0], m[1]
		}
	}
	notYear := func(s string) bool { v := number(s); return v < 1900 || v > 2100 }
	if m := batch.FindStringSubmatchIndex(flat); m != nil && m[0] > 0 && notYear(group(m, 1)) && number(group(m, 2)) > number(group(m, 1)) {
		n.Running = span(number(group(m, 1)), number(group(m, 2)))
		return n, m[0], m[1]
	}
	for _, r := range []func(string) []int{running.FindStringSubmatchIndex, bare.FindStringSubmatchIndex} {
		if m := r(flat); m != nil && m[0] > 0 && notYear(group(m, 1)) {
			n.Running = []int{number(group(m, 1))}
			return n, m[0], m[1]
		}
	}
	if m := complete.FindStringIndex(flat); m != nil && m[0] > 0 {
		n.Whole = true
		return n, m[0], m[1]
	}
	return n, len(flat), len(flat)
}

// ParseShow reads the name of an episode, a season or a whole show.
func ParseShow(name string) (Info, Numbers) {
	return parseShow(name, func(string) int { return 0 })
}

// parseShow looks for numbers only after the part of the name that known says is the show's own.
func parseShow(name string, known func(flat string) int) (Info, Numbers) {
	raw, flat := tidy(name)
	own := known(flat)
	n, start, end := numbering(flat[own:])
	start, end = start+own, end+own
	i := Info{TV: true}
	if n.none() {
		if m := tag.FindStringIndex(flat); m != nil && m[0] > 0 {
			start, end = m[0], m[0]
		}
	}
	i.Title = strings.Trim(spaces.ReplaceAllString(flat[:start], " "), " -([{")
	if m := inFull.FindStringSubmatch(i.Title); m != nil && len(n.Seasons) > 0 {
		i.Title = strings.Trim(m[1], " -([{")
	}
	if m := lastYear.FindStringSubmatch(i.Title); m != nil {
		i.Year, i.ran = number(m[2]), yearSpan.MatchString(i.Title)
	} else if m := started.FindStringSubmatch(flat[end:]); m != nil && len(n.Seasons) > 0 && n.Seasons[0] == 1 {
		i.since = number(m[1])
	}
	// A single episode's own title comes next. It can hold any word, so tags count only after it.
	rest := flat[end:]
	spoken := early(flat[:start])
	if m := firstTag.FindStringIndex(rest); m != nil && (len(n.Episodes) > 0 || n.Date != "") {
		before := strings.Fields(strings.Trim(rest[:m[0]], " -[("))
		rest = rest[m[0]:]
		for len(before) > 0 && shouted(before[len(before)-1]) {
			spoken += " " + before[len(before)-1]
			before = before[:len(before)-1]
		}
	}
	i.read(rest, spoken, raw)
	return i, n
}

// shouted recognizes a language or "MULTi" written the way release names do, mostly in capitals.
func shouted(w string) bool {
	up, all := 0, 0
	for _, r := range w {
		if unicode.IsLetter(r) {
			all++
			if unicode.IsUpper(r) {
				up++
			}
		}
	}
	if all < 3 || up*2 < all {
		return false
	}
	return multi.MatchString(w) || slices.ContainsFunc(langRules, func(l rule) bool { return l.re.MatchString(w) })
}

// covers lists the episodes a name's numbers stand for.
func (s *Series) covers(n Numbers) []Ref {
	var out []Ref
	add := func(ok func(Slot) bool) {
		for _, x := range s.Slots {
			if ok(x) {
				out = append(out, x.Ref)
			}
		}
	}
	if s.Kind == "daily" && n.Date != "" { // sites number these differently, so a date is surer
		add(func(x Slot) bool { return x.Season > 0 && x.Date == n.Date })
		if len(out) > 0 {
			return out
		}
	}
	switch {
	case len(n.Episodes) > 0:
		add(func(x Slot) bool { return x.Season == n.Season && slices.Contains(n.Episodes, x.Number) })
		if len(out) == 0 && s.Kind == "anime" && n.Season == 1 { // all counted as one season
			add(func(x Slot) bool { return x.running > 0 && slices.Contains(n.Episodes, x.running) })
		}
	case n.Date != "":
		add(func(x Slot) bool { return x.Date == n.Date })
	case len(n.Seasons) > 0:
		add(func(x Slot) bool { return slices.Contains(n.Seasons, x.Season) })
	case len(n.Running) > 0:
		if s.Kind == "anime" || !slices.ContainsFunc(s.Slots, func(x Slot) bool { return x.Season > 1 }) {
			add(func(x Slot) bool { return x.running > 0 && slices.Contains(n.Running, x.running) })
		}
	case n.Whole:
		add(func(x Slot) bool { return x.Season > 0 })
	}
	return out
}

// Holds lists the episodes a release has, going by its name.
func (s *Series) Holds(title string) []Ref {
	i, n := s.parse(title)
	refs, _ := s.find(title, i.origin(), n, n, s.covers(n))
	return refs
}

func sameCountry(code string, of []string) bool {
	code = map[string]string{"USA": "US", "UK": "GB"}[strings.ToUpper(code)] + strings.ToUpper(code)
	return slices.ContainsFunc(of, func(c string) bool { return strings.HasPrefix(code, c) })
}

// named checks the title, and how sure it is that this isn't another show of the same name.
func (s *Series) named(i Info, sameID bool) (why string, unsure bool) {
	mine := map[string]bool{}
	for _, t := range append([]string{s.Title, s.Original, s.Romaji}, s.Aliases...) {
		if k := Key(t); k != "" {
			mine[k] = true
		}
	}
	hit := func(x Info) bool { return slices.ContainsFunc(x.titles(), func(k string) bool { return mine[k] }) }
	title, from := i.Title, ""
	short := title
	if m := lastYear.FindStringSubmatch(title); m != nil {
		short = m[1]
	}
	if m := country.FindStringSubmatch(short); m != nil {
		short, from = m[1], m[2]
	}
	noYear := title
	if m := lastYear.FindStringSubmatch(title); m != nil {
		noYear = m[1]
	}
	switch {
	// The year or country is part of its own title. In brackets it splits off, so there the whole must match.
	case mine[Key(title)] || noYear == title && hit(Info{Title: title}):
		shared := s.Title
		if s.Listed != "" { // a person chose another name, but this is the one they have in common
			shared = s.Listed
		}
		longer := len(Key(title)) > len(Key(shared)) && strings.HasPrefix(Key(title), Key(shared)) // as in "Show: The Miniseries"
		if short == title && len(s.Namesakes) > 0 && !sameID && !longer {
			return "", true
		}
		return "", false
	case hit(Info{Title: noYear}):
	case from != "" && hit(Info{Title: short}):
		if !sameCountry(from, s.Countries) && !sameID {
			return "This is the " + strings.ToUpper(from) + " show of the same name.", false
		}
	default:
		return "The title doesn't match.", false
	}
	if i.ran && i.Year > s.Year+1 && !slices.ContainsFunc(s.Namesakes, func(x adapter.Namesake) bool { return near(i.Year, x.Year) }) {
		return "", false // the years of these seasons, as no other show began then
	}
	if i.Year != 0 && (i.Year < s.Year-1 || i.Year > s.Year+1) && !sameID {
		return fmt.Sprintf("This is the %d show, not the %d one.", i.Year, s.Year), false
	}
	return "", false
}

const (
	namesakePoints = 15
	orderPoints    = 20
)

// near allows a year's difference, since sites don't always agree.
func near(a, b int) bool { return a != 0 && b != 0 && a-b <= 1 && b-a <= 1 }

// Judge checks a release against the show and scores it. It also returns the episodes it holds.
func (s *Series) Judge(r adapter.Release, p Profile, languages []string) (Verdict, []Ref) {
	i, n := s.parse(r.Title)
	v := Verdict{Info: i}
	refs, how := s.find(r.Title, i.origin(), n, n, s.covers(n))
	unnamed := false
	if len(n.Episodes) > 0 && n.Season == 0 && !s.Picked {
		if r, ok := s.special(r.Title); ok {
			refs = []Ref{r}
		} else {
			unnamed = s.titled()
		}
	}
	piece, split := s.story(r.Title)
	split = split && len(n.Episodes) == 1
	if split {
		refs, how, unnamed = []Ref{piece.Ref}, bySaid, false
	}
	aired, minutes := 0, 0
	for _, ref := range refs {
		if x := s.slot(ref); x.Aired {
			aired++
			minutes += or0(x.Runtime, s.Runtime)
		}
	}
	each := r.Size / int64(max(aired, 1)) // limits and sizes are per episode, so season packs are treated fairly
	runtime := minutes / max(aired, 1)
	sameID := s.TMDB > 0 && r.TMDB == s.TMDB || s.TVDB > 0 && r.TVDB == s.TVDB || r.IMDB > 0 && fmt.Sprintf("tt%07d", r.IMDB) == s.IMDB
	why, unsure := s.named(i, sameID)
	var rivals, close []adapter.Namesake
	if unsure {
		rivals = s.rivals(n)
		if near(i.since, s.Year) { // it says when its first season was
			rivals = slices.DeleteFunc(rivals, func(x adapter.Namesake) bool { return x.Year != 0 && !near(i.since, x.Year) })
		}
	}
	if len(rivals) == 0 && i.Year != 0 && !s.Leading && !sameID { // sites may give the better-known show this year too
		for _, x := range s.Namesakes {
			if near(i.Year, x.Year) && x.Year != s.Year && x.Votes > s.Votes && !strings.HasPrefix(Key(i.Title), Key(s.Title)+"the") {
				close = append(close, x)
			}
		}
	}
	bigger := -1
	if !s.Leading {
		bigger = slices.IndexFunc(rivals, func(x adapter.Namesake) bool { return x.Votes > s.Votes })
	}
	switch {
	case r.TVDB > 0 && s.TVDB > 0 && r.TVDB != s.TVDB:
		v.Rejected = "The indexer says this is a different show."
	case why != "":
		v.Rejected = why
	case bigger >= 0:
		v.Rejected = "This could be " + sameName(rivals[bigger]) + ". The release doesn't say which one it is."
	case split && piece.part > 1:
		v.Rejected = onlyPart(piece.part, piece.of)
	case n.none() && len(refs) == 0:
		v.Rejected = "The name doesn't say which episode it is."
	case len(n.Seasons) > 0 && s.extras(r.Title):
		v.Rejected = "These are extras, not episodes."
	case len(refs) == 0:
		v.Rejected = "These episode numbers don't match any on " + s.by() + "."
	case unnamed:
		v.Rejected = "Sites number specials differently, and this name doesn't say which one it is."
	case aired == 0:
		v.Rejected = "This episode hasn't aired yet, so it can't be real."
	case i.ThreeD:
		v.Rejected = "This is a 3D version."
	case i.Disc:
		v.Rejected = "This is a disc image, not separate video files."
	case float64(each) > p.MaxGB*1e9:
		v.Rejected = fmt.Sprintf("%s per episode is over this profile's %g GB limit.", Gigabytes(each), p.MaxGB)
	case r.Size > 0 && runtime > 10 && float64(each)/1e6/float64(runtime) < 1:
		v.Rejected = "Too small to hold these episodes."
	case !heard(i, s.Language, languages):
		v.Rejected = foreign(i)
	}
	if v.Rejected == "" {
		v.grade(each, runtime, p)
	}
	if v.Rejected == "" && how == byDoubt {
		v.Points = append(v.Points, Point{"Episode Order", "Releases number this season in different ways", -orderPoints, 0})
	}
	if v.Rejected == "" && split {
		v.Points = append(v.Points, Point{"Episode Parts", onlyPart(piece.part, piece.of), -orderPoints, 0})
	}
	if rivals = append(rivals, close...); v.Rejected == "" && len(rivals) > 0 {
		v.Points = append(v.Points, Point{"Title", "Could be " + sameName(rivals[0]), -namesakePoints, 0})
	}
	return v, refs
}

// Current scores a file that's already linked for an episode. Only the profile's own rules and
// the language can count against it, since it's known to be the right episode. Each is its size
// per episode, which the release's name says nothing about.
func (s *Series) Current(title string, each int64, r Ref, p Profile, languages []string) Verdict {
	i, _ := s.parse(title)
	v := Verdict{Info: i}
	runtime := s.Runtime
	if x := s.slot(r); x != nil {
		runtime = or0(x.Runtime, runtime)
	}
	if float64(each) > p.MaxGB*1e9 {
		v.Rejected = fmt.Sprintf("%s per episode is over this profile's %g GB limit.", Gigabytes(each), p.MaxGB)
	} else if !heard(i, s.Language, languages) {
		v.Rejected = foreign(i)
	} else {
		v.grade(each, runtime, p)
	}
	return v
}

func or0(n, def int) int {
	if n > 0 {
		return n
	}
	return def
}

// Files finds the video file for each episode in a release.
func (s *Series) Files(files []adapter.File, title string) map[Ref]adapter.File {
	return s.Sort(files, title).Files
}

// Sort is Files with the episodes that are in several files.
func (s *Series) Sort(files []adapter.File, title string) *Sorted { return s.files(files, title) }

// ByNumber is Files by TMDB's own order, whatever other releases say.
func (s *Series) ByNumber(files []adapter.File, title string) map[Ref]adapter.File {
	plain := *s
	plain.orders, plain.mixed, plain.Matched, plain.stories, plain.others, plain.plain = nil, nil, nil, nil, nil, true
	return plain.Files(files, title)
}

func (s *Series) files(files []file, title string) *Sorted {
	sorted := newSorted()
	if said := Chosen(files, s.Matched[title]); len(said) > 0 {
		for r, list := range said {
			if sorted.Files[r] = list[0]; len(list) > 1 {
				sorted.Parts[r] = list
			}
		}
		return sorted
	}
	release, whole := s.parse(title)
	out, doubts := sorted.Files, sorted.doubts
	var videos []adapter.File
	for _, f := range files {
		dir, file := path.Split(f.Name)
		_, clean := tidy(file)
		_, folder := tidy(path.Base(path.Clean("/" + dir)))
		// An episode may well be called "The Trailer", so such words count only without a number.
		n := s.numbers(clean)
		numbered := len(n.Episodes) > 0 || n.Date != ""
		if isVideo(f.Name) && !sample.MatchString(clean) && !aside.MatchString(folder) && (numbered || !bonus.MatchString(clean)) {
			videos = append(videos, f)
		}
	}
	if x := s.byCount(videos, whole); x != nil && !s.plain {
		return x
	}
	settled := map[Ref]bool{}
	if !s.plain && s.Kind == "standard" && len(whole.Episodes) == 0 {
		t := *s
		t.pack, s = true, &t
		if !s.strange(videos) {
			videos = s.seasons(sorted, videos, whole, cmp.Or(release.shop(), release.origin()))
		}
		if len(videos) == 0 {
			return sorted
		}
		for r := range sorted.Files {
			settled[r] = true
		}
	}
	if s.longer(videos) {
		return sorted
	}
	if sorted.Strange = s.strange(videos); sorted.Strange && len(s.Namesakes) > 0 && !s.Picked {
		return sorted // another show of the same name
	}
	all := len(videos)
	videos = s.apportion(sorted, videos)
	parts := maps.Clone(out)
	// Releases of the same show may count its episodes differently, as on DVD. The titles tell.
	titles, against := map[Ref]bool{}, 0
	unsure := map[Ref]bool{} // those that go by a number only
	through := s.through(videos)
	for _, f := range videos {
		dir, file := path.Split(f.Name)
		_, base := tidy(strings.TrimSuffix(file, path.Ext(file)))
		n := s.numbers(base)
		// Without a season in the file's own name, the folder or the release says which it is.
		of := 0
		if len(whole.Seasons) == 1 {
			of = whole.Seasons[0]
		} else if len(whole.Episodes) > 0 {
			of = whole.Season
		}
		for _, d := range strings.Split(strings.Trim(dir, "/"), "/") {
			_, d = tidy(d)
			if m := season.FindStringSubmatch(d[s.own(d):]); m != nil && !dates(m[0]) && !seasons.MatchString(d) {
				of = number(m[1])
			}
		}
		var refs []Ref
		means := n
		if len(n.Episodes) > 0 || n.Date != "" {
			refs = s.covers(n)
		} else {
			at := s.bare(base, n)
			if of > 0 && len(at) > 0 {
				means = Numbers{Season: of, Episodes: at}
				refs = s.covers(means)
			}
			if len(refs) == 0 && len(at) > 0 {
				if refs = s.covers(Numbers{Running: at}); len(refs) == 0 && through && of == 0 {
					refs = s.running(at)
				}
			}
		}
		if !s.Picked && s.titled() && (len(n.Episodes) > 0 && n.Season == 0 || slices.ContainsFunc(refs, func(r Ref) bool { return r.Season == 0 })) {
			refs = nil
			if r, ok := s.special(base); ok {
				refs = []Ref{r}
			} else if r, ok := s.special(title); ok && all == 1 {
				refs = []Ref{r}
			}
		}
		was := refs
		i, _ := s.parse(base)
		refs, how := s.find(base, cmp.Or(i.shop(), release.origin(), i.origin()), n, means, refs)
		sure := how >= byOrder
		if how == byOrder {
		} else if sure && len(was) == 1 && !slices.Contains(refs, was[0]) {
			against++
		} else if sure {
			against--
		}
		for _, r := range refs {
			if settled[r] {
				continue
			}
			old, ok := out[r]
			if _, in := parts[r]; in { // a whole one is better than a part, but not than all parts
				if len(sorted.Parts[r]) > 0 || !sure {
					continue
				}
				delete(parts, r)
				delete(sorted.Part, r)
				ok = false
			}
			if !ok || sure && !titles[r] || sure == titles[r] && f.Size > old.Size {
				out[r], titles[r] = f, sure
			}
			unsure[r] = !titles[r]
			if doubts[r] = how == byDoubt && !titles[r]; doubts[r] && !s.mixed[r.Season] && sorted.Part[r] == "" {
				sorted.Part[r] = "Sites number this episode differently, and the file's name doesn't say which one it follows."
			}
		}
	}
	if against > 0 { // its numbers mean something else, so without a known title they say nothing
		for r := range unsure {
			if unsure[r] {
				delete(out, r)
			}
		}
	}
	// One video in a release that names its episodes needs no numbers of its own.
	if len(out) == 0 && all == 1 && len(videos) == 1 && (len(whole.Episodes) > 0 || whole.Date != "" || len(whole.Running) > 0) {
		for _, r := range s.covers(whole) {
			out[r] = videos[0]
		}
	}
	return sorted
}

// bare returns the number in a file's name that doesn't say what it counts, as in "27 - Title".
func (s *Series) bare(base string, n Numbers) []int {
	if len(n.Running) > 0 {
		return n.Running
	}
	for _, m := range [][]string{leading.FindStringSubmatch(base), named.FindStringSubmatch(base), counted.FindStringSubmatch(base[s.own(base):])} {
		if m != nil {
			return []int{number(m[1])}
		}
	}
	return nil
}

// running finds episodes by their place in the whole show.
func (s *Series) running(at []int) (out []Ref) {
	for _, x := range s.Slots {
		if x.running > 0 && slices.Contains(at, x.running) {
			out = append(out, x.Ref)
		}
	}
	return out
}

// through reports whether the files of a release are numbered from the first season to the last without
// starting again. Either their titles agree with that, or there's exactly one for every episode.
func (s *Series) through(videos []adapter.File) bool {
	if s.Kind != "standard" {
		return false
	}
	total, agree, against, seen := 0, 0, 0, map[int]bool{}
	for _, x := range s.Slots {
		total = max(total, x.running)
	}
	for _, f := range videos {
		_, base := tidy(strings.TrimSuffix(path.Base(f.Name), path.Ext(f.Name)))
		n := s.numbers(base)
		if len(n.Episodes) > 0 || n.Date != "" {
			return false
		}
		at := s.bare(base, n)
		if len(at) != 1 {
			continue
		}
		if at[0] > 0 && at[0] <= total {
			if seen[at[0]] { // it starts again
				return false
			}
			seen[at[0]] = true
		} else if at[0] > total {
			against++
		}
		if said, sure := s.byTitle(base, n, nil); sure {
			if slices.Equal(said, s.running(at)) {
				agree++
			} else {
				against++
			}
		}
	}
	return agree >= 3 && agree > 5*against || total > 0 && against == 0 && len(seen) == total
}

// longer reports whether files are numbered far past this show's season, so they belong to a longer
// show of the same name.
func (s *Series) longer(videos []adapter.File) bool {
	if len(s.Namesakes) == 0 || s.Picked || s.Kind != "standard" {
		return false
	}
	have, theirs := map[int]int{}, map[int]int{}
	for _, x := range s.Slots {
		have[x.Season] = max(have[x.Season], x.Number)
	}
	for _, f := range videos {
		_, base := tidy(path.Base(f.Name))
		if n := s.numbers(base); n.Season > 0 && len(n.Episodes) > 0 {
			theirs[n.Season] = max(theirs[n.Season], slices.Max(n.Episodes))
		}
	}
	for n, last := range theirs {
		if have[n] > 0 && last > have[n]*3/2+1 { // sites split some episodes differently
			return true
		}
	}
	return false
}

// dates tells a year from a season in what looks like one: "The Series 1987" is a show's name and its year.
func dates(found string) bool {
	return strings.HasPrefix(strings.ToLower(found), "series") && len(digits.FindString(found)) == 4 && number(digits.FindString(found)) >= 1900
}

// calls are the show's names, comparable, and the length of the longest.
func (s *Series) calls() (names map[string]bool, longest int) {
	names = map[string]bool{}
	for _, t := range append([]string{s.Title, s.Original, s.Romaji}, s.Aliases...) {
		if k := Key(t); len(k) > 1 {
			names[k], longest = true, max(longest, len(k))
		}
	}
	return
}

// own is how much of a name is the show's own title, which may well have numbers or the word "Series" in it.
func (s *Series) own(flat string) (end int) {
	names, longest := s.called, s.longest
	if names == nil {
		names, longest = s.calls()
	}
	inside := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	var before rune
	for at, r := range flat {
		if inside(before) && !inside(r) {
			k := Key(flat[:at])
			if len(k) > longest {
				return end
			}
			if names[k] {
				end = at
			}
		}
		before = r
	}
	return end
}

// parse is ParseShow for a name that may well be this show's.
func (s *Series) parse(name string) (Info, Numbers) {
	i, n := parseShow(name, s.own)
	if len(n.Seasons) > 0 || len(n.Episodes) > 0 || i.Year == 0 {
		return i, n
	}
	// A few shows do count their seasons by the year.
	if _, flat := tidy(name); slices.ContainsFunc(s.Slots, func(x Slot) bool { return x.Season == i.Year }) {
		if m := season.FindStringSubmatch(flat[s.own(flat):]); m != nil && number(m[1]) == i.Year {
			n = Numbers{Seasons: []int{i.Year}}
			i.Title, i.Year = strings.Trim(flat[:s.own(flat)], " -"), 0
		}
	}
	return i, n
}

func (s *Series) numbers(flat string) Numbers {
	n, _, _ := numbering(flat[s.own(flat):])
	return n
}

// extras recognizes a release that has only what came with a season, such as "S01 EXTRAS".
func (s *Series) extras(name string) bool {
	_, flat := tidy(name)
	own := s.own(flat)
	_, _, end := numbering(flat[own:])
	return onlyExtras.MatchString(flat[own+end:])
}

// titleKey makes an episode's title comparable.
func titleKey(t string) string {
	return Key(article.ReplaceAllString(strings.TrimSpace(part.ReplaceAllString(t, " ")), ""))
}

// byTitle goes by the episode's title in a name where it has one that's exactly one episode's, because
// that's surer than its number. Without that, it returns the episodes it was given.
func (s *Series) byTitle(name string, n Numbers, refs []Ref) (_ []Ref, sure bool) {
	if s.Kind != "standard" || len(refs) > 1 || len(n.Seasons) > 0 || n.Whole || n.Date != "" || len(n.Episodes) > 0 && n.Season == 0 || len(refs) == 1 && refs[0].Season == 0 {
		return refs, false
	}
	_, flat := tidy(name)
	own := s.own(flat)
	_, _, end := numbering(flat[own:])
	text, after := flat[own+end:], ""
	if n.none() {
		text = flat[own:]
		m := counted.FindStringSubmatchIndex(text)
		if m == nil && own == 0 { // it may be any show's
			return refs, false
		}
		if m != nil {
			after = text[m[3]:]
		}
	}
	whole := text
	if m := firstTag.FindStringIndex(text); m != nil {
		text = text[:m[0]]
	}
	said := map[string]bool{}
	for _, t := range []string{after, firstTag.Split(after, 2)[0], whole, text, strings.FieldsFunc(text+" ", func(r rune) bool { return r == '(' || r == '[' })[0]} {
		if k := titleKey(strings.Trim(t, " -.")); len(k) >= 4 || len(k) >= 2 && len(n.Episodes) == 1 && t == text { // "Dax" and "Q2"
			said[k] = true
		}
	}
	var found []Ref
	for _, x := range s.Slots {
		if x.Season > 0 && said[x.key] && !generic.MatchString(x.Title) && (len(n.Episodes) == 0 || x.Season == n.Season) {
			found = append(found, x.Ref)
		}
	}
	// A number TMDB doesn't have can be an episode it files elsewhere, often among the specials.
	if len(found) == 0 && len(n.Episodes) == 1 && s.slot(Ref{n.Season, n.Episodes[0]}) == nil {
		for _, x := range s.Slots {
			if said[x.key] && !generic.MatchString(x.Title) {
				found = append(found, x.Ref)
			}
		}
	}
	if len(found) != 1 {
		return refs, false
	}
	return found, true
}

// titled reports whether the specials' titles are known, so a name can be checked against them.
func (s *Series) titled() bool {
	return slices.ContainsFunc(s.Slots, func(x Slot) bool { return x.Season == 0 && x.Title != "" })
}

// special finds the special a name gives the title of. Its number says little: sites count specials
// in different orders, and some file a miniseries or a movie among them.
func (s *Series) special(name string) (Ref, bool) {
	key := func(t string) string { return Key(part.ReplaceAllString(t, " ")) }
	_, flat := tidy(name)
	own := s.own(flat)
	n, _, end := numbering(flat[own:])
	end += own
	text, best, found := key(flat[end:]), 0, Ref{}
	for _, x := range s.Slots {
		k := key(x.Title)
		if x.Season != 0 || len(k) < 3 || len(k) <= best || generic.MatchString(x.Title) {
			continue
		}
		if at := strings.Index(text, k); at >= 0 {
			after := text[at+len(k):]
			if after != "" && unicode.IsDigit(rune(k[len(k)-1])) && unicode.IsDigit(rune(after[0])) && !quality.MatchString(after) {
				continue // "Part 1" isn't "Part 10"
			}
			best, found = len(k), x.Ref
		}
	}
	if best > 0 || n.Season != 0 || len(n.Episodes) != 1 {
		return found, best > 0
	}
	// TMDB adds remarks that releases leave out. Without them the number has to agree too.
	x := s.slot(Ref{0, n.Episodes[0]})
	if x == nil {
		return found, false
	}
	if k := key(Plain(x.Title)); x.Title != "" && len(k) >= 3 && k != Key(s.Title) && !generic.MatchString(x.Title) && strings.HasPrefix(text, k) {
		return x.Ref, true
	}
	return found, false
}

// Plain is an episode's title without a remark at its end, such as "(Original Pilot)".
func Plain(title string) string {
	if m := remark.FindStringSubmatch(title); m != nil {
		return m[1]
	}
	return title
}

// Findable is what to search for to find a special by its name, or "" if the name is no help.
func (s *Series) Findable(r Ref) string {
	x := s.slot(r)
	if x == nil || r.Season != 0 {
		return ""
	}
	t := strings.TrimSpace(numbered.ReplaceAllString(Plain(x.Title), ""))
	if len(Key(t)) < 3 || Key(t) == Key(s.Title) || generic.MatchString(strings.ToLower(t)) {
		return ""
	}
	return Words(t)
}

// Label names a set of episodes briefly, as in "Season 1, episodes 1 to 8".
func Label(refs []Ref) string {
	refs = slices.Clone(refs)
	slices.SortFunc(refs, Ref.Compare)
	bySeason := map[int][]int{}
	var order []int
	for _, r := range refs {
		if bySeason[r.Season] == nil {
			order = append(order, r.Season)
		}
		bySeason[r.Season] = append(bySeason[r.Season], r.Number)
	}
	if len(order) == 0 {
		return ""
	}
	if len(order) > 1 {
		return fmt.Sprintf("%d episodes from %d seasons", len(refs), len(order))
	}
	name := fmt.Sprintf("Season %d", order[0])
	if order[0] == 0 {
		name = "Specials"
	}
	e := bySeason[order[0]]
	switch {
	case len(e) == 1:
		return fmt.Sprintf("%s, episode %d", name, e[0])
	case e[len(e)-1]-e[0] == len(e)-1:
		return fmt.Sprintf("%s, episodes %d to %d", name, e[0], e[len(e)-1])
	}
	return fmt.Sprintf("%s, %d episodes", name, len(e))
}

// Kind guesses how a show's releases are numbered.
func KindOf(s *adapter.Show) string {
	switch {
	case s.Language == "ja" && slices.Contains(s.Genres, "Animation"):
		return "anime"
	case s.Type == "Talk Show" || s.Type == "News":
		return "daily"
	}
	return "standard"
}

// Dotted is a date as release names write it, for searching.
func Dotted(date string) string {
	if t, err := time.Parse("2006-01-02", date); err == nil {
		return t.Format("2006 01 02")
	}
	return date
}
