// Package naming turns patterns such as "{Title} ({Year})" into folder and file names. The parts
// are spelled the way Sonarr and Radarr do, so their patterns can be used as they are.
package naming

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"cachearr/internal/files"
	"cachearr/internal/release"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const (
	Movies = "movies"
	Shows  = "shows"
	// Usual is the profile everything starts with.
	Usual = "everywhere"
)

// Profile says how folders and files are named, for movies or for shows.
type Profile struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Folder      string `json:"folder"`
	Season      string `json:"season"` // empty for movies
	File        string `json:"file"`
	Several     string `json:"several"` // a file with several episodes: range (E01-E03) or repeat (E01E02E03)
	Colon       string `json:"colon"`   // smart, dash or delete
	Spaces      string `json:"spaces"`  // what stands between words in file names: a space, a dot or an underscore
	BuiltIn     bool   `json:"builtIn"`
}

func BuiltIn(kind string) []Profile {
	const id = "{Title} ({Year}) {tmdb-{TmdbId}}"
	list := []Profile{
		{ID: Usual, Name: "Works everywhere", Description: "Read correctly by Plex, Silo, Emby and Jellyfin. A file keeps its name when a better release replaces it."},
		{ID: "detailed", Name: "Detailed", Description: "Adds the quality, sound and release group. Names change with every upgrade, and some media servers then treat the file as new."},
		{ID: "dots", Name: "Dots", Description: "Short names with dots in place of spaces, like releases have.", Spaces: "."},
		{ID: "original", Name: "Original release name", Description: "The file keeps the name it was released with. Names change with every upgrade."},
	}
	file := []string{id + " {edition-{Edition}}", id + " {edition-{Edition}} {[Quality Full]}{[HDR]}{[AudioCodec}{ AudioChannels]}{[VideoCodec]}{-Release Group}", "{CleanTitle} {Year} {Resolution} {Source}", "{Original Filename}"}
	if kind == Shows {
		const code = "S{season:00}E{episode:00}"
		file = []string{"{Title} ({Year}) - " + code + " - {Episode Title}", "{Title} ({Year}) - " + code + " - {Episode Title} {[Quality Full]}{[HDR]}{[AudioCodec}{ AudioChannels]}{[VideoCodec]}{-Release Group}", "{CleanTitle} {Year} " + code + " {Episode CleanTitle}", "{Original Filename}"}
	}
	for n := range list {
		p := &list[n]
		p.Kind, p.Folder, p.File, p.Several, p.Colon, p.BuiltIn = kind, id, file[n], "range", "smart", true
		if p.Spaces == "" {
			p.Spaces = " "
		}
		if kind == Shows {
			p.Season = "Season {season:00}"
		}
	}
	return list
}

// Facts is everything a name can hold.
type Facts struct {
	Title, Original, Rating, Collection string
	Year, TMDB, TVDB                    int
	IMDB                                string

	Season       int
	Episodes     []int // one, or several in the same file
	Absolute     []int
	Aired        string // 2026-12-28
	EpisodeTitle string

	Release string // its full name
	File    string // the video's own name in the release, without its extension
	Service string
	Part    int // of an episode in several files, or 0
}

// Part is something a pattern can hold, for the builder.
type Part struct {
	Group string `json:"group"`
	Token string `json:"token"`
	Help  string `json:"help"`
	Only  string `json:"only,omitempty"`  // movies or shows
	Files bool   `json:"files,omitempty"` // changes with the file, so a folder can't use it
}

var Parts = []Part{
	{"Title", "{Title}", "The title", "", false},
	{"Title", "{CleanTitle}", "The title without punctuation or accents", "", false},
	{"Title", "{TitleThe}", "The title with a leading “The” at the end", "", false},
	{"Title", "{Title OriginalTitle}", "The title in its original language", "", false},
	{"Title", "{Title First Character}", "The first letter, for sorting", "", false},
	{"Title", "{Year}", "The year it came out or started", "", false},
	{"Title", "{Collection}", "The collection a movie belongs to", Movies, false},
	{"Title", "{Certification}", "The age rating", "", false},
	{"IDs", "{TmdbId}", "Its number at TMDB", "", false},
	{"IDs", "{ImdbId}", "Its number at IMDb", "", false},
	{"IDs", "{TvdbId}", "Its number at TVDB", Shows, false},
	{"Episode", "{season:00}", "The season", Shows, false},
	{"Episode", "{episode:00}", "The episode", Shows, true},
	{"Episode", "{absolute:000}", "The episode counted from the first season", Shows, true},
	{"Episode", "{Air-Date}", "The date it aired", Shows, true},
	{"Episode", "{Episode Title}", "The episode's title", Shows, true},
	{"Episode", "{Episode CleanTitle}", "The same without punctuation or accents", Shows, true},
	{"File", "{Quality Full}", "Source, resolution and whether it's a proper", "", true},
	{"File", "{Resolution}", "The resolution", "", true},
	{"File", "{Source}", "Where it came from", "", true},
	{"File", "{Proper}", "Proper or repack", "", true},
	{"File", "{Edition}", "The edition, as in Director's Cut", "", true},
	{"File", "{HDR}", "HDR or Dolby Vision", "", true},
	{"File", "{VideoCodec}", "The video format", "", true},
	{"File", "{Bit Depth}", "10 or 8 bits, if the release says so", "", true},
	{"File", "{AudioCodec}", "The sound format", "", true},
	{"File", "{AudioChannels}", "As in 5.1", "", true},
	{"File", "{AudioLanguages}", "The languages the release says it has", "", true},
	{"File", "{3D}", "3D, if it is", "", true},
	{"Release", "{Release Group}", "Who released it", "", true},
	{"Release", "{Original Title}", "The release's full name", "", true},
	{"Release", "{Original Filename}", "The video's name in the release", "", true},
	{"Release", "{Service}", "The debrid service it's on", "", true},
}

// alias leads other spellings to ours.
var alias = map[string]string{
	"movieoriginaltitle": "titleoriginaltitle", "seriesoriginaltitle": "titleoriginaltitle", "releaseyear": "year", "editiontags": "edition", "qualityproper": "proper",
	"videodynamicrange": "hdr", "videodynamicrangetype": "hdr", "videobitdepth": "bitdepth", "dynamicrange": "hdr", "qualitytitle": "qualitytitle",
}

// foreign are parts of Sonarr and Radarr that Cachearr has nothing for.
var foreign = []string{"customformats", "customformat", "releasehash", "tvmazeid", "subtitlelanguages", "subtitlelanguagesall", "seriestype", "simple", "full", "qualityreal", "imdbrating", "releasetype", "audiolanguagesall"}

func squash(s string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, s))
}

func canonical(s string) string {
	k := squash(s)
	if a, ok := alias[k]; ok {
		return a
	}
	for _, p := range []string{"mediainfo", "movie", "series"} {
		if rest, ok := strings.CutPrefix(k, p); ok && rest != "" {
			k = rest
			break
		}
	}
	if a, ok := alias[k]; ok {
		return a
	}
	return k
}

// known holds every part by its canonical name.
var known = map[string]Part{"qualitytitle": {Files: true}, "titleyear": {}}

func init() {
	for _, p := range Parts {
		name, _, _ := strings.Cut(p.Token, ":")
		known[canonical(name)] = p
	}
}

// piece is plain text, a part, or a group in braces that disappears when a part in it is empty.
type piece struct {
	text           string
	token, raw     string
	before, after  string
	format         string
	inner          []piece
	isPart, isWrap bool
}

var (
	partRE  = regexp.MustCompile(`^([ ._\-\[(]*)([A-Za-z0-9]+(?:[ ._\-]+[A-Za-z0-9]+)*)(?::([^{}]*))?([ ._\-\])]*)$`)
	padRE   = regexp.MustCompile(`^0+$`)
	lettRE  = regexp.MustCompile(`[A-Za-z]+$`)
	emptyRE = regexp.MustCompile(`\(\s*\)|\[\s*\]|\{\s*\}`)
	dashRE  = regexp.MustCompile(`( -)+ - `)
	badRE   = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	dotsRE  = regexp.MustCompile(`\.{2,}`)
	unders  = regexp.MustCompile(`_{2,}`)
)

func parse(s string) ([]piece, error) {
	var out []piece
	text := func(t string) {
		if t != "" {
			out = append(out, piece{text: t})
		}
	}
	for s != "" {
		a := strings.IndexByte(s, '{')
		if a < 0 {
			if strings.Contains(s, "}") {
				return nil, fmt.Errorf("There's a } without a { before it.")
			}
			text(s)
			break
		}
		if strings.Contains(s[:a], "}") {
			return nil, fmt.Errorf("There's a } without a { before it.")
		}
		text(s[:a])
		depth, b := 0, -1
		for n := a; n < len(s) && b < 0; n++ {
			switch s[n] {
			case '{':
				depth++
			case '}':
				if depth--; depth == 0 {
					b = n
				}
			}
		}
		if b < 0 {
			return nil, fmt.Errorf("There's a { without a } after it.")
		}
		in := s[a+1 : b]
		s = s[b+1:]
		if strings.Contains(in, "{") {
			inner, err := parse(in)
			if err != nil {
				return nil, err
			}
			out = append(out, piece{inner: inner, isWrap: true})
			continue
		}
		m := partRE.FindStringSubmatch(in)
		if m == nil {
			return nil, fmt.Errorf("Cachearr can't read {%s}.", in)
		}
		out = append(out, piece{isPart: true, token: canonical(m[2]), raw: m[2], before: m[1], format: m[3], after: m[4]})
	}
	return out, nil
}

// each visits every part of a pattern.
func each(list []piece, f func(piece)) {
	for _, p := range list {
		if p.isPart {
			f(p)
		}
		each(p.inner, f)
	}
}

type namer struct {
	Profile
	Facts
	details *details
}

type details struct {
	info  release.Info
	extra release.Extras
}

// about reads the release's name, once, and only for a pattern that needs it: it takes a while.
func (n *namer) about() *details {
	if n.details == nil {
		var i release.Info
		if n.Kind == Shows {
			i, _ = release.ParseShow(n.Release)
		} else {
			i = release.Parse(n.Release)
		}
		n.details = &details{i, i.Extras()}
	}
	return n.details
}

func strip(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	if x, _, err := transform.String(t, s); err == nil {
		s = x
	}
	s = strings.NewReplacer("&", "and", "'", "", "’", "").Replace(s)
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

func last(s string) string {
	for _, a := range []string{"The ", "A ", "An "} {
		if len(s) > len(a) && strings.EqualFold(s[:len(a)], a) {
			return s[len(a):] + ", " + s[:len(a)-1]
		}
	}
	return s
}

func num(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (n *namer) quality(proper bool) string {
	src := map[string]string{"BluRay": "Bluray", "WEB-DL": "WEBDL"}[n.about().info.Source]
	if src == "" {
		src = n.about().info.Source
	}
	out := src
	if n.about().info.Resolution > 0 {
		out = strings.TrimPrefix(src+"-"+n.resolution(), "-")
	}
	if proper && out != "" && n.about().extra.Proper != "" {
		out += " " + n.about().extra.Proper
	}
	return out
}

func (n *namer) resolution() string {
	if n.about().info.Resolution == 0 {
		return ""
	}
	return strconv.Itoa(n.about().info.Resolution) + "p"
}

func (n *namer) value(token string) string {
	switch token {
	case "title":
		return n.Title
	case "cleantitle":
		return strip(n.Title)
	case "titlethe":
		return last(n.Title)
	case "titleyear":
		if n.Year == 0 {
			return n.Title
		}
		return fmt.Sprintf("%s (%d)", n.Title, n.Year)
	case "titleoriginaltitle":
		if n.Original == "" {
			return n.Title
		}
		return n.Original
	case "titlefirstcharacter":
		s := strings.ToUpper(strip(strings.TrimSuffix(last(n.Title), ", The")))
		if s == "" {
			return "_"
		}
		if r := []rune(s)[0]; unicode.IsLetter(r) {
			return string(r)
		}
		return "0-9"
	case "year":
		return num(n.Year)
	case "collection":
		return n.Collection
	case "certification":
		return n.Rating
	case "tmdbid":
		return num(n.TMDB)
	case "tvdbid":
		return num(n.TVDB)
	case "imdbid":
		return n.IMDB
	case "airdate":
		return n.Aired
	case "episodetitle":
		return n.EpisodeTitle
	case "episodecleantitle":
		return strip(n.EpisodeTitle)
	case "qualityfull":
		return n.quality(true)
	case "qualitytitle":
		return n.quality(false)
	case "resolution":
		return n.resolution()
	case "source":
		return n.about().info.Source
	case "proper":
		return n.about().extra.Proper
	case "edition":
		return n.about().extra.Edition
	case "hdr":
		return map[string]string{"DV + HDR": "DV HDR10", "DV": "DV", "HDR": "HDR10"}[n.about().info.HDR]
	case "videocodec":
		return n.about().extra.Video
	case "bitdepth":
		return n.about().extra.Bits
	case "audiocodec":
		return n.about().extra.Audio
	case "audiochannels":
		return n.about().extra.Channels
	case "audiolanguages":
		var out []string
		for _, l := range n.about().info.Languages {
			if t, err := language.Parse(l); err == nil && display.English.Languages().Name(t) != "" {
				out = append(out, strings.ToUpper(l))
			}
		}
		return strings.Join(out, "+")
	case "3d":
		if n.about().info.ThreeD {
			return "3D"
		}
	case "releasegroup":
		return n.about().info.Group
	case "originaltitle":
		return n.Release
	case "originalfilename":
		return n.Facts.File
	case "service":
		return n.Service
	}
	return ""
}

func (n *namer) safe(s string) string {
	if s == "" {
		return ""
	}
	switch n.Colon {
	case "dash":
		s = strings.ReplaceAll(s, ":", "-")
	case "delete":
		s = strings.ReplaceAll(s, ":", "")
	}
	return files.Name(s)
}

// limits shorten the longest parts, for names too long for a disk.
type limits struct{ title, episode, release int }

func (n *namer) render(list []piece, l limits) (string, bool) {
	out, full := "", true
	for _, p := range list {
		switch {
		case p.isWrap:
			if s, ok := n.render(p.inner, l); ok {
				out += "{" + s + "}"
			}
		case !p.isPart:
			out += p.text
		case p.token == "season" || p.token == "episode" || p.token == "absolute":
			nums := map[string][]int{"season": {n.Facts.Season}, "episode": n.Episodes, "absolute": n.Absolute}[p.token]
			if len(nums) == 0 {
				full = false
				continue
			}
			pad := func(x int) string {
				w := 1
				if padRE.MatchString(p.format) {
					w = len(p.format)
				}
				return fmt.Sprintf("%0*d", w, x)
			}
			lead := ""
			if p.token == "episode" {
				lead = lettRE.FindString(out)
			}
			s := pad(nums[0])
			if rest := nums[1:]; len(rest) > 0 {
				if n.Several == "repeat" {
					for _, x := range rest {
						if lead == "" {
							s += "-"
						}
						s += lead + pad(x)
					}
				} else {
					s += "-" + lead + pad(rest[len(rest)-1])
				}
			}
			out += p.before + s + p.after
		default:
			v := n.safe(n.value(p.token))
			if v == "" {
				full = false
				continue
			}
			switch p.token {
			case "title", "cleantitle", "titlethe", "titleyear", "titleoriginaltitle", "collection":
				v = clip(v, l.title)
			case "episodetitle", "episodecleantitle":
				v = clip(v, l.episode)
			case "originaltitle", "originalfilename":
				v = clip(v, l.release)
			}
			if w, err := strconv.Atoi(p.format); err == nil && !padRE.MatchString(p.format) && w > 0 {
				v = clip(v, w)
			}
			if letters := strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) {
					return r
				}
				return -1
			}, p.raw); letters == strings.ToLower(letters) && letters != "" {
				v = strings.ToLower(v)
			} else if letters == strings.ToUpper(letters) && len(letters) > 3 {
				v = strings.ToUpper(v)
			}
			if i := strings.IndexAny(p.raw, "._-"); i >= 0 {
				v = strings.ReplaceAll(v, " ", p.raw[i:i+1])
			}
			out += p.before + v + p.after
		}
	}
	return out, full
}

func clip(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	for len(s) > n {
		r := []rune(s)
		s = string(r[:len(r)-1])
	}
	return strings.TrimRight(s, " .")
}

func tidy(s string) string {
	for old := ""; old != s; {
		old = s
		s = emptyRE.ReplaceAllString(s, "")
	}
	s = strings.Join(strings.Fields(s), " ")
	s = dashRE.ReplaceAllString(s, " - ")
	return strings.Trim(s, " -_.")
}

// longest leaves room for an extension, and for what subtitles add to a name. Disks allow 255.
const longest = 215

func (n *namer) name(pattern string) string {
	list, err := parse(pattern)
	if err != nil {
		return ""
	}
	s := ""
	for _, l := range []limits{{150, 150, 200}, {110, 80, 150}, {80, 40, 100}, {40, 20, 60}} {
		out, _ := n.render(list, l)
		if s = tidy(out); len(s) <= longest {
			return s
		}
	}
	return clip(s, longest)
}

func (p Profile) with(f Facts) *namer { return &namer{Profile: p, Facts: f} }

// FolderName names the folder of a movie or show.
func (p Profile) FolderName(f Facts) string {
	if s := p.with(f).name(p.Folder); s != "" {
		return s
	}
	return fmt.Sprintf("%s {tmdb-%d}", files.Name(f.Title), f.TMDB)
}

// SeasonName names a season's folder.
func (p Profile) SeasonName(f Facts) string {
	if s := p.with(f).name(p.Season); s != "" {
		return s
	}
	return fmt.Sprintf("Season %02d", f.Season)
}

// Code is as in S01E01, or S01E01-E02 for a file with several episodes.
func Code(season int, episodes []int) string {
	if len(episodes) == 0 {
		return fmt.Sprintf("S%02d", season)
	}
	s := fmt.Sprintf("S%02dE%02d", season, episodes[0])
	if n := len(episodes); n > 1 {
		s += fmt.Sprintf("-E%02d", episodes[n-1])
	}
	return s
}

// FileName names a video, without its extension.
func (p Profile) FileName(f Facts) string {
	if f.Part == 0 {
		return p.fileName(f)
	}
	return Parted(p.fileName(f), f.Part)
}

// partIn is how media servers find the number of a part. They take the first one in a name.
var partIn = regexp.MustCompile(`(?i)((?:^|[.\-_\s])(?:cd|disc|part|part|pt)[._\-\s]?)(\d{1,2})($|[.\-_\s])`)

// Parted ends a name with the number of a part. A "Part 2" in the episode's title is written out, so
// it isn't taken for that number.
func Parted(name string, n int) string {
	name = partIn.ReplaceAllStringFunc(name, func(s string) string {
		m := partIn.FindStringSubmatch(s)
		words := []string{"Zero", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten"}
		if k, _ := strconv.Atoi(m[2]); k < len(words) {
			return m[1] + words[k] + m[3]
		}
		return m[1] + "No" + m[2] + m[3]
	})
	return name + " - pt" + strconv.Itoa(n)
}

func (p Profile) fileName(f Facts) string {
	n := p.with(f)
	s := n.name(p.File)
	if p.Kind == Shows && s != "" && f.Aired == "" && p.uses("airdate") && !p.uses("episode") {
		s += " - " + Code(f.Season, f.Episodes)
	}
	if s == "" {
		s = files.Name(f.Title)
		if p.Kind == Shows {
			s += " - " + Code(f.Season, f.Episodes)
		}
	}
	switch p.Spaces {
	case ".":
		s = strings.Trim(dotsRE.ReplaceAllString(strings.ReplaceAll(strings.ReplaceAll(s, " - ", "."), " ", "."), "."), ".")
	case "_":
		s = unders.ReplaceAllString(strings.ReplaceAll(s, " ", "_"), "_")
	}
	return s
}

func (p Profile) uses(token string) bool {
	found := false
	list, _ := parse(p.File)
	each(list, func(x piece) { found = found || x.token == token })
	return found
}

// Problems says what's wrong with a profile, by field.
func (p Profile) Problems() map[string]string {
	bad := map[string]string{}
	has := func(field, pattern string, inFolder bool, ask func(map[string]bool) string) {
		if strings.TrimSpace(pattern) == "" {
			bad[field] = "Enter a pattern."
			return
		}
		if len(pattern) > 400 {
			bad[field] = "This pattern is too long."
			return
		}
		list, err := parse(pattern)
		if err != nil {
			bad[field] = err.Error()
			return
		}
		seen := map[string]bool{}
		each(list, func(x piece) {
			k, ok := known[x.token]
			seen[x.token] = true
			switch {
			case bad[field] != "":
			case slices.Contains(foreign, x.token):
				bad[field] = "Cachearr has nothing to put in {" + x.raw + "}. Take it out."
			case !ok:
				bad[field] = "Cachearr doesn't know {" + x.raw + "}."
			case k.Only != "" && k.Only != p.Kind:
				bad[field] = "{" + x.raw + "} is only for " + map[string]string{Movies: "movies", Shows: "shows"}[k.Only] + "."
			case inFolder && k.Files:
				bad[field] = "{" + x.raw + "} can change with the file, so a folder can't use it."
			case field == "folder" && x.token == "season":
				bad[field] = "A show has one folder, so it can't use {" + x.raw + "}."
			}
		})
		var check func([]piece)
		check = func(list []piece) {
			for _, x := range list {
				if m := badRE.FindString(x.text); m != "" && bad[field] == "" {
					bad[field] = "Names can't hold " + m + " on every system. Take it out."
				}
				check(x.inner)
			}
		}
		check(list)
		if bad[field] == "" {
			if s := ask(seen); s != "" {
				bad[field] = s
			}
		}
	}
	any := func(m map[string]bool, names ...string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return m[n] })
	}
	id := []string{"title", "cleantitle", "titlethe", "titleyear", "titleoriginaltitle", "tmdbid", "imdbid", "tvdbid"}
	has("folder", p.Folder, true, func(m map[string]bool) string {
		if !any(m, id...) {
			return "Add the title or an ID, or every folder would get the same name."
		}
		return ""
	})
	has("file", p.File, false, func(m map[string]bool) string {
		switch {
		case p.Kind == Movies && !any(m, append(id, "originaltitle", "originalfilename")...):
			return "Add the title, an ID or the original name."
		case p.Kind == Shows && !(m["season"] && m["episode"]) && !any(m, "airdate", "absolute", "originalfilename"):
			return "Add the season and the episode, or every episode would get the same name."
		}
		return ""
	})
	if p.Kind == Shows {
		has("season", p.Season, true, func(m map[string]bool) string {
			if !m["season"] {
				return "Add the season's number."
			}
			return ""
		})
	}
	if !slices.Contains([]string{"range", "repeat"}, p.Several) {
		bad["several"] = "Choose how to name files with several episodes."
	}
	if !slices.Contains([]string{"smart", "dash", "delete"}, p.Colon) {
		bad["colon"] = "Choose what to do with colons."
	}
	if !slices.Contains([]string{" ", ".", "_"}, p.Spaces) {
		bad["spaces"] = "Choose what stands between words."
	}
	return bad
}

// Steady reports whether a file keeps its name when another release replaces it.
func (p Profile) Steady() bool {
	list, _ := parse(p.File)
	steady := true
	each(list, func(x piece) {
		if k := known[x.token]; k.Files && k.Group != "Episode" && x.token != "edition" {
			steady = false
		}
	})
	return steady
}

var innerRE = regexp.MustCompile(`\{[^{}]*\}`)

// Adopt takes the parts out of a pattern that Cachearr has nothing for, and names them.
func Adopt(pattern string) (string, []string) {
	var gone []string
	pattern = innerRE.ReplaceAllStringFunc(pattern, func(s string) string {
		m := partRE.FindStringSubmatch(s[1 : len(s)-1])
		if m != nil {
			if _, ok := known[canonical(m[2])]; ok {
				return s
			}
		}
		gone = append(gone, s)
		return ""
	})
	return tidy(pattern), gone
}

// Resolution is as in 1080p.
func Resolution(i release.Info) string { return (&namer{details: &details{info: i}}).resolution() }
