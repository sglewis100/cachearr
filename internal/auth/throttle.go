package auth

import (
	"sync"
	"time"
)

type tries struct {
	count int
	until time.Time
	last  time.Time
}

// throttle slows repeated sign-in failures: once the free tries are used, each further
// failure doubles the wait, up to 15 minutes.
type throttle struct {
	mu  sync.Mutex
	m   map[string]*tries
	now func() time.Time
}

func newThrottle() *throttle { return &throttle{m: map[string]*tries{}, now: time.Now} }

type limit struct {
	key  string
	free int
}

// begin counts a try before the password is checked, so parallel guesses can't slip through.
// It returns how long to wait, or zero if the try may go ahead.
func (t *throttle) begin(ls ...limit) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if len(t.m) > 10000 {
		for k, v := range t.m {
			if now.Sub(v.last) > time.Hour {
				delete(t.m, k)
			}
		}
	}
	for _, l := range ls {
		if e := t.m[l.key]; e != nil && now.Before(e.until) {
			return e.until.Sub(now)
		}
	}
	for _, l := range ls {
		e := t.m[l.key]
		if e == nil || now.Sub(e.last) > time.Hour {
			e = &tries{}
			t.m[l.key] = e
		}
		e.count++
		e.last = now
		if over := e.count - l.free; over >= 0 {
			e.until = now.Add(min(30*time.Second<<min(over, 6), 15*time.Minute))
		}
	}
	return 0
}

// succeeded forgets failures for the account, and takes back this try from the address.
// The address keeps its other failures, so signing in to one account doesn't reset guesses at others.
func (t *throttle) succeeded(account string, others ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.m, account)
	t.takeBack(others)
}

// refund takes back a try that was neither a success nor a failure. Earlier failures still count.
func (t *throttle) refund(keys ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.takeBack(keys)
}

func (t *throttle) takeBack(keys []string) {
	for _, k := range keys {
		if e := t.m[k]; e != nil {
			e.count--
			e.until = time.Time{}
		}
	}
}
