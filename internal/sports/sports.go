// Package sports holds the rules for sports: which program an event belongs to, what to grab before anyone
// chooses, how likely a cached file is, and whether a release is a certain event. It reads and sends nothing.
package sports

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Event is one game, race, show or fight card.
type Event struct {
	ID, Name, Season, Round string
	Day                     string // YYYY-MM-DD, where it takes place
	Starts                  int64  // 0 if only the day is known
	Home, Away              string
}

func (e *Event) game() bool { return e.Home != "" && e.Away != "" }

// League is what the rules need to know about one.
type League struct {
	Name, Sport, Country string
	Others               []string // its other names
}

// What to do with the events of a program.
const (
	Grab     = "grab"
	Teams    = "teams"    // only those of followed teams or fighters
	Optional = "optional" // off until someone turns it on
	Skip     = "skip"
)

//go:embed leagues.txt
var estimates string

// Estimate is how likely a league's events are to be cached, from 0 to 10, before anything is known.
type Estimate struct {
	Country string
	Score   int
}

var known = func() map[string]Estimate {
	out := map[string]Estimate{}
	for line := range strings.Lines(estimates) {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) == 3 {
			id, _ := strconv.Atoi(f[0])
			n, _ := strconv.Atoi(f[2])
			out[fmt.Sprintf("lg-%06d", id)] = Estimate{f[1], n}
		}
	}
	return out
}()

// Known gives the estimate for a league that has events now.
func Known(id string) (Estimate, bool) { e, ok := known[id]; return e, ok }

// Move is what an event does to a program's score.
func Move(score int, found bool) int {
	if found {
		return min(score+1, 10)
	}
	return max(score-1, 0)
}

// Window is how long a cached file may take to turn up after an event.
const Window = 3 * 24 * time.Hour

// Length is roughly how long an event lasts, in minutes. Parts of a card are shorter.
func Length(sport, name, part string) int {
	switch part {
	case EarlyPrelims:
		return 90
	case Prelims, MainCard:
		return 130
	case Highlights:
		return 15
	case Condensed:
		return 45
	}
	switch sport {
	case "Combat":
		if part == Full {
			return 330
		}
		return 150
	case "Motorsport":
		if s := session(name); s != "" && s != "Race" {
			return 75
		}
		return 130
	case "Soccer", "Basketball", "Rugby", "Field Hockey", "Handball":
		return 115
	case "Golf", "Cricket", "Tennis":
		return 300
	}
	return 170
}

// Ends is when an event should be over. A missing time counts as late in the evening in America.
func Ends(e *Event, sport string) time.Time {
	if e.Starts > 0 {
		return time.Unix(e.Starts, 0).Add(max(2*time.Hour, time.Duration(Length(sport, e.Name, ""))*time.Minute))
	}
	d, err := time.Parse(time.DateOnly, e.Day)
	if err != nil {
		return time.Time{}
	}
	return d.Add(29 * time.Hour)
}
