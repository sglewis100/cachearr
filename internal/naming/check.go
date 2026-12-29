package naming

import (
	"regexp"
	"strings"
)

// Check says how well a media server will read these names.
type Check struct {
	Server string `json:"server"`
	State  string `json:"state"` // ok, warning or failed
	Text   string `json:"text"`
}

var (
	idRE     = regexp.MustCompile(`(?i)[\[{](tmdb|tmdbid|tvdb|tvdbid|imdb|imdbid)[-=][^\]}]+[\]}]`)
	tmdbRE   = regexp.MustCompile(`(?i)[\[{](tmdb|tmdbid)[-=]\d+[\]}]`)
	yearRE   = regexp.MustCompile(`\((19|20)\d\d\)`)
	looseRE  = regexp.MustCompile(`\b(19|20)\d\d\b`)
	codeRE   = regexp.MustCompile(`(?i)\bs\d{1,4}[ ._]?e\d{1,3}|\b\d{1,2}x\d{2,3}\b`)
	dateRE   = regexp.MustCompile(`\b(19|20)\d\d[-. ]\d\d[-. ]\d\d\b`)
	seasonRE = regexp.MustCompile(`(?i)^(season|staffel|series)[ ._]?\d+$`)
)

// Checks looks at an example's names the way each media server does, by their own guides.
func Checks(kind, folder, season, special, file string) []Check {
	var out []Check
	for _, s := range []string{"Plex", "Silo", "Emby", "Jellyfin"} {
		c := Check{Server: s, State: "ok", Text: "Reads these names correctly."}
		// Only the most important remark is shown.
		say := func(state, text string) {
			if c.State == "ok" || c.State == "warning" && state == "failed" {
				c.State, c.Text = state, text
			}
		}
		if kind == Shows {
			switch {
			case codeRE.MatchString(file):
			case dateRE.MatchString(file) && s != "Jellyfin":
				say("warning", "Goes by the date, which works for daily shows only.")
			default:
				say("failed", "Can't tell which episode a file is. Add S01E01 to the file name.")
			}
			if !seasonRE.MatchString(season) {
				say("warning", "May not recognize the season folders. “Season 01” is safest.")
			} else if s == "Jellyfin" && !strings.HasSuffix(special, "00") {
				say("warning", "Expects specials in “Season 00”.")
			}
		}
		switch {
		case !idRE.MatchString(folder) && strings.Contains(strings.ToLower(folder), "tmdb"):
			say("warning", "Doesn't recognize how the ID is written. Use {tmdb-{TmdbId}}.")
		case idRE.MatchString(folder):
		case kind == Movies && idRE.MatchString(file):
		case yearRE.MatchString(folder), looseRE.MatchString(folder):
			say("warning", "Goes by the title and year, so it can mix up titles that are alike. Add {tmdb-{TmdbId}} to the folder.")
		default:
			say("failed", "Has only the title to go by. Add the year and {tmdb-{TmdbId}} to the folder.")
		}
		out = append(out, c)
	}
	return out
}
