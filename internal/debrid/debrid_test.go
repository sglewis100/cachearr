package debrid

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
)

func TestHealth(t *testing.T) {
	srv := httptest.NewServer(fake.Handler())
	defer srv.Close()
	reg := adapter.NewRegistry()
	Register(reg, map[string]string{"torbox": srv.URL, "realdebrid": srv.URL, "alldebrid": srv.URL})
	cases := []struct {
		key   string
		state adapter.State
		says  string
		only  string
	}{
		{"good", adapter.OK, "Connected", ""}, {"expiring", adapter.Warning, "expires soon", ""}, {"expired", adapter.Failed, "expired", ""},
		{"wrong-key-123", adapter.Failed, "didn't accept the API key", ""}, {"limited", adapter.Warning, "limiting", ""},
		{"down", adapter.Failed, "having problems", ""}, {"garbage", adapter.Failed, "doesn't understand", ""}, {"redirect", adapter.Failed, "doesn't understand", ""},
		{"free", adapter.Warning, "free plan", "torbox"}, {"free", adapter.Failed, "no active paid plan", "realdebrid"}, {"free", adapter.Failed, "no active paid plan", "alldebrid"},
		{"blocked", adapter.Failed, "refused access", "realdebrid"}, {"blocked", adapter.Failed, "blocked this new location", "alldebrid"},
	}
	for _, d := range reg.List() {
		for _, c := range cases {
			if c.only != "" && c.only != d.Type {
				continue
			}
			t.Run(d.Type+"/"+c.key, func(t *testing.T) {
				s, _ := d.New(adapter.Values{"api_key": c.key})
				h := s.Check(t.Context())
				if h.State != c.state || !strings.Contains(h.Message, c.says) {
					t.Fatalf("got %+v", h)
				}
				if h.State != adapter.OK && h.Fix == "" {
					t.Error("a problem needs a suggested fix")
				}
				b, _ := json.Marshal(h)
				if strings.Contains(string(b), "private@") || strings.Contains(string(b), "wrong-key") {
					t.Errorf("private details in result: %s", b)
				}
			})
		}
	}
}

func TestUnreachableAndSlow(t *testing.T) {
	srv := httptest.NewServer(fake.Handler())
	reg := adapter.NewRegistry()
	Register(reg, map[string]string{"torbox": srv.URL})
	d, _ := reg.Get("torbox")
	s, _ := d.New(adapter.Values{"api_key": "slow"})
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if h := s.Check(ctx); !strings.Contains(h.Message, "too long") {
		t.Errorf("slow: %+v", h)
	}
	srv.Close()
	if h := s.Check(t.Context()); !strings.Contains(h.Message, "Couldn't reach") {
		t.Errorf("closed: %+v", h)
	}
}

// The privacy promise: each adapter talks only to its own service.
func TestContactsOnlyItsOwnService(t *testing.T) {
	allowed := map[string]string{"torbox": "api.torbox.app", "realdebrid": "api.real-debrid.com", "alldebrid": "api.alldebrid.com"}
	reg := adapter.NewRegistry()
	Register(reg, nil)
	if len(reg.List()) != len(allowed) {
		t.Fatal("add new services to this list")
	}
	for _, d := range reg.List() {
		s, _ := d.New(adapter.Values{"api_key": "k"})
		var hosts []*url.URL
		httpOf(s).Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			hosts = append(hosts, r.URL)
			return nil, context.Canceled
		})
		s.Check(t.Context())
		if len(hosts) == 0 {
			t.Errorf("%s made no request", d.Type)
		}
		for _, u := range hosts {
			if u.Host != allowed[d.Type] || u.Scheme != "https" || strings.Contains(u.String(), "=k") {
				t.Errorf("%s contacted %s", d.Type, u)
			}
		}
	}
}

func httpOf(s adapter.Service) *http.Client {
	if t, ok := s.(*torbox); ok {
		return t.c.HTTP
	}
	return s.(*service).c.HTTP
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTorBoxOptions(t *testing.T) {
	reg := adapter.NewRegistry()
	Register(reg, nil)
	d, _ := reg.Get("torbox")
	for _, x := range []struct {
		in     adapter.Values
		limits adapter.Limits
		usenet bool
	}{
		{adapter.Values{"api_key": "k"}, adapter.Limits{MaxSize: 200e9}, false},
		{adapter.Values{"api_key": "k", "max_size": "", "usenet": "true"}, adapter.Limits{}, true},
		{adapter.Values{"api_key": "k", "max_size": "999999999999", "download_limit": "500"}, adapter.Limits{MaxSize: 1e18, Quota: 500e9}, false},
	} {
		v, bad := d.Validate(x.in)
		if len(bad) > 0 {
			t.Fatal(bad)
		}
		s, _ := d.New(v)
		if b := s.(*torbox); b.Limits() != x.limits || b.UsesUsenet() != x.usenet {
			t.Errorf("%v: %+v %v", x.in, b.Limits(), b.UsesUsenet())
		}
	}
	if s, _ := d.New(adapter.Values{"api_key": "k"}); s.(*torbox).Limits().MaxSize != 200e9 {
		t.Error("settings saved before this one existed have no limit")
	}
}
