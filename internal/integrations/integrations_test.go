package integrations

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/db"
	"cachearr/internal/jobs"
	"cachearr/internal/live"
	"cachearr/internal/secret"
)

type stub struct {
	v    adapter.Values
	hook func()
}

func (s stub) Check(context.Context) adapter.Health {
	if s.hook != nil {
		s.hook()
	}
	return adapter.Health{State: adapter.OK, Message: s.v["url"] + " " + s.v["key"]}
}

func setup(t *testing.T) (*Service, *func()) {
	d, err := db.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	var hook func()
	reg := adapter.NewRegistry()
	reg.Register(adapter.Definition{Kind: adapter.Indexer, Type: "stub", Name: "Stub",
		Fields: []adapter.Field{{Key: "url", Label: "Address", Type: adapter.URL, Required: true}, {Key: "key", Label: "Key", Type: adapter.Secret, Required: true}},
		New:    func(v adapter.Values) (adapter.Service, error) { return stub{v, hook}, nil }})
	box, _ := secret.New(make([]byte, 32))
	return New(d, box, reg, jobs.New(d, slog.New(slog.DiscardHandler)), live.New()), &hook
}

func TestSavedKeyIsNotSentToANewAddress(t *testing.T) {
	s, _ := setup(t)
	i, err := s.Save(t.Context(), "a", "", Input{Type: "stub", Values: adapter.Values{"url": "http://one", "key": "k"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Test(t.Context(), i.ID, Input{Values: adapter.Values{"url": "http://evil"}}); err == nil {
		t.Error("the saved key was reused for a different address")
	}
	if h, err := s.Test(t.Context(), i.ID, Input{Values: adapter.Values{"url": "http://one"}}); err != nil || h.Message != "http://one k" {
		t.Errorf("%+v %v", h, err)
	}
	if _, err := s.Save(t.Context(), "a", i.ID, Input{Values: adapter.Values{"url": "http://two", "key": "k2"}}); err != nil {
		t.Error(err)
	}
}

// Some addresses are secret themselves, as a webhook's can be.
func TestSavedKeyIsNotSentToANewSecretAddress(t *testing.T) {
	s, _ := setup(t)
	s.reg.Register(adapter.Definition{Kind: adapter.Indexer, Type: "hook", Name: "Hook",
		Fields: []adapter.Field{{Key: "url", Label: "Address", Type: adapter.Secret, Address: true, Required: true}, {Key: "key", Label: "Key", Type: adapter.Secret}},
		New:    func(v adapter.Values) (adapter.Service, error) { return stub{v, nil}, nil }})
	i, err := s.Save(t.Context(), "a", "", Input{Type: "hook", Values: adapter.Values{"url": "http://one", "key": "k"}})
	if err != nil {
		t.Fatal(err)
	}
	for to, want := range map[string]string{"http://one": "http://one k", "http://evil": "http://evil "} {
		if h, err := s.Test(t.Context(), i.ID, Input{Values: adapter.Values{"url": to}}); err != nil || h.Message != want {
			t.Errorf("%s: %q %v, want %q", to, h.Message, err, want)
		}
	}
}

func TestLateResultIsDropped(t *testing.T) {
	s, hook := setup(t)
	i, _ := s.Save(t.Context(), "a", "", Input{Type: "stub", Values: adapter.Values{"url": "http://one", "key": "k"}})
	*hook = func() {
		*hook = nil
		if _, err := s.Save(t.Context(), "a", i.ID, Input{Values: adapter.Values{"url": "http://two", "key": "k"}}); err != nil {
			t.Error(err)
		}
	}
	got, err := s.Check(t.Context(), i.ID)
	if err != nil || got.Health.State != adapter.Unknown {
		t.Errorf("a result for old settings was kept: %+v %v", got.Health, err)
	}
}

func TestOneFailedCheckIsNotNews(t *testing.T) {
	s, _ := setup(t)
	var now adapter.State
	s.reg.Register(adapter.Definition{Kind: adapter.Indexer, Type: "moody", Name: "Moody", New: func(adapter.Values) (adapter.Service, error) { return moody{&now}, nil }})
	i, err := s.Save(t.Context(), "a", "", Input{Type: "moody"})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for n, x := range []struct {
		state adapter.State
		news  bool
	}{{adapter.OK, true}, {adapter.Failed, false}, {adapter.OK, false}, {adapter.Failed, false}, {adapter.Failed, true}, {adapter.Failed, false}, {adapter.OK, true},
		{adapter.Warning, true}, {adapter.Failed, false}, {adapter.Warning, false}, {adapter.Failed, false}, {adapter.Failed, true}, {adapter.Warning, true}} {
		now = x.state
		got, err := s.Check(t.Context(), i.ID)
		if err != nil || got.Health.State != x.state {
			t.Fatalf("%d: %+v %v", n, got, err)
		}
		var count int
		s.db.QueryRow("SELECT COUNT(*) FROM events WHERE action LIKE 'integration.health%'").Scan(&count)
		if (count > seen) != x.news {
			t.Errorf("%d: %s gave news: %v", n, x.state, count > seen)
		}
		seen = count
	}
}

type moody struct{ now *adapter.State }

func (m moody) Check(context.Context) adapter.Health { return adapter.Health{State: *m.now} }

func TestWrongKeyFileIsExplained(t *testing.T) {
	s, _ := setup(t)
	i, _ := s.Save(t.Context(), "a", "", Input{Type: "stub", Values: adapter.Values{"url": "http://one", "key": "k"}})
	other := make([]byte, 32)
	other[0] = 1
	s.box, _ = secret.New(other)
	got, err := s.Check(t.Context(), i.ID)
	if err != nil || got.Health.State != adapter.Failed || got.Health.Fix == "" {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := s.Save(t.Context(), "a", i.ID, Input{Values: adapter.Values{"key": "again"}}); err != nil {
		t.Errorf("entering the key again should repair it: %v", err)
	}
}
