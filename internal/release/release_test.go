package release

import (
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

func TestParse(t *testing.T) {
	for name, want := range map[string]Info{
		"The.Matrix.1999.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos-FraMeSToR": {Title: "The Matrix", Year: 1999, Resolution: 2160, Source: "Remux", Codec: "H.265", HDR: "DV + HDR", Audio: "Atmos", Group: "FraMeSToR"},
		"Blade Runner 2049 (2017) [1080p] [BluRay] [5.1] [YTS.MX]":                      {Title: "Blade Runner 2049", Year: 2017, Resolution: 1080, Source: "BluRay", Audio: "Surround"},
		"1917.2019.1080p.WEB-DL.DD5.1.H264-FGT":                                         {Title: "1917", Year: 2019, Resolution: 1080, Source: "WEB-DL", Codec: "H.264", Audio: "Surround", Group: "FGT"},
		"2001.A.Space.Odyssey.1968.720p.BRRip.x264.AAC":                                 {Title: "2001 A Space Odyssey", Year: 1968, Resolution: 720, Source: "BluRay", Codec: "H.264", Audio: "Stereo"},
		"[TorrentSite.com] Cam.2018.1080p.NF.WEBRip.DDP5.1.x264-NTG":                    {Title: "Cam", Year: 2018, Resolution: 1080, Source: "WEBRip", Codec: "H.264", Audio: "Surround", Group: "NTG"},
		"Some.Film.2026.HDCAM.x264-NOPE":                                                {Title: "Some Film", Year: 2026, Source: "CAM", Codec: "H.264", Group: "NOPE"},
		"Amelie.2001.FRENCH.1080p.BluRay.x265-GRP":                                      {Title: "Amelie", Year: 2001, Resolution: 1080, Source: "BluRay", Codec: "H.265", Group: "GRP"},
		"Charlottes.Web.2006.1080p.WEB.h264-X1":                                         {Title: "Charlottes Web", Year: 2006, Resolution: 1080, Source: "WEB-DL", Codec: "H.264", Group: "X1"},
	} {
		g := Parse(name)
		g.Languages = nil
		if g.Title != want.Title || g.Year != want.Year || g.Resolution != want.Resolution || g.Source != want.Source || g.Codec != want.Codec || g.HDR != want.HDR || g.Audio != want.Audio || g.Group != want.Group || g.TV || g.Pack || g.Disc || g.ThreeD {
			t.Errorf("%s\n got %+v\nwant %+v", name, g, want)
		}
	}
}

var dune = &adapter.Movie{TMDB: 438631, IMDB: "tt1160419", Title: "Dune: Part One", Original: "Dune", Language: "en", Aliases: []string{"Dune"}, Year: 2021, Runtime: 155, Cinema: "2021-09-15"}

func TestHardRules(t *testing.T) {
	gb := int64(1e9)
	for _, c := range []struct {
		name string
		r    adapter.Release
		want string // part of the reason, empty if it should be allowed
	}{
		{"Dune.Part.One.2021.1080p.BluRay.x264", adapter.Release{Size: 12 * gb}, ""},
		{"Dune 2021 IMAX 2160p WEB-DL", adapter.Release{Size: 20 * gb}, ""},
		{"Dune.1984.1080p.BluRay.x264", adapter.Release{Size: 12 * gb}, "1984"},
		{"Dune.Part.Two.2024.1080p.WEB-DL", adapter.Release{Size: 12 * gb}, "title"},
		{"Dune.Prophecy.S01E01.1080p.WEB-DL", adapter.Release{Size: 3 * gb}, "TV"},
		{"Dune.Duology.2021-2024.1080p.BluRay", adapter.Release{Size: 30 * gb}, "several"},
		{"Dune.2021.HDTS.x264", adapter.Release{Size: 2 * gb}, "Theater"},
		{"Dune.2021.3D.HSBS.1080p.BluRay", adapter.Release{Size: 9 * gb}, "3D"},
		{"Dune.2021.COMPLETE.UHD.BLURAY-GRP", adapter.Release{Size: 90 * gb}, "disc"},
		{"Dune.2021.iTALiAN.1080p.BluRay.x264", adapter.Release{Size: 9 * gb}, "language"},
		{"Dune.2021.MULTi.FRENCH.1080p.BluRay.x264", adapter.Release{Size: 9 * gb}, ""},
		{"Dune.2021.1080p.WEB-DL.French.Subs", adapter.Release{Size: 9 * gb}, ""},
		{"Dune.1080p.BluRay.x264", adapter.Release{Size: 9 * gb}, "no year"},
		{"Dune.1080p.BluRay.x264", adapter.Release{Size: 9 * gb, TMDB: 438631}, ""},
		{"Dune.2021.1080p.BluRay.x264", adapter.Release{Size: 9 * gb, TMDB: 841}, "different"},
		{"Dune.2021.2160p.WEB-DL", adapter.Release{Size: gb / 10}, "small"},
		{"Dune.2021.2160p.REMUX", adapter.Release{Size: 300 * gb}, "limit"},
	} {
		c.r.Title = c.name
		v := Judge(c.r, dune, BuiltIn()[0], []string{"en"})
		if (v.Rejected == "") != (c.want == "") || !strings.Contains(v.Rejected, c.want) {
			t.Errorf("%s: %q, want %q", c.name, v.Rejected, c.want)
		}
	}
}

func TestOrder(t *testing.T) {
	score := func(profile int, name string, gb float64) int {
		v := Judge(adapter.Release{Title: name, Size: int64(gb * 1e9)}, dune, BuiltIn()[profile], []string{"en"})
		if v.Rejected != "" {
			t.Fatal(name, v.Rejected)
		}
		for _, p := range v.Points {
			if p.Got > p.Max || p.Got < 0 {
				t.Errorf("%s: %+v", name, p)
			}
		}
		return v.Score()
	}
	remux, web4k, hd, sd := "Dune.2021.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.Atmos", "Dune.2021.2160p.WEB-DL.HDR.H265.DDP5.1", "Dune.2021.1080p.BluRay.x264.DTS", "Dune.2021.DVDRip.XviD.MP3"
	if a, b, c, d := score(0, remux, 70), score(0, web4k, 20), score(0, hd, 12), score(0, sd, 1.4); !(a > b && b > c && c > d) {
		t.Error("best 4K", a, b, c, d)
	}
	if a, b := score(1, web4k, 20), score(1, hd, 12); a <= b {
		t.Error("moderate 4K should prefer 4K", a, b)
	}
	if v := Judge(adapter.Release{Title: web4k, Size: 10e9}, dune, BuiltIn()[2], []string{"en"}); !v.Blocked {
		t.Errorf("1080p took 4K: %+v", v)
	}
	if a, b := score(3, "Dune.2021.720p.WEB-DL.x265.AAC", 2), score(3, "Dune.2021.1080p.WEB-DL.x265.AAC", 5); a <= b {
		t.Error("smallest files", a, b)
	}
}

func TestMainVideo(t *testing.T) {
	f := func(n string, s int64) adapter.File { return adapter.File{Name: n, Size: s} }
	if v, why := MainVideo([]adapter.File{f("x/Sample/s.mkv", 50), f("x/dune.mkv", 9000), f("x/r.nfo", 1)}, dune); v.Name != "x/dune.mkv" {
		t.Error(v, why)
	}
	if v, why := MainVideo([]adapter.File{f("Dune.1984.mkv", 9000), f("Dune.2021.mkv", 8000)}, dune); v.Name != "Dune.2021.mkv" {
		t.Error(v, why)
	}
	for _, bad := range [][]adapter.File{{f("a.rar", 9)}, {f("a.exe", 9)}, {f("cd1.avi", 700), f("cd2.avi", 700)}} {
		if v, why := MainVideo(bad, dune); why == "" {
			t.Error("accepted", v)
		}
	}
}

func TestHashes(t *testing.T) {
	if h, err := TorrentHash([]byte("d8:announce3:abc4:infod6:lengthi5e4:name1:aee")); err != nil || len(h) != 40 {
		t.Error(h, err)
	}
	for _, bad := range []string{"", "d", "d4:info", "d4:info99999:x", "<html>", "d99999999999:x", strings.Repeat("l", 10000)} {
		if _, err := TorrentHash([]byte(bad)); err == nil {
			t.Error("accepted", bad[:min(len(bad), 20)])
		}
	}
	const h = "dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c"
	if MagnetHash("magnet:?xt=urn:btih:"+strings.ToUpper(h)+"&dn=x") != h || MagnetHash("http://x/?xt=urn:btih:"+h) != "" || Hash("nope") != "" {
		t.Error("magnet")
	}
}

func TestLanguageBeforeTheYear(t *testing.T) {
	for name, want := range map[string]string{
		"X-Men (Spanish) 2000 HD-Rip Xvid-Ac3 5.1":             "es",
		"X-Men [ITA-ENG] 2000 1080p BluRay":                    "en it",
		"The Italian Job 2003 1080p BluRay":                    "",
		"The Dispatch (The French Dispatch) 2021 1080p WEB-DL": "",
		"X-Men (Extended) 2000 1080p BluRay":                   "",
	} {
		if got := strings.Join(Parse(name).Languages, " "); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestBlocksAndPenalties(t *testing.T) {
	judge := func(name string, p Profile) *Verdict {
		v := Judge(adapter.Release{Title: name, Size: 40e9}, dune, p, []string{"en"})
		return &v
	}
	const remux, dvOnly = "Dune.2021.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.Atmos-FraMeSToR", "Dune.2021.2160p.WEB-DL.DV.H265-GRP"
	for _, c := range []struct {
		name string
		r    Rule
		hit  bool
	}{
		{remux, Rule{Kind: "source", Value: "Remux"}, true}, {dvOnly, Rule{Kind: "source", Value: "Remux"}, false},
		{dvOnly, Rule{Kind: "hdr", Value: "DV"}, true}, {remux, Rule{Kind: "hdr", Value: "DV"}, false},
		{"Dune.2021.2160p.WEB-DL.H265-GRP", Rule{Kind: "hdr", Value: "none"}, true}, {dvOnly, Rule{Kind: "hdr", Value: "none"}, false},
		{remux, Rule{Kind: "group", Value: "framestor"}, true}, {remux, Rule{Kind: "group", Value: "frame"}, false},
		{"Dune (2021) [1080p] [BluRay] [YTS.MX]", Rule{Kind: "group", Value: "YTS"}, true},
		{"Dune.2021.1080p.BluRay.x264 YIFY", Rule{Kind: "group", Value: "yify"}, true},
		{"Dune.2021.1080p.BluRay.D.x264-GRP", Rule{Kind: "group", Value: "D"}, false}, {"Dune.2021.1080p.BluRay.x264-D", Rule{Kind: "group", Value: "d"}, false},
		{"Dune.2021.1080p.BluRay.x264-E1", Rule{Kind: "group", Value: "e1"}, true},
		{remux, Rule{Kind: "resolution", Value: "2160"}, true}, {remux, Rule{Kind: "codec", Value: "H.265"}, true}, {remux, Rule{Kind: "audio", Value: "Atmos"}, true},
		{"Dune.2021.1080p.HC.WEB-DL.x264", Rule{Kind: "word", Value: "hc"}, true}, {remux, Rule{Kind: "word", Value: "dune"}, false},
		{"Dune.2021.Open.Matte.1080p.WEB-DL", Rule{Kind: "word", Value: "open matte"}, true},
	} {
		p := BuiltIn()[0]
		before := judge(c.name, p)
		c.r.Points = 30
		p.Rules = append(p.Rules, c.r)
		if v := judge(c.name, p); v.Rejected != "" || (v.Score() == before.Score()-30) != c.hit || !c.hit && v.Score() != before.Score() {
			t.Errorf("penalty %+v on %s: %d, was %d %s", c.r, c.name, v.Score(), before.Score(), v.Rejected)
		}
		p.Rules[len(p.Rules)-1].Block = true
		if v := judge(c.name, p); v.Blocked != c.hit || (v.Rejected != "") != c.hit {
			t.Errorf("block %+v on %s: %q", c.r, c.name, v.Rejected)
		}
	}
	// Unblocking recordings lets them through, with the lowest marks.
	p := BuiltIn()[0]
	p.Rules = nil
	if v := judge("Dune.2021.HDTS.x264", p); v.Rejected != "" || v.Score() >= judge(dvOnly, p).Score() {
		t.Errorf("%+v", v)
	}
	// With preferred groups, a perfect release can reach 100 once availability's 7 are added.
	p.Preferred = []string{"FraMeSToR"}
	v, most := judge(remux, p), 0
	for _, x := range v.Points {
		most += x.Max
	}
	if v.Score() != 93 || most != 93 {
		t.Error(v.Score(), most, v.Points)
	}
}

func TestCleanProfile(t *testing.T) {
	for _, p := range BuiltIn() {
		if bad := p.Clean(); len(bad) > 0 {
			t.Error(p.Name, bad)
		}
	}
	p := Profile{Name: " Mine ", Base: "small", MaxGB: 20, Preferred: []string{" -FGT ", "fgt", "", "NTb"}, Rules: []Rule{
		{Kind: "group", Value: "-YTS", Block: true, Points: 9}, {Kind: "source", Value: "VHS", Block: true}, {Kind: "group", Value: "ntb", Block: true},
		{Kind: "hdr", Value: "DV", Points: 0}, {Kind: "word", Value: " . "}, {Kind: "hdr", Value: "DV", Block: true}, {Kind: "x"}}}
	bad := p.Clean()
	if p.Name != "Mine" || strings.Join(p.Preferred, ",") != "FGT,NTb" || p.Rules[0].Value != "YTS" || p.Rules[0].Points != 0 {
		t.Errorf("%+v", p)
	}
	if len(bad) != 6 || bad["rules.0"] != "" {
		t.Error(bad)
	}
	p = Profile{Base: "huge"}
	if bad := p.Clean(); len(bad) != 3 {
		t.Error(bad)
	}
}

func TestResolutionLimits(t *testing.T) {
	judge := func(name string, p Profile) Verdict {
		return Judge(adapter.Release{Title: name, Size: 5e9}, dune, p, []string{"en"})
	}
	mine := Profile{Name: "Mine", Base: "best4k", MaxGB: 50, Highest: 1080, Lowest: 720}
	for name, ok := range map[string]bool{"Dune.2021.2160p.WEB-DL": false, "Dune.2021.1080p.WEB-DL": true, "Dune.2021.720p.WEB-DL": true, "Dune.2021.480p.WEB-DL": false, "Dune.2021.WEB-DL": true} {
		if v := judge(name, mine); (v.Rejected == "") != ok || v.Blocked == ok {
			t.Errorf("%s: %+v", name, v)
		}
	}
	if v := judge("Dune.2021.2160p.WEB-DL", mine); v.Rejected != "Blocked by Mine: 2160p is above the highest resolution, 1080p." {
		t.Error(v.Rejected)
	}
	mine.Highest, mine.Lowest = 0, 0 // saved before there were limits
	if v := judge("Dune.2021.2160p.WEB-DL", mine); v.Rejected != "" {
		t.Error(v.Rejected)
	}
	mine.Highest, mine.Lowest = 720, 1080
	if bad := mine.Clean(); bad["lowest"] == "" {
		t.Error(bad)
	}
	mine.Highest, mine.Lowest = 999, 0
	if bad := mine.Clean(); bad["highest"] == "" {
		t.Error(bad)
	}
}

// Each profile that comes with Cachearr picks what its name promises.
func TestBuiltInChoices(t *testing.T) {
	offers := map[string]int64{
		"Dune.2021.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.Atmos-A": 80e9,
		"Dune.2021.2160p.WEB-DL.HDR.H265.DDP5.1-B":                    20e9,
		"Dune.2021.1080p.WEB-DL.H264.DDP5.1-C":                        8e9,
		"Dune.2021.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-D":            35e9,
		"Dune.2021.720p.WEB-DL.H264.AAC2.0-E":                         2e9,
	}
	for n, want := range []string{"-A", "-B", "-C", "-E"} {
		p, best, top := BuiltIn()[n], "", 0
		for name, size := range offers {
			if v := Judge(adapter.Release{Title: name, Size: size}, dune, p, []string{"en"}); v.Rejected == "" && v.Score() > top {
				best, top = name, v.Score()
			}
		}
		if !strings.HasSuffix(best, want) || top+7 < EnoughPoints { // being cached gives 7
			t.Errorf("%s picked %s with %d points", p.Name, best, top)
		}
	}
}

func TestUpscaled(t *testing.T) {
	p := BuiltIn()[0]
	score := func(name string) int {
		s := series(adapter.Show{Title: "Show", Language: "en"}, "standard", 12)
		v, _ := s.Judge(adapter.Release{Title: name, Size: 80e9}, p, []string{"en"})
		if v.Rejected != "" {
			t.Error(name, v.Rejected)
		}
		return v.Score()
	}
	up, real, four := score("Show S01 (2013) - 2160p HDR Ai Upscale 5.1 MKV -Mesc"), score("Show S01 1080p BluRay REMUX TrueHD 5.1 AVC-GOOD"), score("Show S01 2160p WEB-DL HDR DDP5.1 H.265-GOOD")
	if up+15 > real || real >= four {
		t.Error(up, real, four)
	}
	if i, _ := ParseShow("Upscaled.S01E01.1080p.WEB-DL"); i.Upscaled {
		t.Error("a title isn't an upscale")
	}
}
