// Package timing holds how long Cachearr waits for things. Admins can change each within a sensible range.
package timing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"cachearr/internal/events"
)

// Value is one of them.
type Value struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Name  string `json:"name"`
	Help  string `json:"help"`
	Unit  string `json:"unit"` // minutes, hours, days, files, or switch for something that's on (1) or off (0)
	Min   int    `json:"min"`
	Max   int    `json:"max"`
	Usual int    `json:"usual"`
}

const (
	Strike1, Strike2, Strike3             = "strike1", "strike2", "strike3"
	Round, Brake, Pause, Standby          = "round", "brake", "pause", "standby"
	Movie1, Movie2                        = "movie1", "movie2"
	Episode1, Episode2, Episode3, Longest = "episode1", "episode2", "episode3", "longest"
	Upgrade                               = "upgrade"
	Services, Viewing                     = "services", "viewing"
	Gather, News, Scores                  = "gather", "news", "scores"
)

const (
	blacklist = "Blacklist"
	health    = "File Checks and Repairs"
	searches  = "Searches"
	checks    = "Regular Updates"
	kept      = "Notifications and Scores"
)

// Values lists them the way the page shows them.
var Values = []Value{
	{Strike1, blacklist, "After the first failure", "How long a release isn't used once its file couldn't be read. A change counts for failures from then on, so what's on the Blacklist now keeps its dates.", "days", 1, 7, 1},
	{Strike2, blacklist, "After the second failure", "", "days", 1, 30, 3},
	{Strike3, blacklist, "After the third failure", "", "days", 30, 365, 180},
	{Round, health, "Time between rounds of checks", "A file that can't be read is read again after this long, before it counts as broken.", "minutes", 5, 60, 10},
	{Brake, health, "Failures that pause repairs", "When this many files fail within an hour, or more than 1 in 20 of them, something bigger is probably wrong.", "files", 10, 200, 20},
	{Pause, health, "Read them again after a pause", "How long repairs stay paused before Cachearr reads the failed files again and decides whether to go on.", "minutes", 20, 180, 60},
	{Standby, health, "Use backups during a pause", "Files that can't be read switch to their backup, if that plays. Nothing is searched for, replaced or put on the Blacklist until the pause is over.", "switch", 0, 1, 1},
	{Movie1, searches, "Movies out less than 14 days", "How long to wait before searching again when nothing was found.", "hours", 1, 12, 2},
	{Movie2, searches, "Movies out less than 90 days", "", "hours", 4, 48, 8},
	{Episode1, searches, "Episodes on their first day", "", "minutes", 15, 180, 30},
	{Episode2, searches, "Episodes in their first week", "", "hours", 1, 12, 3},
	{Episode3, searches, "Episodes in their first 60 days", "", "hours", 6, 48, 12},
	{Longest, searches, "Older titles and backups, at most", "The wait starts at a day, and grows by a day with each search that finds nothing.", "days", 3, 30, 7},
	{Upgrade, searches, "Looking for an upgrade, at most", "This wait starts at a day too, and grows faster.", "days", 7, 90, 30},
	{Services, checks, "Check services with a problem", "Services that work are checked a third as often.", "minutes", 5, 60, 5},
	{Viewing, checks, "Update watch history and trackers", "", "minutes", 5, 60, 15},
	{Gather, kept, "Gather news before sending it", "Several things that happen at once then come as one message.", "minutes", 1, 30, 2},
	{News, kept, "Keep news on the Notifications page", "", "days", 30, 365, 90},
	{Scores, kept, "Keep scores from OMDb", "", "days", 7, 60, 14},
}

var units = map[string]time.Duration{"minutes": time.Minute, "hours": time.Hour, "days": 24 * time.Hour}

func find(id string) *Value {
	for i := range Values {
		if Values[i].ID == id {
			return &Values[i]
		}
	}
	panic("no such timing: " + id)
}

// Timing has the values in use. A nil one has the usual ones.
type Timing struct {
	db  *sql.DB
	set atomic.Pointer[map[string]int]
	// Changed is called after they were.
	Changed func()
}

// New reads what was saved. What's missing, or out of range since an update, is as usual.
func New(ctx context.Context, db *sql.DB) (*Timing, error) {
	t := &Timing{db: db}
	saved := map[string]int{}
	var v string
	err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key='timing'").Scan(&v)
	if err == nil {
		err = json.Unmarshal([]byte(v), &saved)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	t.set.Store(&saved)
	return t, nil
}

// Number is a value in its own unit.
func (t *Timing) Number(id string) int {
	v := find(id)
	if t != nil {
		if p := t.set.Load(); p != nil {
			if n, ok := (*p)[id]; ok && n >= v.Min && n <= v.Max {
				return n
			}
		}
	}
	return v.Usual
}

// On reports whether a switch is on.
func (t *Timing) On(id string) bool { return t.Number(id) == 1 }

// For is a value as a time.
func (t *Timing) For(id string) time.Duration {
	return time.Duration(t.Number(id)) * units[find(id).Unit]
}

// Now has every value in use.
func (t *Timing) Now() map[string]int {
	out := map[string]int{}
	for _, v := range Values {
		out[v.ID] = t.Number(v.ID)
	}
	return out
}

// Bad says what's wrong with values, by their ID.
type Bad map[string]string

func (b Bad) Error() string { return "Some values are out of range." }

// Save checks and keeps values. Those that are left out become as usual.
func (t *Timing) Save(ctx context.Context, actor string, set map[string]int) error {
	bad, keep, all := Bad{}, map[string]int{}, map[string]int{}
	for _, v := range Values {
		n, ok := set[v.ID]
		if !ok {
			n = v.Usual
		}
		if n < v.Min || n > v.Max {
			bad[v.ID] = fmt.Sprintf("Choose from %d to %d %s.", v.Min, v.Max, v.Unit)
		}
		if all[v.ID] = n; n != v.Usual {
			keep[v.ID] = n
		}
	}
	for _, x := range [][2]string{{Strike1, Strike2}, {Strike2, Strike3}} {
		if bad[x[0]] == "" && bad[x[1]] == "" && all[x[1]] < all[x[0]] {
			bad[x[1]] = "This can't be shorter than after the failure before it."
		}
	}
	if len(bad) > 0 {
		return bad
	}
	b, err := json.Marshal(keep)
	if err != nil {
		return err
	}
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES('timing',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", string(b)); err != nil {
		return err
	}
	if err := events.Add(ctx, tx, actor, "settings.timing_changed", "", ""); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	t.set.Store(&keep)
	if t.Changed != nil {
		t.Changed()
	}
	return nil
}
