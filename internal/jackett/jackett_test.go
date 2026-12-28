package jackett

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

const hash = "db7204da538f7b7e7d7602168616da8b5125b946"

func start(t *testing.T, key string, status int, count int) adapter.IndexerService {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /sub/api/v2.0/indexers/all/results/torznab/api", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "good" {
			fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><error code="100" description="Invalid API Key" />`)
			return
		}
		fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><indexers>`+strings.Repeat(`<indexer id="a" configured="true"><title>A</title></indexer>`, count)+`</indexers>`)
	})
	mux.HandleFunc("GET /sub/api/v2.0/indexers/all/results", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("apikey") != "good" {
			w.WriteHeader(401)
			return
		}
		if q.Get("Query") != "Bobs Film Part 2 2008" || q.Get("Category[]") != "2000" {
			t.Error(q)
		}
		fmt.Fprintf(w, `{"Indexers":[{"ID":"a","Status":%d,"Error":"x"}],"Results":[
			{"Title":"Hashed","Tracker":"A","Size":5,"Seeders":3,"TMDb":7,"Imdb":null,"TVDBId":null,"InfoHash":"%s","MagnetUri":null,"Link":"http://else.where/dl/a/?path=1"},
			{"Title":"Linked","Tracker":"A","Size":5,"Seeders":null,"InfoHash":null,"MagnetUri":null,"Link":"http://else.where:9/other/dl/a/?jackett_apikey=good&path=2"},
			{"Title":"Elsewhere","Tracker":"A","Size":5,"InfoHash":null,"MagnetUri":null,"Link":"http://else.where/file/3"}]}`, status, strings.ToUpper(hash))
	})
	mux.HandleFunc("GET /sub/dl/a/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") != "2" {
			t.Error(r.URL)
		}
		w.Header().Set("Location", "magnet:?xt=urn:btih:"+hash)
		w.WriteHeader(302)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	r := adapter.NewRegistry()
	Register(r)
	d, _ := r.Get("jackett")
	x, err := d.New(adapter.Values{"url": s.URL + "/sub/", "api_key": key})
	if err != nil {
		t.Fatal(err)
	}
	return x.(adapter.IndexerService)
}

var film = &adapter.Movie{Title: "Bob's Film: Part 2", Year: 2008}

func TestCheck(t *testing.T) {
	if h := start(t, "good", 2, 2).Check(t.Context()); h.State != adapter.OK || h.Details[0].Value != "2" {
		t.Error(h)
	}
	if h := start(t, "good", 2, 0).Check(t.Context()); h.State != adapter.Warning {
		t.Error(h)
	}
	if h := start(t, "bad", 2, 2).Check(t.Context()); h.State != adapter.Failed || !strings.Contains(h.Message, "API key") {
		t.Error(h)
	}
}

func TestSearch(t *testing.T) {
	c := start(t, "good", 2, 1)
	l, err := c.SearchMovie(t.Context(), film, true)
	if err != nil || len(l) != 3 || l[0].Hash != hash || l[0].Seeders != 3 || l[0].TMDB != 7 || l[0].Indexer != "A" || l[1].Hash != "" {
		t.Fatalf("%+v %v", l, err)
	}
	if err := c.Resolve(t.Context(), &l[1]); err != nil || l[1].Hash != hash {
		t.Error(l[1], err)
	}
	if err := c.Resolve(t.Context(), &l[2]); err == nil { // never asks another server
		t.Error("followed a link to somewhere else")
	}
	for _, c := range []adapter.IndexerService{start(t, "good", 1, 1), start(t, "bad", 2, 1)} {
		_, err := c.SearchMovie(t.Context(), film, false)
		if _, ok := err.(*remote.Outage); !ok {
			t.Error("a failure must not look like nothing was found:", err)
		}
	}
}
