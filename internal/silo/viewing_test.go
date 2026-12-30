package silo

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

func TestViewings(t *testing.T) {
	const cat = "/api/v2/admin/users/u1/profiles/p1/catalog"
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/v2/admin/users":
			fmt.Fprint(w, `{"items":[{"id":"u1","username":"ann"}],"page":{}}`)
		case "/api/v2/admin/users/u1/profiles":
			fmt.Fprint(w, `{"items":[{"id":"p1","name":"Living Room"}]}`)
		case cat:
			if !strings.Contains(q.Get("groups"), `"field":"watched"`) {
				t.Error("it asked for everything")
			}
			if q.Get("type") == "movie" {
				fmt.Fprint(w, `{"items":[{"content_id":"m1","type":"movie","title":"Charade","year":1963,"tmdb_id":"4808","runtime":113}],"total":1,"page":{}}`)
			} else {
				fmt.Fprint(w, `{"items":[],"total":0,"page":{}}`)
			}
		case "/api/v2/admin/catalog/items":
			asked++
			if asked == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(429)
				fmt.Fprint(w, `{}`)
				return
			}
			if slices.Contains(q["content_ids"], "s1") {
				fmt.Fprint(w, `{"items":[{"content_id":"s1","type":"series","title":"Night Gallery","year":1969,"tmdb_id":"5","tvdb_id":"6"}],"page":{}}`)
			} else {
				fmt.Fprint(w, `{"items":[{"content_id":"e1","type":"episode","title":"The Cemetery","series_id":"s1"}],"page":{}}`)
			}
		case "/api/v2/admin/playback-history":
			if q.Get("profile_id") != "p1" || q.Get("user_id") != "u1" {
				t.Error("it asked about everyone")
			}
			fmt.Fprint(w, `{"items":[{"session_id":"x1","media_item_id":"e1","media_type":"episode","media_title":"The Cemetery","series_title":"Night Gallery","season_number":1,"episode_number":2,"started_at":"2026-12-30T10:00:00.000Z","ended_at":"2026-12-30T10:20:00.000Z","start_position_seconds":60,"end_position_seconds":1200,"duration_seconds":3000,"played_seconds":1100,"completed":false,"client_name":"iPad"},
				{"session_id":"x2","media_item_id":"gone","media_type":"movie","media_title":"Lost","started_at":"2026-12-29T10:00:00Z","ended_at":"2026-12-29T11:00:00Z","end_position_seconds":3600,"duration_seconds":3600,"completed":true}],"page":{}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	reg := adapter.NewRegistry()
	Register(reg)
	d, _ := reg.Get("silo")
	x, err := d.New(adapter.Values{"url": srv.URL, "api_key": "k"})
	if err != nil {
		t.Fatal(err)
	}
	s := x.(adapter.Historian)
	who, err := s.Viewers(t.Context())
	if err != nil || len(who) != 1 || who[0] != (adapter.Viewer{ID: "u1/p1", Name: "Living Room", Detail: "ann"}) {
		t.Errorf("%+v %v", who, err)
	}
	v, err := s.Viewings(t.Context(), "u1/p1", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Marks) != 1 || v.Marks[0].What.TMDB != 4808 || v.Marks[0].What.Length != 113*60 || !v.All || v.Next != "1798626000" {
		t.Errorf("%+v", v)
	}
	if len(v.Plays) != 2 || v.Plays[0].What.Title != "Lost" || !v.Plays[0].Finished || v.Plays[0].Seconds != -1 {
		t.Fatalf("%+v", v.Plays)
	}
	if p := v.Plays[1]; p.What.Title != "Night Gallery" || p.What.TMDB != 5 || p.What.Number != 2 || p.What.Length != 3000 || p.Seconds != 1100 || p.Start != 60 || p.Position != 1200 || p.Device != "iPad" || p.Finished {
		t.Errorf("%+v", p)
	}
	if asked != 3 { // refused once, then the items and their shows
		t.Error("asked", asked)
	}
	if v, err = s.Viewings(t.Context(), "u1/p1", v.Next, 1); err != nil || v.All || len(v.Marks) != 0 {
		t.Errorf("the second time: %+v %v", v, err)
	}
}
