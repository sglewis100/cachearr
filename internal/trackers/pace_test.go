package trackers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"cachearr/internal/adapter"
)

func init() { simklGap = time.Millisecond } // the other tests needn't wait

// Two people's requests, sent all at once, still reach Simkl more than a second apart.
func TestPace(t *testing.T) {
	was := simklGap
	simklGap = 1100 * time.Millisecond
	defer func() { simklGap = was }()
	var mu sync.Mutex
	var at []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Error("it sent a", r.Method, "which the pace wasn't made for")
		}
		mu.Lock()
		at = append(at, time.Now())
		mu.Unlock()
		fmt.Fprint(w, `{"user":{"name":"Ann"}}`)
	}))
	defer srv.Close()
	d, _ := NewRegistry(map[string]string{Simkl: srv.URL}).Get(Simkl)
	var all sync.WaitGroup
	for n := range 4 {
		all.Go(func() {
			s, _ := d.New(adapter.Values{"access": fmt.Sprint(n % 2), "until": "9999999999"})
			if _, err := s.(adapter.TrackerService).Account(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	// Someone who doesn't wait any more doesn't hold up the others.
	short, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	s, _ := d.New(adapter.Values{"access": "x", "until": "9999999999"})
	s.(adapter.TrackerService).Account(short)
	all.Wait()
	for i := range at[1:] {
		if gap := at[i+1].Sub(at[i]); gap < time.Second {
			t.Error("two requests were only", gap, "apart")
		}
	}
	if len(at) < 4 {
		t.Error("only", len(at), "arrived")
	}
}

func TestSimklRests(t *testing.T) {
	head, code := map[string]string{}, 201
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range head {
			w.Header().Set(k, v)
		}
		w.WriteHeader(code)
		fmt.Fprint(w, `{"not_found":{}}`)
	}))
	defer srv.Close()
	d, _ := NewRegistry(map[string]string{Simkl: srv.URL}).Get(Simkl)
	send := func() (time.Time, error) {
		s, _ := d.New(adapter.Values{"access": "A", "until": "9999999999"})
		_, err := s.(adapter.TrackerService).Send(t.Context(), some)
		return s.(interface{ Rest() time.Time }).Rest(), err
	}
	if at, err := send(); !at.IsZero() || err != nil {
		t.Error("without a word about limits:", at, err)
	}
	head = map[string]string{"X-RateLimit-Limit": "500", "X-RateLimit-Remaining": "100"}
	if at, err := send(); !at.IsZero() || err != nil {
		t.Error("with a fifth left:", at, err)
	}
	head["X-RateLimit-Remaining"] = "99"
	if at, err := send(); err != nil || time.Until(at) <= 0 || time.Until(at) > 25*time.Hour {
		t.Error("with less than a fifth left:", at, err)
	}
	head, code = map[string]string{"Retry-After": "7200"}, 429
	if at, err := send(); err == nil || time.Until(at).Round(time.Minute) != 2*time.Hour {
		t.Error("with nothing left:", at, err)
	}
	head = nil // too fast, which is no matter of the day
	if at, err := send(); err == nil || !at.IsZero() {
		t.Error("too fast:", at, err)
	}
}

func TestNewDay(t *testing.T) {
	for in, want := range map[string]string{
		"2026-12-31T04:59:00Z": "2026-12-31T05:00:00Z",
		"2026-12-31T05:00:00Z": "2027-01-01T05:00:00Z",
		"2027-07-04T03:00:00Z": "2027-07-04T04:00:00Z",
		"2027-03-14T06:00:00Z": "2027-03-15T04:00:00Z", // the night the clocks change
	} {
		at, _ := time.Parse(time.RFC3339, in)
		if got := newDay(at).UTC().Format(time.RFC3339); got != want {
			t.Error(in, got, want)
		}
	}
}
