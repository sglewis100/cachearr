package library

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

// tally adds up what one search did, for the log. Parts can run at the same time, so their times
// may add up to more than the whole.
type tally struct {
	mu       sync.Mutex
	start    time.Time
	part     string // the season or episode, once it's known
	note     string // how it ended
	indexers time.Duration
	cache    time.Duration
	ready    time.Duration // adding releases and reading their files
	found    int
	cached   int
	tried    int
	linked   int
	goal     int
	told     map[string]bool // services the log has mentioned already
}

type tallyKey struct{}

// slowAnswer is when an indexer or a service gets a mention in the log.
const slowAnswer = 20 * time.Second

func counting(ctx context.Context) (context.Context, *tally) {
	y := &tally{start: time.Now(), told: map[string]bool{}}
	return context.WithValue(ctx, tallyKey{}, y), y
}

// tell changes the running count, if there is one.
func tell(ctx context.Context, change func(*tally)) {
	if y, ok := ctx.Value(tallyKey{}).(*tally); ok {
		y.mu.Lock()
		defer y.mu.Unlock()
		change(y)
	}
}

// clock adds the time until its result is called to one of the counts.
func clock(ctx context.Context, which func(*tally) *time.Duration) func() {
	start := time.Now()
	return func() { tell(ctx, func(y *tally) { *which(y) += time.Since(start) }) }
}

// heard mentions a service that failed or took long, once for each search.
func (s *Service) heard(ctx context.Context, what, name string, took time.Duration, err error) {
	if ctx.Err() != nil || err == nil && took < slowAnswer {
		return
	}
	fresh := false
	tell(ctx, func(y *tally) { fresh = !y.told[name]; y.told[name] = true })
	if !fresh {
		return
	}
	if err == nil {
		s.log.Warn(what+" was slow to answer", "name", name, "took", seconds(took))
		return
	}
	// Only messages made for people are used, since others can hold an address with a key in it.
	why := "unexpected answer"
	var out *remote.Outage
	var no *adapter.Refused
	if errors.As(err, &out) {
		why = out.Message
	} else if errors.As(err, &no) {
		why = no.Message
	}
	s.log.Warn(what+" couldn't be used", "name", name, "took", seconds(took), "reason", why)
}

func seconds(d time.Duration) string { return fmt.Sprintf("%.1fs", d.Seconds()) }

// report writes one line about a finished search. An automatic one without news is only for debugging.
func (y *tally) report(ctx context.Context, log *slog.Logger, title string, person bool, err error) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if ctx.Err() != nil || y.goal == 0 {
		return
	}
	by, level := "Cachearr", slog.LevelDebug
	if person {
		by = "a person"
	}
	if person || y.linked > 0 || err != nil {
		level = slog.LevelInfo
	}
	args := []any{"title", title}
	if y.part != "" {
		args = append(args, "part", y.part)
	}
	args = append(args, "asked_by", by, "linked", fmt.Sprintf("%d of %d", y.linked, y.goal), "took", seconds(time.Since(y.start)), "indexers", seconds(y.indexers), "cache_checks", seconds(y.cache), "getting_ready", seconds(y.ready),
		"found", y.found, "usable", y.cached, "tried", y.tried)
	if y.note != "" {
		args = append(args, "note", y.note)
	}
	log.Log(ctx, level, "search finished", args...)
}
