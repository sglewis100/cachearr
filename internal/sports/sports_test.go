package sports

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

var (
	ufc    = League{Name: "UFC", Sport: "Combat", Others: []string{"Ultimate Fighting Championship"}}
	wweL   = League{Name: "WWE", Sport: "Combat", Country: "United States", Others: []string{"WWF"}}
	aew    = League{Name: "AEW", Sport: "Combat", Others: []string{"All Elite Wrestling"}}
	tna    = League{Name: "TNA Wrestling", Sport: "Combat", Others: []string{"Impact Wrestling"}}
	boxing = League{Name: "Boxing", Sport: "Combat"}
	mlb    = League{Name: "MLB", Sport: "Baseball", Others: []string{"Major League Baseball"}}
	nfl    = League{Name: "NFL", Sport: "Football"}
	epl    = League{Name: "English Premier League", Sport: "Soccer"}
	f1     = League{Name: "Formula 1", Sport: "Motorsport", Others: []string{"F1"}}
	pga    = League{Name: "PGA Tour", Sport: "Golf"}
)

func ev(name, day string) Event { return Event{ID: name, Name: name, Day: day} }

func match(home, away, day string) Event {
	return Event{Name: home + " vs " + away, Home: home, Away: away, Day: day}
}

// Real release names, most of them seen on indexers.
func TestReleaseNames(t *testing.T) {
	const no = "no"
	for _, c := range []struct {
		event  Event
		league League
		weekly bool
		names  map[string]string // and the part they are
	}{
		{ev("UFC 334 Gane vs Hokit", "2026-11-14"), ufc, false, map[string]string{
			"UFC.334.Gane.vs.Hokit.Early.Prelims.1080p.WEB.h264-VERUM": EarlyPrelims, "UFC.334.Prelims.1080p.WEB-DL.H264.Fight-BB": Prelims,
			"UFC.334.Gane.vs.Hokit.1080p.WEB.h264-VERUM": MainCard, "UFC.334.PPV.Ciryl.Gane.vs.Josh.Hokit.1080p.HDTV.H.264-Star": MainCard,
			"UFC 334 / Gane vs. Hokit / Prelims & Main Card [14.11.2026, MMA, IPTV/1080p/50fps, MKV/H.265, EN]": Full, "UFC.334.Gane.vs.Hokit.Main.Card.And.Prelims.1080p.IPTV.MKV/H.265": Full,
			"UFC 334: Gane vs. Hokit / Full Event [14.11.2026, MMA, WEB-DL/HDTVRip/1080p/60fps/30fps, MP4/H.264, ENG]": Full, "ufc.334.gane.hokit.prelims.1080p.web.h264-verum": Prelims,
			"UFC.334.Ceremonial.Weigh-in.1080p.WEBRip.H.264-Star": no, "UFC.334.Embedded-Vlog.Series-Episode.6.1080p.WEBRip.h264-TJ": no, "UFC 334 Countdown 1080p WEBRip h264-TJ [TJET]": no,
			"UFC.334.MAIN.EVENT.ONLY.720p.WEBRip.2CH.x265.HEVC-PSA": no, "UFC 334 Gane vs. Hokit 1080p RU": no, "UFC 334: Gane vs. Hokit / Full Event [14.11.2026, MMA, WEBRip/720p/50fps, MKV/H.264, RUS]": no,
			"UFC.Fight.Night.294.Prochazka.vs.Stirling.1080p.WEB.h264-VERUM": no, "UFC.335.Oliveira.vs.Lopes.1080p.WEB.h264-VERUM": no, "UFC.334.Gane.vs.Hokit.Highlights.1080p.WEB": Highlights}},
		{ev("UFC Fight Night 294 Procházka vs Stirling", "2026-11-21"), ufc, false, map[string]string{
			"UFC.Fight.Night.294.Prochazka.vs.Stirling.Prelims.1080p.WEB.h264-VERUM": Prelims, "UFC.Fight.Night.294.Prochazka.vs.Stirling.1080p.WEB-DL.H264.Fight-BB": MainCard,
			"UFC Fight Night 294 [2026.11.21]": MainCard, "UFC.334.Gane.vs.Hokit.1080p.WEB.h264-VERUM": no, "UFC.Fight.Night.293.Cortes.Acosta.vs.Walker.1080p.WEB.h264-VERUM": no,
			"UFC.Fight.Night.294.Early.Prelims.1080p": no}},
		{ev("RAW #1748", "2026-11-23"), wweL, true, map[string]string{
			"WWE.RAW.2026.11.23.NF.iNT.1080p.WEB-DL.HFR.H.265-PNiX": Whole, "WWE.Monday.Night.RAW.2026.11.23.720p.WEBRip.H.264-Star": Whole, "WWE Monday Night Raw S34E47 Netflix 2026-11-23 1080p AVCHD-SC-SDH": Whole,
			"WWE Raw 23.11.2026 [2026, Wrestling, WEB-DL/1080p/60fps, MKV/H.265]": Whole, "WWE.RAW.2026.11.23.1080p.NF.WEB-DL.MULTi.AAC2.0.H.264-SkY": Whole,
			"WWE.RAW.2026.11.23.HDTV.720p.x264.Latino.EventosHQ": no, "WWE Monday Night RAW 2026 11 16 480p HDTV h264-Star [TJET]": no, "WWE.Friday.Night.SmackDown.2026.11.23.720p.WEB.H264-JFF": no,
			"WWE.Raw.Talk.2026.11.23.720p.WEB": no}},
		{ev("WrestleMania III", "1987-03-29"), wweL, false, map[string]string{
			"WWE.WrestleMania.3.1987.720p.WEB.h264-HONOR[rartv]": Whole, "WWF PPV WrestleMania III: Bigger! Better! Badder [1987, Wrestling, 2 DVD9]": Whole, "WrestleMania III (1987) 720p BluRay-LAMA": Whole, "Wrestlemania 3 29/03/1987 - WebDL 720p": Whole,
			"wwe wwf wrestlemania iii 1987 720p webdl x264 noneya mp4": Whole, "WWF Wrestlemania III [DVDrip ENG] TNT Village": Whole, "WWE.WrestleMania.IV.1988.720p.WEB": no, "WWE.WrestleMania.XIII.1997.720p": no}},
		{ev("WrestleMania X Seven", "2001-04-01"), wweL, false, map[string]string{"WWE.WrestleMania.17.2001.720p.WEB": Whole, "WWF WrestleMania X-Seven 2001 DVDRip": Whole, "WWE WrestleMania XVII 2001": Whole, "WWE.WrestleMania.X8.2002.720p": no}},
		{ev("WrestleMania X", "1994-03-20"), wweL, false, map[string]string{"WWE.WrestleMania.10.1994.720p.WEB": Whole, "WWF WrestleMania X 1994": Whole, "WWE WrestleMania XI 1995": no}},
		{ev("WrestleMania 13", "1997-03-23"), wweL, false, map[string]string{"WWE.WrestleMania.XIII.1997.720p.WEB": Whole, "WWE.WrestleMania.13.1997.720p.WEB": Whole, "WWE.WrestleMania.12.1996.720p.WEB": no}},
		{ev("Royal Rumble", "1992-01-19"), wweL, false, map[string]string{"WWE Royal Rumble 1992 Xvid DMS": Whole, "BBQ USA S02E01 The Royal Rumble Of BBQ 1080p WEB h264-CBFM": no, "WWE Marquee Matches E01 1992 Royal Rumble 720p WEB h264-HEEL": no}},
		{ev("RAW #192", "1997-01-06"), wweL, true, map[string]string{"WWF.Monday.Night.Raw.1997.01.06.PDTV.XviD-OMiCRON": Whole, "WWF Monday Night Raw 1997 01 13 PDTV XviD-OMiCRON": no, "WWF Raw Is War + PPV Complete Year 1997 [1997, Wrestling, TVRip]": no}},
		{ev("UFC 1 The Beginning", "1993-11-12"), ufc, false, map[string]string{
			"UFC.1.The.Beginning.1993.WEBRip.H264-Wiz[TGx]": Whole, "UFC 1: The Beginning [1993, MMA, DVD5]": Whole, "UFC 1: The Beginning / Main Card [12.11.1993, MMA, IPTVRip 1080p/60fps, MP4/H.264, ENG]": Whole,
			"UFC 1-100 in High Definition [1993-2009, MMA, HDTVRip 720p, BDRip 720p]": no, "Tournois.UFC.1.2.3.4.5_ENG_xvid_1993": no, "UFC.334.Gane.vs.Hokit.1080p.WEB.h264-VERUM": no, "Best Of Early UFC 1993-1998": no, "UFC Pack : 1-25 [1993-2000, MMA, IPTVRip 1080p]": no}},
		// None of that counts for recent events.
		{ev("WrestleMania 42 Sunday", "2026-04-19"), wweL, false, map[string]string{"WrestleMania.42.Sunday.2026.1080p": no, "WWE.WrestleMania.XLII.Sunday.2026.1080p": no, "WWE.WrestleMania.42.Sunday.2026.1080p": Whole}},
		{ev("Crown Jewel", "2026-11-07"), wweL, false, map[string]string{
			"WWE.Crown.Jewel.2026.1080p.WEB.H.264-HEEL": Whole, "WWE.Countdown.to.Crown.Jewel.2026.1080p.WEB.H.264-HEEL": no, "WWE.Crown.Jewel.2026.Post.Show.1080p.WEB.H.264-HEEL": no,
			"WWE.Crown.Jewel.2025.1080p.WEB.H.264-HEEL": no, "WWE.Crown.Jewel.1080p": no}},
		{ev("WrestleMania 42 Sunday", "2026-04-19"), wweL, false, map[string]string{
			"WWE.WrestleMania.42.Sunday.2026.1080p.WEB.h264-HEEL": Whole, "WWE.WrestleMania.42.Night.2.1080p.WEB.h264": Whole, "WWE.WrestleMania.42.Saturday.1080p.WEB.h264-HEEL": no, "WWE.WrestleMania.42.Night.1.1080p": no, "WWE.WrestleMania.41.Sunday.1080p": no}},
		{ev("Dynamite #373 Thanksgiving Eve", "2026-11-25"), aew, true, map[string]string{
			"AEW.Dynamite.2026.11.25.MAX.1080p.WEB.H.264-HEEL": Whole, "AEW Dynamite Thanksgiving Eve 2026 25.11.2026 [2026, Wrestling, WEB-DL/1080p/50fps, MP4/H.264]": Whole, "AEW Dynamite 2026 11 18 MyAEW 1080p WEB H264-XWT [TJET]": no}},
		{ev("Full Gear", "2026-11-14"), aew, false, map[string]string{
			"AEW Full Gear 2026 MULTi MyAEW 1080p WEB x264-GITA": Whole, "AEW Full Gear PPV 2026-11-14 1080p 60FPS AVCHD-SC-SDH": Whole, "AEW.Full.Gear.2026.Buy.In.YT.1080p.WEBRip.h264-TJ": no,
			"AEW.Full.Gear.2026.+.Buy.In.1080p.WEB": Whole, "AEW.Saturday.Tailgate.Brawl.Full.Gear.2026.11.14.MAX.1080p.WEB.H.264-HEEL": no, "AEW Full Gear 2026 Anarchy In The Arena full match The Cut vs the death riders": no}},
		{ev("TNA Countdown To Slammiversary", "2026-07-19"), tna, false, map[string]string{"TNA.Countdown.to.Slammiversary.2026.1080p.WEB": Whole, "TNA.Slammiversary.2026.1080p.WEB": no}},
		{ev("Zuffa Boxing 12 Billam-Smith vs Clarke", "2026-11-07"), boxing, false, map[string]string{
			"Chris Billam-Smith vs. Cheavon Clarke [07.11.2026, Boxing, WEBRip/1080p/25fps, MKV/H.264, Paramount+, EN]": Whole, "Carlos Adames vs. Gerome Warburton [14.11.2026, Boxing, WEBRip/1080p/25fps]": no}},
		{ev("Tyson Fury vs Anthony Joshua", "2026-12-11"), boxing, false, map[string]string{
			"Tyson.Fury.vs.Anthony.Joshua.2026.1080p.NF.WEB-DL.DDP5.1.H.264-SPWEB": Whole, "Boxing.2026.12.11.Tyson.Fury.vs.Anthony.Joshua.Main.Card.UNCUT.NF.US.720p.WEB.MULTi.H264-JFF": Whole, "Tyson Fury vs. Anthony Joshua": Whole,
			"Rivals.Fury.v.Joshua.2026.1080p.HDTV.H264-DARKFLiX": no, "Rivals Fury v Joshua (2026) BBC Documentary 720p-teaspoon": no, "Fury.vs.Joshua.2026.12.11.Prelims.WEBRiP.720p.WEB.H264-JFF": no, "Joshua Puerta-Beat Box-WEB-2017-FURY": no}},
		{match("New York Yankees", "Philadelphia Phillies", "2026-09-12"), mlb, true, map[string]string{
			"MLB.2026.09.12.Philadelphia.Phillies.vs.New.York.Yankees.1080p.WEB.h264": Whole, "MLB 2026-09-12 PHI@NYY 720p 60fps": Whole, "MLB.2026.09.12.Phillies.at.Yankees.Condensed.Game.720p": Condensed,
			"MLB.2026.09.11.Philadelphia.Phillies.vs.New.York.Yankees.1080p": no, "MLB.2026.09.12.New.York.Mets.vs.Philadelphia.Phillies.1080p": no, "MLB.2026.09.12.Phillies.Yankees.Highlights.720p": Highlights, "Philadelphia Phillies vs New York Yankees 720p": no}},
		{match("Oakland Raiders", "Chicago Bears", "2019-10-06"), nfl, true, map[string]string{"NFL.2019.10.06.Chicago.Bears.vs.Oakland.Raiders.Highlights.720p": Highlights, "NFL.2019.Week.05.All.Games.Highlights.720p": no}},
		{match("Arsenal", "Chelsea", "2026-12-26"), epl, true, map[string]string{"EPL.2026.12.26.Arsenal.vs.Chelsea.1080p.WEB": Whole, "Premier League 26.12.2026 Arsenal vs Chelsea 1080p": Whole, "WSL.2026.12.26.Arsenal.Women.vs.Chelsea.Women.1080p": no}},
		{ev("Spanish Grand Prix", "2026-09-13"), f1, true, map[string]string{
			"Formula1.2026.Spanish.Grand.Prix.1080p.WEB": Whole, "Formula.1.2026.R16.Spain.Race.1080p": Whole, "Formula1.2026.Spanish.Grand.Prix.Qualifying.1080p": no, "Formula1.2026.Barcelona.Grand.Prix.1080p": no, "Formula2.2026.Spanish.Grand.Prix.1080p": no}},
		{ev("Abu Dhabi Grand Prix Qualifying", "2026-12-05"), f1, true, map[string]string{"Formula1.2026.Abu.Dhabi.Grand.Prix.Qualifying.1080p": Whole, "Formula1.2026.Abu.Dhabi.Grand.Prix.1080p": no}},
		{ev("The Sentry R1", "2026-01-08"), pga, true, map[string]string{"PGA.Tour.2026.The.Sentry.Round.1.1080p": Whole, "PGA.Tour.2026.The.Sentry.Round.2.1080p": no}},
	} {
		s := Describe(c.event, c.league, c.weekly)
		for name, want := range c.names {
			part, why := s.Match(name)
			if why != "" {
				part = no
			}
			if part != want {
				t.Errorf("%s: %q is %q, want %q (%s)", c.event.Name, name, part, want, why)
			}
		}
		if len(s.Queries) == 0 || strings.Contains(strings.Join(s.Queries, "|"), "  ") {
			t.Errorf("%s: queries %q", c.event.Name, s.Queries)
		}
	}
}

func TestFeed(t *testing.T) {
	s := Describe(match("New York Yankees", "Philadelphia Phillies", "2026-09-12"), mlb, true)
	for name, want := range map[string]string{"MLB.2026.09.12.PHI@NYY.PHI.Feed.720p": "away", "MLB 2026.09.12 Phillies at Yankees Home Feed": "home", "MLB.2026.09.12.Phillies.vs.Yankees.FOX.1080p": "national", "MLB.2026.09.12.Phillies.vs.Yankees": ""} {
		if got := s.Feed(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestOlympicNames(t *testing.T) {
	b, err := os.ReadFile("testdata/olympics.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Name, Sport, Stages, Who string
		Highlights               bool
	}
	if err := json.Unmarshal(b, &rows); err != nil || len(rows) < 90 {
		t.Fatal(err, len(rows))
	}
	for _, r := range rows {
		got, why := Olympic(r.Name)
		if r.Sport == "" {
			if got != nil {
				t.Errorf("%s should be refused, not %+v", r.Name, got)
			}
			continue
		}
		if got == nil {
			t.Errorf("%s: %s", r.Name, why)
			continue
		}
		stages := strings.ToLower(strings.Join(got.Stages, ", "))
		if got.Sport != r.Sport || got.Highlights != r.Highlights || got.Who != r.Who || got.Sport != OlympicDays && got.Sport != OlympicNightly && stages != strings.ToLower(r.Stages) && r.Stages != "Stage not named" {
			t.Errorf("%s: %+v, want %+v", r.Name, got, r)
		}
	}
	total := func(year string) (n int) {
		for _, o := range Olympics() {
			n += max(o.Games[year], 0)
		}
		return
	}
	for y, n := range map[string]int{"2024": 329, "2028": 353, "2026": 116, "2030": 126} {
		if total(y) != n {
			t.Error(y, total(y))
		}
	}
	s := DescribeOlympic(ev("Men's 100m Freestyle Final", "2024-07-31"), "lg-000668", "Swimming")
	for name, want := range map[string]bool{"Olympics.2024.Swimming.Mens.100m.Freestyle.Final.1080p": true, "Olympics.2024.Swimming.Womens.100m.Freestyle.Final.1080p": false, "Olympics.2024.Swimming.Mens.200m.Freestyle.Final.1080p": false, "Olympics.2024.Judo.Mens.100kg.Final": false} {
		if _, why := s.Match(name); (why == "") != want {
			t.Error(name, why)
		}
	}
}

func TestScore(t *testing.T) {
	if Move(10, true) != 10 || Move(10, false) != 9 || Move(9, true) != 10 || Move(0, false) != 0 {
		t.Error("moves wrong")
	}
	if e, ok := Known("lg-000079"); !ok || e.Score != 8 {
		t.Error(e, ok)
	}
	if _, ok := Known("lg-000615"); ok {
		t.Error("a league without events now has an estimate")
	}
}

func TestDefaults(t *testing.T) {
	for _, c := range []struct {
		l       League
		program string
		teams   bool
		want    string
	}{{mlb, Regular, true, Teams}, {mlb, Playoffs, true, Grab}, {mlb, Preseason, true, Optional}, {ufc, Matchups, false, Optional}, {wweL, "Raw", false, Grab}, {wweL, "Deadline", false, Optional}, {wweL, "Countdowns", false, Optional},
		{f1, "Qualifying", false, Grab}, {League{Name: "Moto3", Sport: "Motorsport"}, "Qualifying", false, Optional}, {pga, golfRounds, false, Grab}, {pga, practiceDays, false, Skip}, {League{Name: "AAA"}, "x", false, Optional}, {ufc, "Dana Whites Contender Series", false, Optional}} {
		if got := Default(c.program, c.l, c.teams); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.l.Name, c.program, got, c.want)
		}
	}
	list := []Event{ev("WWE Wrestlemania Backlash", ""), ev("WrestleMania 42 Sunday", ""), ev("NXT #800 Roadblock", ""), ev("Royal Rumble Countdown", ""), ev("EVOLVE #3", ""), ev("Sunday Night's Main Event", "")}
	if got := Programs(list, wweL); !slices.Equal(got, []string{"Backlash", "WrestleMania", "NXT", "Countdowns", "Other events", "Saturday Night's Main Event"}) {
		t.Error(got)
	}
}

// Compares with the answers that were checked by hand for every league, where the files are at hand.
func TestEveryLeague(t *testing.T) {
	f, err := os.Open(os.Getenv("SPORTS_ANSWERS"))
	if err != nil {
		t.Skip("no answers here")
	}
	defer f.Close()
	leagues, events, wrong := 0, 0, 0
	for d := json.NewDecoder(f); d.More(); {
		var x struct {
			League League
			Events []Event
			Kinds  []string
			Does   map[string]string
			Teams  bool
		}
		if err := d.Decode(&x); err != nil {
			t.Fatal(err)
		}
		leagues++
		for n, k := range Programs(x.Events, x.League) {
			if events++; k != x.Kinds[n] {
				if wrong++; wrong < 30 {
					t.Errorf("%s: %q is %q, want %q", x.League.Name, x.Events[n].Name, k, x.Kinds[n])
				}
			}
		}
		for k, a := range x.Does {
			if got := Default(k, x.League, x.Teams); got != a {
				t.Errorf("%s %s: %s, want %s", x.League.Name, k, got, a)
			}
		}
	}
	t.Log(leagues, "leagues,", events, "events,", wrong, "wrong")
}

func TestFormula1IsSearchedBothWays(t *testing.T) {
	q := Describe(Event{Name: "Abu Dhabi Grand Prix Qualifying", Day: "2026-12-05"}, f1, true).Queries
	if len(q) != 2 || q[0] != "Formula1 2026 Abu Dhabi Grand Prix Qualifying" || q[1] != "Formula 1 2026 Abu Dhabi Qualifying" {
		t.Errorf("%q", q)
	}
}

func TestFinds(t *testing.T) {
	for _, c := range []struct {
		name, words string
		want        bool
	}{{"WrestleMania III WWE 1987", "wrestlemania 3", true}, {"WrestleMania III WWE 1987", "wrestlemania iii", true}, {"WrestleMania XIII WWE", "wrestlemania iii", false}, {"WrestleMania 13 WWE", "wrestlemania 3", false}, {"WrestleMania 13 WWE", "wrestlemania xiii", true},
		{"WrestleMania XX WWE", "wrestlem x", true}, {"WrestleMania X Seven WWE", "wrestlemania 17", true}, {"WrestleMania 2000 WWE", "wrestlemania 16", true}, {"RAW #1505 WrestleMania RAW", "raw 15", false}, {"RAW #1505 WrestleMania RAW", "raw 1505", true}, {"RAW #1505", "raw 150", true},
		{"New Year's Evil", "new years", true}, {"UFC Fight Night 294 Procházka vs Stirling", "prochazka", true}, {"Vince Night", "vi", true}, {"UFC 1 The Beginning", "ufc 1", true}, {"UFC 10 The Tournament", "ufc 1", false}} {
		if got := Finds(c.name, strings.Fields(c.words)); got != c.want {
			t.Errorf("%q in %q: %v", c.words, c.name, got)
		}
	}
	old := Describe(ev("WrestleMania III", "1987-03-29"), wweL, false)
	if !slices.Equal(old.Queries, []string{"WrestleMania 3 1987", "WrestleMania III 1987"}) {
		t.Error(old.Queries)
	}
	if q := Describe(ev("RAW #192", "1997-01-06"), wweL, true).Queries; q[0] != "WWF Raw 1997 01 06" {
		t.Error(q)
	}
	if q := Describe(ev("WrestleMania 42 Sunday", "2026-04-19"), wweL, false).Queries; !slices.Equal(q, []string{"WWE WrestleMania 42 Sunday 2026"}) {
		t.Error(q)
	}
}
