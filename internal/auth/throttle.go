package auth

import (
	"net/netip"
	"sync"
	"time"
)

const (
	passwordWindow = time.Hour      // how long a wrong password counts
	codeWindow     = 24 * time.Hour // longer for two-step codes, which have only six digits
	mostTries      = 10000          // kept in memory at once
)

type tries struct {
	at     []time.Time // the latest ones, oldest first
	until  time.Time
	window time.Duration
}

func (e *tries) expire(now time.Time) {
	n := 0
	for n < len(e.at) && now.Sub(e.at[n]) > e.window {
		n++
	}
	e.at = e.at[n:]
}

// throttle slows down guessing. Each try counts for a while, and the more there are, the longer the wait.
type throttle struct {
	mu  sync.Mutex
	m   map[string]*tries
	now func() time.Time
}

func newThrottle() *throttle { return &throttle{m: map[string]*tries{}, now: time.Now} }

type limit struct {
	key  string // empty if it isn't counted
	free int    // tries before the first wait
	code bool
}

// wait is how long to pause after n tries.
func (l limit) wait(n int) time.Duration {
	over := n - l.free
	switch {
	case over < 0:
		return 0
	case l.code:
		return min(30*time.Second<<min(over, 6), 15*time.Minute)
	case over < 5:
		return 30 * time.Second
	case over < 15:
		return time.Minute
	}
	return 5 * time.Minute
}

// network is what counts as one visitor. One person can have a whole IPv6 network, so that counts as one.
func network(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Unmap().Is4() {
		return ip
	}
	p, err := a.WithZone("").Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}

// begin counts a try before the password is checked, so parallel guesses can't slip through.
// It returns how long to wait, or zero if the try may go ahead.
func (t *throttle) begin(ls ...limit) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for _, l := range ls {
		if e := t.m[l.key]; l.key != "" && e != nil && now.Before(e.until) {
			return e.until.Sub(now)
		}
	}
	for _, l := range ls {
		if l.key == "" {
			continue
		}
		e := t.m[l.key]
		if e == nil {
			t.room(now)
			e = &tries{window: passwordWindow}
			if l.code {
				e.window = codeWindow
			}
			t.m[l.key] = e
		}
		e.expire(now)
		if e.at = append(e.at, now); len(e.at) > 50 {
			e.at = e.at[1:]
		}
		e.until = now.Add(l.wait(len(e.at)))
	}
	return 0
}

// room keeps the list from growing without end. If it's full of recent tries, the oldest makes way.
func (t *throttle) room(now time.Time) {
	if len(t.m) < mostTries {
		return
	}
	oldest, at := "", now
	for k, e := range t.m {
		if e.expire(now); len(e.at) == 0 {
			delete(t.m, k)
		} else if last := e.at[len(e.at)-1]; oldest == "" || last.Before(at) {
			oldest, at = k, last
		}
	}
	if len(t.m) >= mostTries {
		delete(t.m, oldest)
	}
}

// forget drops everything counted under these keys.
func (t *throttle) forget(which func(key string) bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k := range t.m {
		if which(k) {
			delete(t.m, k)
		}
	}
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
		if e := t.m[k]; e != nil && len(e.at) > 0 {
			e.at = e.at[:len(e.at)-1]
			e.until = time.Time{}
		}
	}
}
