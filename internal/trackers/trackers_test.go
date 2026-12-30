package trackers

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

var some = []adapter.Seen{{TMDB: 10331, At: 1798650000}, {Episode: true, TMDB: 7225, Season: 1, Number: 1, At: 1798650000}, {Episode: true, TMDB: 7225, Season: 1, Number: 99, At: 1798653600}}

func TestMDBList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch {
		case r.URL.Query().Get("apikey") != "k":
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":"Invalid API key"}`)
		case r.URL.Path == "/user":
			fmt.Fprint(w, `{"username":"ann"}`)
		default:
			if want := `{"movies":[{"ids":{"tmdb":10331},"watched_at":"2026-12-30T17:00:00Z"}],"shows":[{"ids":{"tmdb":7225},"seasons":[{"number":1,"episodes":[{"number":1,"watched_at":"2026-12-30T17:00:00Z"},{"number":99,"watched_at":"2026-12-30T18:00:00Z"}]}]}]}`; string(b) != want {
				t.Error(string(b))
			}
			fmt.Fprint(w, `{"updated":2,"not_found":{"shows":[{"ids":{"tmdb":7225},"seasons":[{"number":1,"episodes":[{"number":99}]}]}]}}`)
		}
	}))
	defer srv.Close()
	d, _ := NewRegistry(map[string]string{"mdblist": srv.URL}).Get("mdblist")
	open := func(key string) adapter.TrackerService {
		s, _ := d.New(adapter.Values{"api_key": key})
		return s.(adapter.TrackerService)
	}
	if a, err := open("k").Account(t.Context()); a != "ann" || err != nil {
		t.Error(a, err)
	}
	if _, err := open("no").Account(t.Context()); err == nil || !strings.Contains(err.Error(), "didn't accept the key") {
		t.Error(err)
	}
	r, err := open("k").Send(t.Context(), some)
	if err != nil || r[0] != nil || r[1] != nil || r[2] == nil {
		t.Error(r, err)
	}
}

func TestSimkl(t *testing.T) {
	if _, ok := NewRegistry(nil).Get(Simkl); ok != (simklID != "") {
		t.Error("Simkl is offered without a registration")
	}
	polls, renews := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/device":
			if r.FormValue("scope") != "media:read media:write" || r.FormValue("client_id") == "" {
				t.Error(r.Form)
			}
			fmt.Fprint(w, `{"device_code":"D","user_code":"ABCD","verification_uri_complete":"https://simkl.com/pin?user_code=ABCD","expires_in":900,"interval":5}`)
		case "/oauth2/token":
			if r.FormValue("grant_type") == "refresh_token" {
				renews++
				if r.FormValue("refresh_token") == "gone" {
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":"invalid_grant"}`)
					return
				}
				fmt.Fprint(w, `{"access_token":"A2","expires_in":604800}`)
				return
			}
			if polls++; polls < 3 {
				w.WriteHeader(400)
				fmt.Fprint(w, []string{`{"error":"authorization_pending"}`, `{"error":"slow_down"}`}[polls-1])
				return
			}
			fmt.Fprint(w, `{"access_token":"A","refresh_token":"R","expires_in":604800}`)
		case "/users/settings":
			fmt.Fprint(w, `{"user":{"name":"Ann"}}`)
		default:
			b, _ := io.ReadAll(r.Body)
			if r.Header.Get("Authorization") != "Bearer A2" || !strings.Contains(string(b), `"use_tmdb_seasons":true`) {
				t.Error(r.Header, string(b))
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"added":{},"not_found":{"movies":[{"ids":{"tmdb":10331}}],"shows":[]}}`)
		}
	}))
	defer srv.Close()
	d, _ := NewRegistry(map[string]string{Simkl: srv.URL}).Get(Simkl)
	s, _ := d.New(nil)
	c := s.(Coder)
	code, err := c.Ask(t.Context())
	if err != nil || code.User != "ABCD" {
		t.Fatal(code, err)
	}
	if v, slow, err := c.Poll(t.Context(), "D"); v != nil || slow || err != nil {
		t.Error(v, slow, err)
	}
	if v, slow, err := c.Poll(t.Context(), "D"); v != nil || !slow || err != nil {
		t.Error(v, slow, err)
	}
	v, _, err := c.Poll(t.Context(), "D")
	if err != nil || v["access"] != "A" || v["refresh"] != "R" {
		t.Fatal(v, err)
	}
	s, _ = d.New(v)
	if a, err := s.(adapter.TrackerService).Account(t.Context()); a != "Ann" || err != nil || renews != 0 {
		t.Error(a, err, renews)
	}
	v["until"] = "5"
	s, _ = d.New(v)
	r, err := s.(adapter.TrackerService).Send(t.Context(), some)
	if err != nil || r[0] == nil || r[1] != nil || renews != 1 {
		t.Error(r, err, renews)
	}
	if n := s.(adapter.TrackerService).Renewed(); n["access"] != "A2" || n["refresh"] != "R" {
		t.Error(n)
	}
	v["refresh"] = "gone"
	s, _ = d.New(v)
	if _, err := s.(adapter.TrackerService).Send(t.Context(), some); err != again {
		t.Error(err)
	}
}
