package release

import (
	"fmt"
	"slices"
	"time"

	"cachearr/internal/adapter"
)

// rivals lists the other shows of the same name that a release could belong to. A show is ruled
// out only by what the release itself says: its date, or a season the other show never had.
func (s *Series) rivals(n Numbers) []adapter.Namesake {
	return slices.DeleteFunc(slices.Clone(s.Namesakes), func(x adapter.Namesake) bool {
		if len(n.Episodes) == 0 && n.Date != "" {
			if x.Ended && x.Last == "" { // an entry nobody filled in is no match for a well-known show that's still on
				return !adapter.Over(s.Stage) && s.Votes >= 10*max(x.Votes, 1)
			}
			return x.Ended && n.Date > shift(x.Last, 7) || x.First != "" && n.Date < shift(x.First, -7)
		}
		season := n.Season
		if len(n.Episodes) == 0 {
			season = slices.Max(append([]int{0}, n.Seasons...))
		}
		return x.Ended && x.Seasons > 0 && season > x.Seasons+1 // sites don't always count seasons alike
	})
}

// shift moves a date by some days, since time zones and lists differ a little.
func shift(date string, days int) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, days).Format(time.DateOnly)
}

func sameName(x adapter.Namesake) string {
	if x.Year == 0 {
		return "another show of the same name"
	}
	return fmt.Sprintf("the %d show of the same name", x.Year)
}
