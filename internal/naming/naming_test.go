package naming

import (
	"strings"
	"testing"
)

var (
	movie   = Facts{Title: "Blade Runner: The Final Cut", Year: 1982, TMDB: 78, IMDB: "tt0083658", Rating: "R", Release: "Blade.Runner.1982.The.Final.Cut.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", File: "br-final", Service: "TorBox"}
	episode = Facts{Title: "The Office", Year: 2005, TMDB: 2316, TVDB: 73244, Season: 1, Episodes: []int{2}, Aired: "2005-03-29", EpisodeTitle: "What? Yes/No", Release: "The.Office.S01E02.1080p.WEB-DL.DDP5.1.H.264-NTb", File: "The.Office.S01E02.1080p.WEB-DL.DDP5.1.H.264-NTb"}
)

func TestBuiltIn(t *testing.T) {
	for kind, want := range map[string][]string{
		Movies: {"Blade Runner - The Final Cut (1982) {tmdb-78} {edition-Final Cut}", "Blade Runner - The Final Cut (1982) {tmdb-78} {edition-Final Cut} [Remux-2160p][HDR10][TrueHD Atmos 7.1][h265]-FraMeSToR", "Blade.Runner.The.Final.Cut.1982.2160p.Remux", "br-final"},
		Shows:  {"The Office (2005) - S01E02 - What Yes-No", "The Office (2005) - S01E02 - What Yes-No [WEBDL-1080p][EAC3 5.1][h264]-NTb", "The.Office.2005.S01E02.What.Yes.No", "The.Office.S01E02.1080p.WEB-DL.DDP5.1.H.264-NTb"},
	} {
		f := movie
		if kind == Shows {
			f = episode
		}
		for n, p := range BuiltIn(kind) {
			if bad := p.Problems(); len(bad) > 0 {
				t.Error(p.Name, bad)
			}
			if got := p.FileName(f); got != want[n] {
				t.Errorf("%s: %q, want %q", p.Name, got, want[n])
			}
			if p.Steady() != (n == 0 || n == 2 && kind == Shows) {
				t.Error(p.Name, "steady", p.Steady())
			}
		}
	}
	p := BuiltIn(Shows)[0]
	if p.FolderName(episode) != "The Office (2005) {tmdb-2316}" || p.SeasonName(Facts{Season: 0}) != "Season 00" {
		t.Error(p.FolderName(episode), p.SeasonName(Facts{}))
	}
	plain := movie
	plain.Title, plain.Release = "The Final Cut", "The.Final.Cut.2004.1080p.BluRay.x264-GRP"
	plain.Year = 2004
	if got := BuiltIn(Movies)[0].FileName(plain); got != "The Final Cut (2004) {tmdb-78}" {
		t.Error("an edition was read from the title:", got)
	}
}

func TestPatterns(t *testing.T) {
	double := episode
	double.Episodes, double.EpisodeTitle = []int{2, 3, 4}, ""
	for _, c := range []struct {
		p    Profile
		f    Facts
		want string
	}{
		{Profile{File: "{Series Title} - S{season:00}E{episode:00} - {Episode Title} {[Quality Full]}", Several: "range"}, double, "The Office - S01E02-E04 - [WEBDL-1080p]"},
		{Profile{File: "{Series.Title}.S{season:00}E{episode:00}.{Episode.Title}", Several: "repeat"}, double, "The.Office.S01E02E03E04"},
		{Profile{File: "{season}x{episode:00} {series titlethe}", Several: "range"}, episode, "1x02 office, the"},
		{Profile{File: "{Series Title:6} {(Series Year)} {[MediaInfo VideoCodec]}{-Release Group}"}, episode, "The Of (2005) [h264]-NTb"},
		{Profile{File: "{Series Title} ({Release Year}) {imdb-{ImdbId}} [{MediaInfo 3D}] x"}, episode, "The Office (2005) x"},
		{Profile{File: "{Air-Date} {Episode Title}"}, Facts{Title: "Late Show", Season: 3, Episodes: []int{4}}, "Late Show - S03E04"},
		{Profile{File: "{Title} {Series Certification} - {Episode CleanTitle}", Spaces: "_"}, episode, "The_Office_-_What_Yes_No"},
	} {
		c.p.Kind = Shows
		if got := c.p.FileName(c.f); got != c.want {
			t.Errorf("%s: %q, want %q", c.p.File, got, c.want)
		}
	}
	long := episode
	long.Title, long.EpisodeTitle = strings.Repeat("Größe ", 60), strings.Repeat("Wort ", 80)
	if got := BuiltIn(Shows)[0].FileName(long); len(got) > longest || !strings.Contains(got, "S01E02") {
		t.Error(len(got), got)
	}
	if got := (Profile{File: "{Title}", Colon: "delete"}).FileName(movie); got != "Blade Runner The Final Cut" {
		t.Error(got)
	}
}

func TestProblems(t *testing.T) {
	for _, c := range []struct{ kind, folder, file, field, want string }{
		{Shows, "{Title}", "{Title} S{season:00}", "file", "episode"},
		{Shows, "{Title} {Quality Full}", "{season}x{episode}", "folder", "change"},
		{Shows, "{Title} {season}", "{season}x{episode}", "folder", "one folder"},
		{Shows, "{Year}", "{season}x{episode}", "folder", "same name"},
		{Shows, "{Title", "{season}x{episode}", "folder", "without a }"},
		{Movies, "{Title}", "{Title} {Custom Formats}", "file", "nothing to put"},
		{Movies, "{Title}", "{Title} {Bananas}", "file", "doesn't know"},
		{Movies, "{Title}", "{Title} {episode}", "file", "only for shows"},
		{Movies, "{Title}/{Year}", "{Title}", "folder", "hold /"},
		{Movies, "{Title}", "movie", "file", "Add the title"},
	} {
		p := BuiltIn(c.kind)[0]
		p.Folder, p.File = c.folder, c.file
		if bad := p.Problems(); !strings.Contains(bad[c.field], c.want) || len(bad) != 1 {
			t.Error(c, bad)
		}
	}
	for _, x := range Parts { // each one has to be understood by the builder's own reader
		p := BuiltIn(Movies)[0]
		if x.Only == Shows {
			p = BuiltIn(Shows)[0]
		}
		p.File += " " + x.Token
		if bad := p.Problems(); len(bad) > 0 {
			t.Error(x.Token, bad)
		}
	}
}

func TestAdopt(t *testing.T) {
	got, left := Adopt("{Series TitleYear} - S{season:00}E{episode:00} - {Episode CleanTitle:90} {[Custom Formats]}{[Quality Full]}{[MediaInfo VideoDynamicRangeType]}{[Mediainfo AudioCodec}{ Mediainfo AudioChannels]}{MediaInfo SubtitleLanguages}{[Mediainfo VideoCodec]}{-Release Group}")
	if len(left) != 2 || left[0] != "{[Custom Formats]}" {
		t.Error(left)
	}
	p := BuiltIn(Shows)[0]
	p.File = got
	if bad := p.Problems(); len(bad) > 0 {
		t.Error(bad)
	}
	if name := p.FileName(episode); name != "The Office (2005) - S01E02 - What Yes No [WEBDL-1080p][EAC3 5.1][h264]-NTb" {
		t.Error(name)
	}
}

func TestChecks(t *testing.T) {
	states := func(kind, folder, season, special, file string) (out string) {
		for _, c := range Checks(kind, folder, season, special, file) {
			out += c.State[:1]
		}
		return
	}
	for _, kind := range []string{Movies, Shows} {
		for n, p := range BuiltIn(kind)[:3] {
			f := movie
			if kind == Shows {
				f = episode
			}
			if got := states(kind, p.FolderName(f), p.SeasonName(f), p.SeasonName(Facts{}), p.FileName(f)); got != "oooo" {
				t.Error(kind, n, got)
			}
		}
	}
	for _, c := range [][5]string{{"The Office (2005)", "Season 01", "Season 00", "S01E01", "wwww"}, {"The Office", "Season 01", "Season 00", "S01E01", "ffff"}, {"The Office {tmdb-1}", "S01", "S00", "S01E01", "wwww"}, {"The Office {tmdb-1}", "Season 01", "Season 00", "Pilot", "ffff"}} {
		if got := states(Shows, c[0], c[1], c[2], c[3]); got != c[4] {
			t.Error(c, got)
		}
	}
}
