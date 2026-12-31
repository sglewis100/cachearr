package sports

import (
	"slices"
	"strings"
)

// Short forms of team names that releases use: abbreviations, then other names. The last word of a name is tried
// anyway, unless other names are given.
var teams = map[string]map[string]string{
	"NFL": {"Arizona Cardinals": "ari arz", "Atlanta Falcons": "atl", "Baltimore Ravens": "bal blt", "Buffalo Bills": "buf", "Carolina Panthers": "car", "Chicago Bears": "chi",
		"Cincinnati Bengals": "cin", "Cleveland Browns": "cle clv", "Dallas Cowboys": "dal", "Denver Broncos": "den", "Detroit Lions": "det", "Green Bay Packers": "gb gnb", "Houston Texans": "hou hst",
		"Indianapolis Colts": "ind", "Jacksonville Jaguars": "jax jac", "Kansas City Chiefs": "kc kan", "Las Vegas Raiders": "lv lvr", "Los Angeles Chargers": "lac", "Los Angeles Rams": "lar la",
		"Miami Dolphins": "mia", "Minnesota Vikings": "min", "New England Patriots": "ne nwe", "New Orleans Saints": "no nor", "New York Giants": "nyg", "New York Jets": "nyj", "Philadelphia Eagles": "phi",
		"Pittsburgh Steelers": "pit", "San Francisco 49ers": "sf sfo", "Seattle Seahawks": "sea", "Tampa Bay Buccaneers": "tb tam", "Tennessee Titans": "ten", "Washington Commanders": "was wsh"},
	"NBA": {"Atlanta Hawks": "atl", "Boston Celtics": "bos", "Brooklyn Nets": "bkn brk", "Charlotte Hornets": "cha cho", "Chicago Bulls": "chi", "Cleveland Cavaliers": "cle", "Dallas Mavericks": "dal",
		"Denver Nuggets": "den", "Detroit Pistons": "det", "Golden State Warriors": "gsw gs", "Houston Rockets": "hou", "Indiana Pacers": "ind", "Los Angeles Clippers": "lac", "Los Angeles Lakers": "lal",
		"Memphis Grizzlies": "mem", "Miami Heat": "mia", "Milwaukee Bucks": "mil", "Minnesota Timberwolves": "min", "New Orleans Pelicans": "nop no", "New York Knicks": "nyk ny", "Oklahoma City Thunder": "okc",
		"Orlando Magic": "orl", "Philadelphia 76ers": "phi|76ers|sixers", "Phoenix Suns": "phx pho", "Portland Trail Blazers": "por|trail blazers|blazers", "Sacramento Kings": "sac", "San Antonio Spurs": "sas sa",
		"Toronto Raptors": "tor", "Utah Jazz": "uta", "Washington Wizards": "was wsh"},
	"NHL": {"Anaheim Ducks": "ana", "Boston Bruins": "bos", "Buffalo Sabres": "buf", "Calgary Flames": "cgy", "Carolina Hurricanes": "car", "Chicago Blackhawks": "chi", "Colorado Avalanche": "col",
		"Columbus Blue Jackets": "cbj|blue jackets", "Dallas Stars": "dal", "Detroit Red Wings": "det|red wings", "Edmonton Oilers": "edm", "Florida Panthers": "fla", "Los Angeles Kings": "lak la",
		"Minnesota Wild": "min", "Montreal Canadiens": "mtl mon", "Nashville Predators": "nsh", "New Jersey Devils": "njd nj", "New York Islanders": "nyi", "New York Rangers": "nyr", "Ottawa Senators": "ott",
		"Philadelphia Flyers": "phi", "Pittsburgh Penguins": "pit", "San Jose Sharks": "sjs sj", "Seattle Kraken": "sea", "St. Louis Blues": "stl", "Tampa Bay Lightning": "tbl tb", "Toronto Maple Leafs": "tor|maple leafs|leafs",
		"Utah Mammoth": "uta", "Vancouver Canucks": "van", "Vegas Golden Knights": "vgk|golden knights", "Washington Capitals": "wsh was", "Winnipeg Jets": "wpg"},
	"MLB": {"Arizona Diamondbacks": "ari az|diamondbacks|d backs", "Athletics": "ath oak", "Atlanta Braves": "atl", "Baltimore Orioles": "bal", "Boston Red Sox": "bos|red sox", "Chicago Cubs": "chc",
		"Chicago White Sox": "cws chw|white sox", "Cincinnati Reds": "cin", "Cleveland Guardians": "cle", "Colorado Rockies": "col", "Detroit Tigers": "det", "Houston Astros": "hou", "Kansas City Royals": "kc kcr",
		"Los Angeles Angels": "laa", "Los Angeles Dodgers": "lad", "Miami Marlins": "mia", "Milwaukee Brewers": "mil", "Minnesota Twins": "min", "New York Mets": "nym", "New York Yankees": "nyy",
		"Philadelphia Phillies": "phi", "Pittsburgh Pirates": "pit", "San Diego Padres": "sd sdp", "San Francisco Giants": "sf sfg", "Seattle Mariners": "sea", "St. Louis Cardinals": "stl", "Tampa Bay Rays": "tb tbr",
		"Texas Rangers": "tex", "Toronto Blue Jays": "tor|blue jays", "Washington Nationals": "wsh was"},
	"English Premier League": {"Arsenal": "ars", "Aston Villa": "avl|aston villa", "Bournemouth": "bou", "Brentford": "bre", "Brighton and Hove Albion": "bha|brighton", "Chelsea": "che", "Coventry City": "cov|coventry",
		"Crystal Palace": "cry|crystal palace", "Everton": "eve", "Fulham": "ful", "Hull City": "hul|hull", "Ipswich Town": "ips|ipswich", "Leeds United": "lee|leeds", "Liverpool": "liv",
		"Manchester City": "mci|manchester city|man city", "Manchester United": "mun|manchester united|man united|man utd", "Newcastle United": "new|newcastle", "Nottingham Forest": "nfo|nottingham forest|nottm forest",
		"Sunderland": "sun", "Tottenham Hotspur": "tot|tottenham|spurs"},
}

// TeamLeague gives the league of a well-known team, or nothing.
func TeamLeague(name string) string {
	for l, all := range teams {
		if _, ok := all[name]; ok {
			return l
		}
	}
	return ""
}

// KnownTeams lists the well-known teams whose name has these words.
func KnownTeams(words string) (out []string) {
	for _, all := range teams {
		for name := range all {
			if Holds(name, words) {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return
}

// Holds reports whether each of the words starts one in the name: "phil eag" is in "Philadelphia Eagles".
func Holds(name, words string) bool {
	in := " " + flat(name)
	for _, w := range strings.Fields(flat(words)) {
		if !strings.Contains(in, " "+w) {
			return false
		}
	}
	return true
}

// Words that many clubs share, so they name none.
var shared = []string{"fc", "cf", "sc", "ac", "afc", "bc", "cd", "fk", "sk", "if", "bk", "united", "city", "town", "club", "athletic", "women", "rovers", "wanderers", "county", "state", "university", "tigers", "bulldogs", "wildcats"}

// American leagues call their teams by the last word alone.
var nicknames = []string{"NFL", "NBA", "NHL", "MLB", "WNBA", "MiLB", "UFL", "PWHL", "NLL", "CFL"}

// team gives the ways a release may write a team's name: short names, then abbreviations.
func team(league, name string) (names, abbr []string) {
	full := flat(name)
	names = []string{full}
	if v, ok := teams[league][name]; ok {
		f := strings.Split(v, "|")
		abbr = strings.Fields(f[0])
		if names = append(names, f[1:]...); len(f) > 1 {
			return
		}
	}
	words := strings.Fields(full)
	if slices.Contains(nicknames, league) {
		return append(names, words[len(words)-1]), abbr
	}
	plain := slices.DeleteFunc(slices.Clone(words), func(w string) bool { return slices.Contains(shared[:14], w) || len(w) < 3 })
	if len(plain) > 0 && len(plain) < len(words) {
		names = append(names, strings.Join(plain, " "))
	}
	return
}

// tags are what releases call a league, where that isn't its name.
var tags = map[string][]string{
	"English Premier League": {"epl", "premier league"}, "Formula 1": {"formula 1", "formula1", "f1"}, "TNA Wrestling": {"tna", "impact wrestling"}, "Ring of Honor": {"roh", "ring of honor"},
	"UEFA Champions League": {"champions league", "ucl"}, "UEFA Europa League": {"europa league", "uel"}, "Spanish La Liga": {"la liga", "laliga"}, "German Bundesliga": {"bundesliga"},
	"Italian Serie A": {"serie a"}, "French Ligue 1": {"ligue 1"}, "American Major League Soccer": {"mls"}, "NCAA Division 1": {"ncaa", "ncaaf", "cfb", "college football"},
	"NCAA Division I Basketball Mens": {"ncaa", "ncaab", "ncaam", "cbb", "college basketball"}, "Professional Fighters League": {"pfl"}, "ONE Championship": {"one championship", "one fc", "one friday fights", "one fight night"},
	"MotoGP": {"motogp", "moto gp"}, "NASCAR Cup Series": {"nascar cup series", "nascar cup", "nascar"}, "IndyCar Series": {"indycar"},
}

// called lists what a release may call the league, longest first.
func called(l League) []string {
	out := slices.Clone(tags[l.Name])
	add := func(s string) {
		if s = flat(s); len(s) > 2 && !strings.HasPrefix(s, "uuid ") && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	add(l.Name)
	add(strings.ReplaceAll(l.Name, " ", ""))
	for _, o := range l.Others {
		add(o)
	}
	return out
}
