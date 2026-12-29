// Package release reads release names and decides which one is the best pick.
package release

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Info is what a release name says about itself.
type Info struct {
	Title      string
	Year       int
	Resolution int    // 2160, 1080, 720, 480, or 0 if not stated
	Source     string // Remux, BluRay, WEB-DL, WEBRip, HDTV, DVD, CAM
	Codec      string // H.265, H.264, AV1, Old
	HDR        string // "DV + HDR", DV, HDR
	Audio      string // Atmos, Lossless, Surround, Stereo
	Group      string
	Languages  []string // stated audio languages, as "fr"
	Multi      bool     // several audio languages
	TV, Pack   bool
	ThreeD     bool
	Upscaled   bool   // enlarged by software, so it's no better than the next lower resolution
	Disc       bool   // a disc image or folder, not one video file
	tags       string // everything after the title
	ran        bool   // the year is the first of several, as in "(2019-20)"
	since      int    // for a show, the year it started, where a first season gives it
}

func re(s string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + s) }

var (
	site    = re(`^\s*(\[[^\]]*\]|www\.\S+\s*-?)\s*`)
	year    = re(`\b(19[0-9]{2}|20[0-9]{2})\b`)
	tag     = re(`\b(2160p|1080[pi]|720p|576p|480p|4k|uhd|blu-?ray|b[dr]-?rip|web-?dl|web-?rip|web|hdtv|dvd-?rip|dvd|hd-?rip|remux|x26[45]|h ?26[45]|hevc|avc|xvid|cam|camrip|hdcam|telesync|hdts|tc|ts|telecine|screener|dvdscr)\b`)
	edition = re(`[\s(\[]*\b(extended|unrated|uncut|remastered|theatrical|directors? cut|director s cut|final cut|special edition|collectors edition|criterion( collection)?|imax|open matte|anniversary edition|\d+th anniversary)\b.*$`)
	tv      = re(`\bs\d{1,2}(\s?e\d{1,3})?\b|\bseason \d|\b\d{1,2}x\d{2}\b`)
	pack    = re(`\b(trilogy|duology|quadrilogy|anthology|\d+ (movies|films)|movie collection|film collection|(19|20)\d\d ?- ?(19|20)\d\d)\b`)
	pack2   = re(`\bcollection\b`)
	crit    = re(`criterion collection`)
	group   = re(`-([a-z0-9]{2,20})(\[[^\]]*\])?(\.(mkv|mp4|avi))?$`)
	junk    = re(`^(dl|rip|ray|hd|ma|x|es|265|264|1080p|720p|2160p)$`)
	spaces  = regexp.MustCompile(`\s+`)
)

type rule struct {
	re   *regexp.Regexp
	name string
}

func pick(s string, rules []rule) string {
	for _, r := range rules {
		if r.re.MatchString(s) {
			return r.name
		}
	}
	return ""
}

var (
	sources = []rule{
		{re(`\b(cam|camrip|hd ?cam|hqcam|ts|hd ?ts|telesync|tc|hd ?tc|telecine|screener|dvdscr|scr|bdscr|pre ?dvd(rip)?)\b`), "CAM"},
		{re(`\b(bd|uhd|blu ?ray|dvd)? ?remux\b`), "Remux"},
		{re(`\bweb ?rip\b`), "WEBRip"},
		{re(`\bweb( ?dl)?\b`), "WEB-DL"},
		{re(`\b(blu ?ray|b[dr] ?rip|bdmux|bd)\b`), "BluRay"},
		{re(`\b(hdtv|pdtv|dsr|tvrip|satrip)\b`), "HDTV"},
		{re(`\b(dvd ?rip|dvd(5|9)?|dvdmux)\b`), "DVD"},
		{re(`\b(hd ?rip)\b`), "WEBRip"},
	}
	codecs = []rule{
		{re(`\b(x ?265|h ?265|hevc)\b`), "H.265"}, {re(`\bav1\b`), "AV1"},
		{re(`\b(x ?264|h ?264|avc)\b`), "H.264"}, {re(`\b(xvid|divx|mpeg ?2|vc ?1)\b`), "Old"},
	}
	audios = []rule{
		{re(`\batmos\b`), "Atmos"}, {re(`\b(truehd|dts ?hd ?ma|dts ?hd|dts ?x|flac|pcm|lpcm)\b`), "Lossless"},
		{re(`\b(ddp?\+?|e?ac ?-?3|dts|aac|ddpa?)? ?(5 1|7 1|6ch|8ch)\b|\b(dts|e?ac ?3|ddp|dd5|ddp5)\b`), "Surround"},
		{re(`\b(aac|mp3|2 0|2ch|opus|stereo)\b`), "Stereo"},
	}
	langs = []struct{ re, code string }{
		{`english|eng`, "en"}, {`french|truefrench|vff|vfq|vf2`, "fr"}, {`german|deutsch`, "de"}, {`italian|ita`, "it"}, {`spanish|espanol|castellano|latino|esp`, "es"},
		{`russian|rus`, "ru"}, {`hindi`, "hi"}, {`tamil`, "ta"}, {`telugu`, "te"}, {`malayalam`, "ml"}, {`kannada`, "kn"}, {`japanese|jpn`, "ja"}, {`korean|kor`, "ko"},
		{`chinese|mandarin|chi`, "zh"}, {`cantonese`, "cn"}, {`portuguese|dublado`, "pt"}, {`polish|lektor|dubbing pl`, "pl"}, {`dutch`, "nl"}, {`turkish|tur`, "tr"}, {`ukrainian|ukr`, "uk"},
		{`hungarian|hun`, "hu"}, {`czech`, "cs"}, {`swedish`, "sv"}, {`danish`, "da"}, {`norwegian`, "no"}, {`finnish`, "fi"}, {`arabic`, "ar"}, {`thai`, "th"}, {`vietnamese`, "vi"},
	}
	langRules []rule
	subs      = re(`\b(multi ?|[a-z]{2,8} )?(e?subs?|subbed|subtitles?|softsubs?)\b`)
	multi     = re(`\b(multi|dual( audio)?)\b`)
	threeD    = re(`\b(3d|h?sbs|half ?ou|hou)\b`)
	disc      = re(`\b(bdmv|iso|complete (uhd )?blu ?ray|full ?(uhd )?(blu ?ray|disc)|bd ?(25|50|66|100)|dvd[59r]|video_ts|untouched)\b`)
	dv        = re(`\b(dv|dovi|dolby ?vision)\b`)
	hdr       = re(`\b(hdr|hdr10|hdr10\+|hdr10p|hdr10plus|hlg)(\b|\+)`)
)

func init() {
	for _, l := range langs {
		langRules = append(langRules, rule{re(`\b(` + l.re + `)\b`), l.code})
	}
}

var (
	brackets = re(`[\[(]([^\[\]()]*)[\])]`)
	filler   = re(`\b(audio|dub|dubbed|version)\b|[^\p{L}\p{N}]+`)
)

// early finds languages given before the year, as in "X-Men (Spanish) 2000". The brackets must
// hold nothing else, so another title such as "(The French Dispatch)" isn't taken for one.
func early(title string) string {
	out := ""
	for _, m := range brackets.FindAllStringSubmatch(title, -1) {
		left := m[1]
		for _, l := range langRules {
			left = l.re.ReplaceAllString(left, " ")
		}
		if left != m[1] && filler.ReplaceAllString(left, "") == "" {
			out += " " + m[1]
		}
	}
	return out
}

// Parse reads a release name. Words are only treated as quality tags after the title,
// so a film called "Cam" isn't taken for a camera recording.
func Parse(name string) Info {
	var i Info
	raw, flat := tidy(name)
	limit := len(flat)
	first := func(from int) int {
		if m := tag.FindStringIndex(flat[from:]); m != nil {
			return from + m[0]
		}
		return len(flat)
	}
	// Skip a tag that is the first word: it's the title.
	limit = first(min(1, len(flat)))
	end := limit
	for _, m := range year.FindAllStringIndex(flat, -1) {
		if m[0] > 0 && m[0] < limit {
			i.Year, _ = strconv.Atoi(flat[m[0]:m[1]])
			end = m[0]
		}
	}
	if i.Year == 0 { // some names put the year after a tag, and some titles contain tag words
		for _, m := range year.FindAllStringIndex(flat, -1) {
			if m[0] > 0 && first(m[1]) < len(flat) {
				i.Year, _ = strconv.Atoi(flat[m[0]:m[1]])
				end = m[0]
				break
			}
		}
	}
	i.Title = strings.Trim(spaces.ReplaceAllString(flat[:end], " "), " -([{")
	i.TV = tv.MatchString(flat)
	i.Pack = pack.MatchString(flat) || pack2.MatchString(crit.ReplaceAllString(flat[end:], "")) || pack2.MatchString(flat[:end]) && i.Year == 0
	i.read(flat[end:], early(flat[:end]), raw)
	return i
}

// tidy drops site names from the front, and also gives the name with spaces instead of dots.
func tidy(name string) (raw, flat string) {
	raw = reposted.ReplaceAllString(strings.TrimSpace(name), "")
	for {
		s := site.ReplaceAllString(raw, "")
		if s == raw || s == "" {
			break
		}
		raw = s
	}
	return raw, strings.NewReplacer(".", " ", "_", " ", "’", "'").Replace(raw)
}

// read fills in the quality from the part of a name after its title. More holds languages that
// were stated elsewhere.
func (i *Info) read(rest, more, raw string) {
	rest = strings.NewReplacer("-", " ", "(", " ", ")", " ", "[", " ", "]", " ").Replace(rest)
	rest = spaces.ReplaceAllString(rest, " ")
	i.tags = rest
	switch {
	case re2160.MatchString(rest):
		i.Resolution = 2160
	case re1080.MatchString(rest):
		i.Resolution = 1080
	case re720.MatchString(rest):
		i.Resolution = 720
	case re480.MatchString(rest):
		i.Resolution = 480
	}
	i.Source, i.Codec, i.Audio = pick(rest, sources), pick(rest, codecs), pick(rest, audios)
	switch d, h := dv.MatchString(rest), hdr.MatchString(rest); {
	case d && h:
		i.HDR = "DV + HDR"
	case d:
		i.HDR = "DV"
	case h:
		i.HDR = "HDR"
	}
	i.Upscaled = upscaled.MatchString(rest)
	i.ThreeD, i.Disc = threeD.MatchString(rest), disc.MatchString(rest)
	spoken := subs.ReplaceAllString(rest, " ") + " " + more
	i.Multi = multi.MatchString(spoken)
	for _, l := range langRules {
		if l.re.MatchString(spoken) {
			i.Languages = append(i.Languages, l.name)
		}
	}
	if m := group.FindStringSubmatch(raw); m != nil && !junk.MatchString(m[1]) {
		i.Group = m[1]
	}
}

var upscaled = re(`\b(up-?scaled?|up ?scal(e|ed|ing)|up ?rez|ai ?enhanced|enhanced ai)\b`)

var re2160, re1080, re720, re480 = re(`\b(2160p?|4k|uhd|3840 ?x ?\d+)\b`), re(`\b(1080[pi]?|1920 ?x ?\d+|fhd)\b`), re(`\b(720p?|1280 ?x ?\d+)\b`), re(`\b(480p?|576p?|sd|dvd ?rip|xvid)\b`)

// Key makes titles comparable: no accents, case, punctuation or leading article.
func Key(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), "&", " and ")
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case unicode.Is(unicode.Mn, r) || r == '\'' || r == '’' || r == '.':
		default:
			b.WriteByte(' ')
		}
	}
	w := strings.Fields(b.String())
	if len(w) > 1 && slices.Contains([]string{"the", "a", "an"}, w[0]) {
		w = w[1:]
	}
	return strings.Join(w, "")
}

// reposted is what Usenet sites add to the name of a release that was posted again.
var reposted = re(`(?:-(?:obfuscated|scrambled|xpost|repost|postbot|asrequested|buymore|chamele0n|altezachen|rakuv\w*))+$`)

var aka = re(`\s+(aka|a k a)\s+|\s*[\[(/|]\s*`)

// titles returns every title a release name could mean.
func (i Info) titles() []string {
	out := []string{Key(i.Title)}
	add := func(s string) {
		if k := Key(s); k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	add(edition.ReplaceAllString(i.Title, ""))
	several := strings.Contains(i.Title, " / ")
	for _, p := range aka.Split(i.Title, -1) {
		add(p)
		for _, q := range strings.Split(p, ", ") { // some sites list every name there is
			if several {
				add(q)
			}
		}
		add(edition.ReplaceAllString(p, ""))
	}
	return out
}
