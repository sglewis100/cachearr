package release

import "strings"

// Extras are details of a release that only matter for naming files.
type Extras struct {
	Edition  string // as in "Director's Cut"
	Proper   string // Proper, Repack or Real
	Bits     string // "10" or "8"
	Channels string // "5.1"
	Audio    string // as in "TrueHD Atmos"
	Video    string // as in "x265"
}

var (
	editions = []rule{
		{re(`\bdirector'?s? (s )?cut\b`), "Director's Cut"}, {re(`\bfinal cut\b`), "Final Cut"}, {re(`\bextended\b`), "Extended"}, {re(`\bunrated\b`), "Unrated"}, {re(`\buncut\b`), "Uncut"},
		{re(`\btheatrical\b`), "Theatrical"}, {re(`\bspecial edition\b`), "Special Edition"}, {re(`\bcollector'?s? (s )?edition\b`), "Collector's Edition"}, {re(`\bultimate edition\b`), "Ultimate Edition"},
		{re(`\b(\d+th )?anniversary( edition)?\b`), "Anniversary Edition"}, {re(`\bcriterion( collection)?\b`), "Criterion"}, {re(`\bremastered\b`), "Remastered"}, {re(`\bimax\b`), "IMAX"}, {re(`\bopen matte\b`), "Open Matte"},
	}
	propers = []rule{{re(`\brepack\d?\b`), "Repack"}, {re(`\breal( proper)?\b`), "Real"}, {re(`\bproper\b`), "Proper"}}
	bits    = []rule{{re(`\b(10 ?bits?|hi10p?)\b`), "10"}, {re(`\b12 ?bits?\b`), "12"}, {re(`\b8 ?bits?\b`), "8"}}
	layouts = []rule{{re(`(^|\D)7 1\b`), "7.1"}, {re(`(^|\D)5 1\b`), "5.1"}, {re(`(^|\D)2 0\b`), "2.0"}, {re(`(^|\D)1 0\b`), "1.0"}}
	sounds  = []rule{
		{re(`\btrue ?hd\b.*\batmos\b|\batmos\b.*\btrue ?hd\b`), "TrueHD Atmos"}, {re(`\b(e ?ac ?3|dd ?p|ddpa?|dd\+).*\batmos\b`), "EAC3 Atmos"}, {re(`\batmos\b`), "Atmos"},
		{re(`\btrue ?hd\b`), "TrueHD"}, {re(`\bdts ?x\b`), "DTS-X"}, {re(`\bdts ?hd ?ma\b`), "DTS-HD MA"}, {re(`\bdts ?hd\b`), "DTS-HD"}, {re(`\bdts\b`), "DTS"},
		{re(`\bflac`), "FLAC"}, {re(`\bl?pcm`), "PCM"}, {re(`\b(e ?ac ?3|dd ?p|ddpa?)\d?\b|\bdd\+`), "EAC3"}, {re(`\b(ac ?3|dd)\d?\b`), "AC3"}, {re(`\baac`), "AAC"}, {re(`\bopus`), "Opus"}, {re(`\bmp3\b`), "MP3"},
	}
	encodes = []rule{{re(`\bx ?265\b`), "x265"}, {re(`\bx ?264\b`), "x264"}, {re(`\b(h ?265|hevc)\b`), "h265"}, {re(`\b(h ?264|avc)\b`), "h264"}, {re(`\bav1\b`), "AV1"}, {re(`\bxvid\b`), "XviD"}, {re(`\bvc ?1\b`), "VC1"}, {re(`\bmpeg ?2\b`), "MPEG2"}}
)

// Extras reads them from the part after the title, so a movie called "The Final Cut" isn't an edition.
func (i Info) Extras() Extras {
	var cuts []string
	for _, e := range editions {
		if e.re.MatchString(i.tags) {
			cuts = append(cuts, e.name)
		}
	}
	return Extras{strings.Join(cuts, " "), pick(i.tags, propers), pick(i.tags, bits), pick(i.tags, layouts), pick(i.tags, sounds), pick(i.tags, encodes)}
}
