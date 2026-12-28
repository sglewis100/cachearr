package ratssearch

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

const hash = "c28ef1a42ffe370e84c376c1514ab914a975cd2d"

func start(t *testing.T, stats, found string) adapter.IndexerService {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/stats.get", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, stats) })
	mux.HandleFunc("GET /api/search.torrents", func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("text") != "Night Day 2010" || q.Get("type") != "video" {
			t.Error(q)
		}
		fmt.Fprint(w, found)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	r := adapter.NewRegistry()
	Register(r)
	d, _ := r.Get("ratssearch")
	c, err := d.New(adapter.Values{"url": s.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c.(adapter.IndexerService)
}

func TestCheck(t *testing.T) {
	for stats, want := range map[string]adapter.State{`{"success":true,"data":{"torrents":4}}`: adapter.OK, `{"success":true,"data":{"torrents":0}}`: adapter.Warning, `{"hello":1}`: adapter.Failed, `<html>`: adapter.Failed} {
		if h := start(t, stats, "").Check(t.Context()); h.State != want {
			t.Error(stats, h)
		}
	}
}

func TestSearch(t *testing.T) {
	film := &adapter.Movie{Title: "Night & Day", Year: 2010}
	l, err := start(t, "", `{"success":true,"data":[{"hash":"`+hash+`","name":"Night.and.Day.2010","size":3,"seeders":-1},{"hash":"junk","name":"x"}]}`).SearchMovie(t.Context(), film, true)
	if err != nil || len(l) != 1 || l[0].Hash != hash || l[0].Size != 3 || l[0].Seeders != 0 {
		t.Errorf("%+v %v", l, err)
	}
	_, err = start(t, "", `{"success":false,"error":"x"}`).SearchMovie(t.Context(), film, false)
	if _, ok := err.(*remote.Outage); !ok {
		t.Error(err)
	}
}
