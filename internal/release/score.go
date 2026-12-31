package release

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"cachearr/internal/adapter"
)

type sizeRange struct{ low, high float64 } // MB per minute

// points is how a built-in profile values each thing a name can state.
type points struct {
	resolution map[int]int
	source     map[string]int
	sizes      map[int]sizeRange
	hdr        map[string]int
	codec      map[string]int
}

var bases = map[string]points{
	"best4k": {
		resolution: map[int]int{2160: 40, 1080: 30, 720: 15},
		source:     map[string]int{"Remux": 20, "BluRay": 18, "WEB-DL": 16, "WEBRip": 12, "HDTV": 5, "DVD": 3, "": 6},
		sizes:      map[int]sizeRange{2160: {100, 700}, 1080: {25, 300}, 720: {12, 80}, 0: {4, 40}},
		hdr:        map[string]int{"DV + HDR": 8, "HDR": 6, "DV": 2}, codec: map[string]int{"H.265": 4, "H.264": 3, "AV1": 2, "": 1}},
	"moderate4k": {
		resolution: map[int]int{2160: 40, 1080: 30, 720: 15},
		source:     map[string]int{"WEB-DL": 20, "BluRay": 20, "WEBRip": 14, "Remux": 8, "HDTV": 5, "DVD": 3, "": 6},
		sizes:      map[int]sizeRange{2160: {50, 220}, 1080: {20, 130}, 720: {10, 60}, 0: {4, 30}},
		hdr:        map[string]int{"DV + HDR": 8, "HDR": 7, "DV": 2}, codec: map[string]int{"H.265": 4, "H.264": 3, "AV1": 2, "": 1}},
	"balanced": {
		resolution: map[int]int{1080: 40, 2160: 28, 720: 24, 480: 4},
		source:     map[string]int{"BluRay": 20, "WEB-DL": 19, "WEBRip": 14, "Remux": 12, "HDTV": 6, "DVD": 3, "": 6},
		sizes:      map[int]sizeRange{2160: {60, 250}, 1080: {20, 130}, 720: {10, 60}, 0: {4, 30}},
		hdr:        map[string]int{"DV + HDR": 4, "HDR": 4, "": 4}, codec: map[string]int{"H.264": 4, "H.265": 3, "AV1": 1, "": 1}},
	"small": {
		resolution: map[int]int{720: 40, 1080: 34, 480: 22, 2160: 5},
		source:     map[string]int{"WEB-DL": 20, "WEBRip": 18, "BluRay": 18, "HDTV": 8, "DVD": 6, "Remux": 2, "": 8},
		sizes:      map[int]sizeRange{2160: {30, 90}, 1080: {6, 25}, 720: {4, 15}, 0: {2, 9}},
		hdr:        map[string]int{"": 4, "HDR": 3, "DV + HDR": 3}, codec: map[string]int{"H.265": 4, "AV1": 3, "H.264": 2, "": 1}},
}

// BuiltIn returns the profiles as they come, safe for the caller to change.
func BuiltIn() []Profile {
	cam := func() []Rule { return []Rule{{Kind: "source", Value: "CAM", Block: true}} }
	return []Profile{
		{ID: "best4k", Name: "4K - Best", Description: "The highest quality available. Uses 1080p or lower only when there's no good 4K.", Base: "best4k", MaxGB: 120, Highest: 2160, Target: EnoughPoints, Preferred: []string{}, Rules: cam(), BuiltIn: true},
		{ID: "moderate4k", Name: "4K - Moderate", Description: "4K at a sensible size. Uses 1080p or lower only when there's no good 4K.", Base: "moderate4k", MaxGB: 40, Highest: 2160, Target: EnoughPoints, Preferred: []string{}, Rules: cam(), BuiltIn: true},
		{ID: "balanced", Name: "1080p - Balanced", Description: "Good 1080p at a sensible size. Plays almost anywhere.", Base: "balanced", MaxGB: 20, Highest: 1080, Target: EnoughPoints, Preferred: []string{}, Rules: cam(), BuiltIn: true},
		{ID: "small", Name: "Low Bandwidth - Smallest Files", Description: "For slow connections. Prefers small 720p files.", Base: "small", MaxGB: 6, Highest: 1080, Target: EnoughPoints, Preferred: []string{}, Rules: cam(), BuiltIn: true},
	}
}

// Best is the most points a release can get before counting whether it's cached.
func (p Profile) Best() int {
	w := bases[p.Base]
	n := best(w.resolution) + best(w.source) + 10 + best(w.hdr) + 6 + best(w.codec)
	if len(p.Preferred) > 0 {
		n += groupPoints
	}
	return n
}

// best is the most a profile can give for one factor, so totals show what's reachable.
func best[K comparable](from map[K]int) int {
	n := 0
	for _, v := range from {
		n = max(n, v)
	}
	return n
}

type Point struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Got   int    `json:"got"`
	Max   int    `json:"max"`
}

type Verdict struct {
	Info     Info
	Points   []Point
	Rejected string // why a hard rule turned it down, empty if allowed
	Blocked  bool   // turned down only by the profile's own block list
}

func (v *Verdict) Score() int {
	n := 0
	for _, p := range v.Points {
		n += p.Got
	}
	return n
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// Judge checks a release against a movie and scores it.
func Judge(r adapter.Release, m *adapter.Movie, p Profile, languages []string) Verdict {
	i := Parse(r.Title)
	v := Verdict{Info: i}
	if v.Rejected = reject(r, i, m, p, languages); v.Rejected == "" {
		v.grade(r.Size, m.Runtime, p)
	}
	return v
}

// grade applies the profile's blocks, points and penalties.
func (v *Verdict) grade(bytes int64, runtime int, p Profile) {
	i := v.Info
	for _, b := range p.Rules {
		if b.Block && b.matches(i) {
			v.Rejected, v.Blocked = "Blocked by "+p.Name+": "+b.Label()+".", true
			return
		}
	}
	if no := p.outside(i.Resolution); no != "" {
		v.Rejected, v.Blocked = "Blocked by "+p.Name+": "+no+".", true
		return
	}
	w := bases[p.Base]
	res := "Not stated"
	if i.Resolution > 0 {
		res = fmt.Sprintf("%dp", i.Resolution)
	}
	real := i.Resolution
	if i.Upscaled { // software adds pixels, not detail, and any HDR is made up too
		real = map[int]int{2160: 1080, 1080: 720, 720: 480}[i.Resolution]
		res += ", upscaled"
	}
	size, shape := sizePoints(bytes, real, runtime, w)
	light := Point{"HDR", or(i.HDR, "None stated"), w.hdr[i.HDR], best(w.hdr)}
	if i.Upscaled && i.HDR != "" {
		light.Value, light.Got = i.HDR+", not original", 0
	}
	v.Points = []Point{
		{"Resolution", res, w.resolution[real], best(w.resolution)},
		{"Source", or(i.Source, "Not stated"), w.source[i.Source], best(w.source)},
		{"Size", shape, size, 10},
		light,
		{"Audio", or(i.Audio, "Not stated"), map[string]int{"Atmos": 6, "Lossless": 6, "Surround": 4, "Stereo": 1, "": 2}[i.Audio], 6},
		{"Video format", or(i.Codec, "Not stated"), w.codec[i.Codec], best(w.codec)},
	}
	if len(p.Preferred) > 0 {
		g := Point{"Release group", or(i.Group, "Not stated"), 0, groupPoints}
		if n := slices.IndexFunc(p.Preferred, i.by); n >= 0 {
			g.Value, g.Got = p.Preferred[n]+", preferred", groupPoints
		}
		v.Points = append(v.Points, g)
	}
	for _, b := range p.Rules {
		if !b.Block && b.matches(i) {
			v.Points = append(v.Points, Point{"Penalty", b.Label(), -b.Points, 0})
		}
	}
}

func Gigabytes(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/1e9) }

func sizePoints(size int64, resolution, runtime int, p points) (int, string) {
	if size <= 0 {
		return 2, "Not stated"
	}
	if runtime <= 0 {
		return 5, Gigabytes(size)
	}
	r, ok := p.sizes[resolution]
	if !ok {
		r = p.sizes[0]
	}
	rate := float64(size) / 1e6 / float64(runtime)
	// A size only just outside the range rounds to full points and needs no remark.
	if n := int(math.Round(10 * rate / r.low)); n < 10 {
		return n, Gigabytes(size) + ", small for its length"
	}
	if n := int(math.Round(10 * r.high / rate)); n < 10 {
		return n, Gigabytes(size) + ", larger than needed"
	}
	return 10, Gigabytes(size)
}

func reject(r adapter.Release, i Info, m *adapter.Movie, p Profile, languages []string) string {
	sameID := m.TMDB > 0 && r.TMDB == m.TMDB || r.IMDB > 0 && fmt.Sprintf("tt%07d", r.IMDB) == m.IMDB
	switch {
	case i.TV:
		return "This is a TV show."
	case i.Pack:
		return "This is a set of several movies."
	case r.TMDB > 0 && m.TMDB > 0 && r.TMDB != m.TMDB:
		return "The indexer says this is a different movie."
	case !matches(i, m):
		return "The title doesn't match."
	case i.Year == 0 && !sameID:
		return "The name has no year, so it could be another movie."
	case i.Year != 0 && !yearOK(i.Year, m, sameID):
		return fmt.Sprintf("This is the %d movie, not the %d one.", i.Year, m.Year)
	case i.ThreeD:
		return "This is a 3D version."
	case i.Disc:
		return "This is a disc image, not a single video file."
	case float64(r.Size) > p.MaxGB*1e9:
		return fmt.Sprintf("%s is over this profile's %g GB limit.", Gigabytes(r.Size), p.MaxGB)
	case r.Size > 0 && m.Runtime > 40 && float64(r.Size)/1e6/float64(m.Runtime) < 1.5:
		return "Too small to be the whole movie."
	case !heard(i, m.Language, languages):
		return foreign(i)
	}
	return ""
}

func matches(i Info, m *adapter.Movie) bool {
	mine := i.titles()
	for _, t := range append([]string{m.Title, m.Original}, m.Aliases...) {
		if k := Key(t); k != "" && slices.Contains(mine, k) {
			return true
		}
	}
	return false
}

// yearOK allows the years of the movie's own releases, which can differ by country.
func yearOK(y int, m *adapter.Movie, sameID bool) bool {
	for _, d := range []string{m.Cinema, m.Digital} {
		if len(d) >= 4 && d[:4] == fmt.Sprint(y) && y-m.Year >= -1 && y-m.Year <= 1 {
			return true
		}
	}
	return y == m.Year || sameID && y-m.Year >= -1 && y-m.Year <= 1
}

func foreign(i Info) string {
	return "The audio is in another language (" + strings.Join(i.Languages, ", ") + ")."
}

// heard reports whether the audio is acceptable. Names that don't say are given the benefit of the doubt.
func heard(i Info, original string, languages []string) bool {
	if len(i.Languages) == 0 || i.Multi {
		return true
	}
	for _, l := range i.Languages {
		if l == original || slices.Contains(languages, l) {
			return true
		}
	}
	return false
}

var videoExt = []string{".mkv", ".mp4", ".m4v", ".avi", ".ts", ".m2ts", ".mov", ".wmv", ".webm", ".mpg", ".mpeg"}

func isVideo(name string) bool {
	n := strings.ToLower(name)
	return slices.ContainsFunc(videoExt, func(e string) bool { return strings.HasSuffix(n, e) })
}

// Locate finds a file in another list of the same release. Services and mounts don't always agree on
// the folders, so the one whose path has the most in common from the end is it.
func Locate(list []adapter.File, f adapter.File) (best adapter.File, ok bool) {
	top, tie := 0, false
	for _, o := range list {
		a, b, n := strings.Split(f.Name, "/"), strings.Split(o.Name, "/"), 0
		for n < len(a) && n < len(b) && strings.EqualFold(a[len(a)-1-n], b[len(b)-1-n]) {
			n++
		}
		if n == 0 {
			continue
		}
		n *= 2
		if o.Size == f.Size {
			n++
		}
		if n > top {
			best, top, tie = o, n, false
		} else if n == top {
			tie = true
		}
	}
	return best, top > 0 && !tie
}

// Chosen finds the files a person matched in a list of the same release.
// Of an episode in several, all have to be there.
func Chosen(list []adapter.File, want map[Ref][]adapter.File) map[Ref][]adapter.File {
	out := map[Ref][]adapter.File{}
	for r, parts := range want {
		var all []adapter.File
		for _, f := range parts {
			if o, ok := Locate(list, f); ok {
				all = append(all, o)
			}
		}
		if len(all) == len(parts) {
			out[r] = all
		}
	}
	return out
}

// MainVideo picks the movie from a release's files, or explains why it can't.
func MainVideo(files []adapter.File, m *adapter.Movie) (adapter.File, string) {
	var videos []adapter.File
	for _, f := range files {
		if isVideo(f.Name) {
			videos = append(videos, f)
		}
	}
	if len(videos) == 0 {
		if slices.ContainsFunc(files, func(f adapter.File) bool { return strings.HasSuffix(strings.ToLower(f.Name), ".rar") }) {
			return adapter.File{}, "The movie is packed inside an archive."
		}
		return adapter.File{}, "It has no video file."
	}
	slices.SortStableFunc(videos, func(a, b adapter.File) int {
		switch {
		case a.Size > b.Size:
			return -1
		case a.Size < b.Size:
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	if len(videos) == 1 || videos[1].Size < videos[0].Size/2 {
		return videos[0], ""
	}
	var ours []adapter.File
	for _, f := range videos {
		if f.Size < videos[0].Size/4 {
			continue
		}
		n := f.Name[strings.LastIndex(f.Name, "/")+1:]
		if i := Parse(n[:strings.LastIndex(n, ".")]); matches(i, m) && (i.Year == 0 || yearOK(i.Year, m, false)) {
			ours = append(ours, f)
		}
	}
	if len(ours) == 1 {
		return ours[0], ""
	}
	return adapter.File{}, "It has several large videos, and it isn't clear which is the movie."
}

// IsVideo goes by the file's name.
func IsVideo(name string) bool { return isVideo(name) }

// Rate scores a file someone else chose, whatever the profile would rule out.
func Rate(name string, size int64, runtime int, p Profile, show bool) (Info, []Point, int) {
	v := Verdict{Info: Parse(name)}
	if show {
		v.Info, _ = ParseShow(name)
	}
	p.Highest, p.Lowest = 0, 0
	p.Rules = slices.DeleteFunc(slices.Clone(p.Rules), func(r Rule) bool { return r.Block })
	v.grade(size, runtime, p)
	return v.Info, v.Points, v.Score()
}

// JudgeEvent scores a release of a sports event, which was matched to it by its name already.
func JudgeEvent(r adapter.Release, runtime int, p Profile) Verdict {
	v := Verdict{Info: Parse(r.Title)}
	switch {
	case v.Info.Disc:
		v.Rejected = "This is a disc image, not a single video file."
	case float64(r.Size) > p.MaxGB*1e9:
		v.Rejected = fmt.Sprintf("%s is over this profile's %g GB limit.", Gigabytes(r.Size), p.MaxGB)
	case r.Size > 0 && runtime > 40 && float64(r.Size)/1e6/float64(runtime) < 1.5:
		v.Rejected = "Too small to be the whole event."
	default:
		v.grade(r.Size, runtime, p)
	}
	return v
}
