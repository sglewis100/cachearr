package release

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// EnoughPoints is the usual target. A good 4K or 1080p web release reaches it.
const EnoughPoints = 80

// Profile is a set of preferences. Points decide order; only hard rules and blocks reject.
type Profile struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Base        string   `json:"base"`      // the built-in profile whose points it uses
	MaxGB       float64  `json:"maxGB"`     // the largest file allowed
	Highest     int      `json:"highest"`   // the highest resolution allowed, or 0 for any
	Lowest      int      `json:"lowest"`    // the lowest, or 0 for any
	Target      int      `json:"target"`    // the points at which a file is good enough to stop looking for a better one
	Preferred   []string `json:"preferred"` // release groups worth a few extra points
	Rules       []Rule   `json:"rules"`
	BuiltIn     bool     `json:"builtIn"`
	Changed     bool     `json:"changed"` // a built-in profile that isn't as it came
}

// Rule blocks releases, or takes points off them, for one thing their name states.
type Rule struct {
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Block  bool   `json:"block"`
	Points int    `json:"points"` // taken off when it doesn't block
}

// Option is one thing a rule can look for.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Kind struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Options []Option `json:"options"` // empty where any text may be entered
}

func plain(values ...string) (out []Option) {
	for _, v := range values {
		out = append(out, Option{v, v})
	}
	return out
}

var Kinds = []Kind{
	{"group", "Release group", []Option{}},
	{"source", "Source", append(plain("Remux", "BluRay", "WEB-DL", "WEBRip", "HDTV", "DVD"), Option{"CAM", "Theater recording"})},
	{"hdr", "HDR", []Option{{"DV", "Dolby Vision only"}, {"DV + HDR", "Dolby Vision with HDR10"}, {"HDR", "HDR10 or HDR10+"}, {"none", "No HDR stated"}}},
	{"resolution", "Resolution", []Option{{"2160", "2160p (4K)"}, {"1080", "1080p"}, {"720", "720p"}, {"480", "480p or lower"}}},
	{"codec", "Video format", []Option{{"H.265", "H.265"}, {"H.264", "H.264"}, {"AV1", "AV1"}, {"Old", "XviD, DivX or older"}}},
	{"audio", "Audio", []Option{{"Atmos", "Atmos"}, {"Lossless", "Lossless"}, {"Surround", "Surround"}, {"Stereo", "Stereo"}}},
	{"word", "Word in the name", []Option{}},
}

// Label says what a rule looks for, in words.
func (r Rule) Label() string {
	for _, k := range Kinds {
		for _, o := range k.Options {
			if k.ID == r.Kind && o.Value == r.Value {
				return o.Label
			}
		}
	}
	if r.Kind == "group" {
		return "Group " + r.Value
	}
	return "“" + r.Value + "”"
}

func (r Rule) matches(i Info) bool {
	switch r.Kind {
	case "group":
		return i.by(r.Value)
	case "source":
		return i.Source == r.Value
	case "hdr":
		return i.HDR == strings.TrimSuffix(r.Value, "none")
	case "resolution":
		return fmt.Sprint(i.Resolution) == r.Value
	case "codec":
		return i.Codec == r.Value
	case "audio":
		return i.Audio == r.Value
	case "word":
		return says(i.tags, r.Value)
	}
	return false
}

// outside says how a resolution breaks the profile's limits, or "". One that isn't stated is allowed.
func (p Profile) outside(resolution int) string {
	switch {
	case resolution == 0:
	case p.Highest > 0 && resolution > p.Highest:
		return fmt.Sprintf("%dp is above the highest resolution, %dp", resolution, p.Highest)
	case resolution < p.Lowest:
		return fmt.Sprintf("%dp is below the lowest resolution, %dp", resolution, p.Lowest)
	}
	return ""
}

// by reports whether a group made the release. Some put their name in brackets or after a space,
// so it also counts anywhere after the title, unless it's too short to be told from other words.
func (i Info) by(group string) bool {
	return strings.EqualFold(i.Group, group) || utf8.RuneCountInString(group) >= 3 && says(i.tags, group)
}

// says finds whole words, ignoring case and punctuation.
func says(text, words string) bool {
	w := split(words)
	return w != "  " && strings.Contains(split(text), w)
}

func split(s string) string {
	return " " + strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return strings.ContainsRune(" .,_-+()[]{}/|:;'\"", r) }), " ") + " "
}

const (
	maxRules     = 100
	maxPreferred = 100
	groupPoints  = 5
)

// Clean tidies a profile someone has filled in, and says what's wrong by field.
func (p *Profile) Clean() map[string]string {
	bad := map[string]string{}
	p.Name, p.Description = strings.TrimSpace(p.Name), strings.TrimSpace(p.Description)
	control := func(s string) bool { return strings.ContainsFunc(s, func(r rune) bool { return r < 32 }) }
	if n := utf8.RuneCountInString(p.Name); n == 0 || n > 40 || control(p.Name) {
		bad["name"] = "Enter a name of up to 40 characters."
	}
	if utf8.RuneCountInString(p.Description) > 200 || control(p.Description) {
		bad["description"] = "Use up to 200 characters."
	}
	if _, ok := bases[p.Base]; !ok {
		bad["base"] = "Choose a starting point."
	}
	if !(p.MaxGB >= 1 && p.MaxGB <= 1000) {
		bad["maxGB"] = "Enter a size from 1 to 1000 GB."
	}
	for key, n := range map[string]int{"highest": p.Highest, "lowest": p.Lowest} {
		if n != 0 && !slices.Contains([]int{2160, 1080, 720, 480}, n) {
			bad[key] = "Choose one from the list."
		}
	}
	if p.Highest > 0 && p.Lowest > p.Highest {
		bad["lowest"] = "This is above the highest resolution."
	}
	if p.Target == 0 {
		p.Target = EnoughPoints
	}
	if p.Target < 1 || p.Target > 100 {
		bad["target"] = "Enter a number of points from 1 to 100."
	}
	groups := []string{}
	for _, g := range p.Preferred {
		g = strings.TrimLeft(strings.TrimSpace(g), "-")
		if g == "" || slices.ContainsFunc(groups, func(x string) bool { return strings.EqualFold(x, g) }) {
			continue
		}
		if len(g) > 40 || control(g) || split(g) == "  " {
			bad["preferred"] = "“" + g + "” isn't a group name."
		}
		groups = append(groups, g)
	}
	if p.Preferred = groups; len(groups) > maxPreferred {
		bad["preferred"] = fmt.Sprintf("Use up to %d groups.", maxPreferred)
	}
	if p.Rules == nil {
		p.Rules = []Rule{}
	}
	if len(p.Rules) > maxRules {
		bad["rules"] = fmt.Sprintf("Use up to %d rules.", maxRules)
		return bad
	}
	for n := range p.Rules {
		r, key := &p.Rules[n], fmt.Sprintf("rules.%d", n)
		r.Value = strings.TrimSpace(r.Value)
		if r.Kind == "group" {
			r.Value = strings.TrimLeft(r.Value, "-")
		}
		k := slices.IndexFunc(Kinds, func(k Kind) bool { return k.ID == r.Kind })
		switch {
		case k < 0:
			bad[key] = "Choose what to look for."
		case len(Kinds[k].Options) > 0 && !slices.ContainsFunc(Kinds[k].Options, func(o Option) bool { return o.Value == r.Value }):
			bad[key] = "Choose one from the list."
		case split(r.Value) == "  ":
			bad[key] = "Enter a name or word."
		case len(r.Value) > 40 || control(r.Value):
			bad[key] = "Use up to 40 characters."
		case !r.Block && (r.Points < 1 || r.Points > 100):
			bad[key] = "Take off 1 to 100 points."
		case slices.ContainsFunc(p.Rules[:n], func(x Rule) bool { return x.Kind == r.Kind && strings.EqualFold(x.Value, r.Value) }):
			bad[key] = "There's already a rule for this."
		case r.Kind == "group" && slices.ContainsFunc(groups, func(g string) bool { return strings.EqualFold(g, r.Value) }):
			bad[key] = "This group is also in your preferred list."
		}
		if r.Block {
			r.Points = 0
		}
	}
	return bad
}
