package library

import (
	"context"
	"fmt"
	"sync"

	"cachearr/internal/events"
)

// refusals collects the releases one search had to skip, so its log gets one line for all of them.
type refusals struct {
	mu      sync.Mutex
	names   []string
	reasons []string
	count   map[string]int
}

type refusalsKey struct{}

func collecting(ctx context.Context) (context.Context, *refusals) {
	x := &refusals{count: map[string]int{}}
	return context.WithValue(ctx, refusalsKey{}, x), x
}

// skipped records that a release was skipped, or keeps it for the end of the search.
func (s *Service) skipped(ctx context.Context, id, title, release, reason string) error {
	if x, _ := ctx.Value(refusalsKey{}).(*refusals); x != nil {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.count[reason] == 0 {
			x.reasons = append(x.reasons, reason)
		}
		x.count[reason]++
		x.names = append(x.names, release)
		return nil
	}
	return events.AddFor(ctx, s.db, id, events.System, "movie.release_failed", title, release+": "+reason)
}

func (x *refusals) write(ctx context.Context, s *Service, id, title string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.names) == 0 {
		return
	}
	action, detail := "movie.release_failed", x.names[0]+": "+x.reasons[0]
	if n := len(x.names); n > 1 {
		action, detail = "movie.releases_failed", fmt.Sprint(n)
		for _, r := range x.reasons {
			detail += "\n" + r
			if len(x.reasons) > 1 {
				detail += fmt.Sprintf(" (%d)", x.count[r])
			}
		}
	}
	if err := events.AddFor(context.WithoutCancel(ctx), s.db, id, events.System, action, title, detail); err != nil {
		s.log.Error("could not log skipped releases", "error", err)
	}
	x.names, x.reasons, x.count = nil, nil, map[string]int{}
}
