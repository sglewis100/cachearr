package trackers

import (
	"net/http"
	"strconv"
	"time"
	_ "time/tzdata" // to know when it's midnight in New York, wherever this runs
)

// Simkl allows one POST a second and, on its free plan, 500 requests a day for each person, which all of
// their apps share (api.simkl.org/resources/rate-limits). Too many too fast get an app blocked.

// simklGap is how long after one answer the next request may go. Cachearr sends Simkl nothing but POSTs.
var simklGap = 1100 * time.Millisecond

var (
	turn     = make(chan struct{}, 1) // one request at a time, whoever it's for
	answered time.Time                // guarded by turn
)

// paced spaces out every request to Simkl, and notes when someone's day is nearly used up.
type paced struct {
	next http.RoundTripper
	rest func(time.Time)
}

func (p *paced) RoundTrip(r *http.Request) (*http.Response, error) {
	ctx := r.Context()
	select {
	case turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-turn }()
	if wait := time.Until(answered.Add(simklGap)); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	res, err := p.next.RoundTrip(r)
	answered = time.Now()
	if err != nil {
		return nil, err
	}
	if until := resting(res, answered); !until.IsZero() {
		p.rest(until)
	}
	return res, nil
}

// resting is when to go on, if Simkl says so or if less than a fifth of the day's requests is left. Those
// are for the person's other apps.
func resting(res *http.Response, now time.Time) time.Time {
	if after, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && after > 0 && res.StatusCode == http.StatusTooManyRequests {
		return now.Add(min(time.Duration(after)*time.Second, 25*time.Hour))
	}
	most, err1 := strconv.Atoi(res.Header.Get("X-RateLimit-Limit"))
	left, err2 := strconv.Atoi(res.Header.Get("X-RateLimit-Remaining"))
	if err1 == nil && err2 == nil && left*5 < most {
		return newDay(now)
	}
	return time.Time{}
}

// newDay is the next midnight in New York, when Simkl counts from zero again.
func newDay(now time.Time) time.Time {
	at, err := time.LoadLocation("America/New_York")
	if err != nil {
		return now.Add(24 * time.Hour)
	}
	y, m, d := now.In(at).Date()
	return time.Date(y, m, d+1, 0, 0, 0, 0, at)
}
