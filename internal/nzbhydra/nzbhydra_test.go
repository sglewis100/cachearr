package nzbhydra

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

const (
	hash = "db7204da538f7b7e7d7602168616da8b5125b946"
	head = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`
	rss  = head + `<rss xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/" xmlns:torznab="http://torznab.com/schemas/2015/feed" version="2.0"><channel><title>NZBHydra 2</title>`
)

type server struct {
	stats           string // "" when it keeps them to itself
	noTorrents, nzb bool
}

func start(t *testing.T, key string, s *server) adapter.IndexerService {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("apikey") == "good" {
			return true
		}
		fmt.Fprint(w, head+`<error code="100" description="Wrong api key"/>`)
		return false
	}
	mux.HandleFunc("GET /api", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !ok(w, r):
		case r.URL.Query().Get("t") == "caps":
			fmt.Fprint(w, head+`<caps><server title="NZBHydra 2"/></caps>`)
		default:
			s.nzb = true
			fmt.Fprint(w, rss+`<item><title>Post</title><link>http://else.where/getnzb/api/-34?apikey=good</link><guid isPermaLink="false">-34</guid><size>9</size><newznab:attr name="hydraIndexerName" value="N"/></item></channel></rss>`)
		}
	})
	mux.HandleFunc("GET /torznab/api", func(w http.ResponseWriter, r *http.Request) {
		if !ok(w, r) {
			return
		}
		if s.noTorrents {
			w.WriteHeader(500)
			return
		}
		fmt.Fprint(w, rss+`<item><title>Hashed &amp; more</title><link>http://else.where/gettorrent/api/1?apikey=good</link><guid>1</guid><size>5</size><torznab:attr name="infohash" value="`+hash+`"/><torznab:attr name="seeders" value="4"/><torznab:attr name="imdb" value="tt0012"/><torznab:attr name="hydraIndexerName" value="T"/></item>
			<item><title>Linked</title><link>http://else.where/gettorrent/api/-2?apikey=good</link><guid>-2</guid><size>5</size></item></channel></rss>`)
	})
	mux.HandleFunc("POST /api/stats/indexers", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		json.NewDecoder(r.Body).Decode(&b)
		if b["apikey"] != "good" || s.stats == "" {
			w.WriteHeader(500)
			return
		}
		fmt.Fprint(w, s.stats)
	})
	mux.HandleFunc("GET /gettorrent/api/-2", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "magnet:?xt=urn:btih:"+hash)
		w.WriteHeader(302)
	})
	mux.HandleFunc("GET /getnzb/api/-34", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<nzb/>") })
	x := httptest.NewServer(mux)
	t.Cleanup(x.Close)
	r := adapter.NewRegistry()
	Register(r)
	d, _ := r.Get("nzbhydra2")
	c, err := d.New(adapter.Values{"url": x.URL, "api_key": key})
	if err != nil {
		t.Fatal(err)
	}
	return c.(adapter.IndexerService)
}

const (
	mixed = `[{"state":"ENABLED"},{"state":"DISABLED_SYSTEM_TEMPORARY"},{"state":"DISABLED_USER"}]`
	down  = `[{"state":"DISABLED_SYSTEM"}]`
)

func TestCheck(t *testing.T) {
	if h := start(t, "good", &server{stats: mixed}).Check(t.Context()); h.State != adapter.OK || h.Details[0].Value != "1 of 2" {
		t.Error(h)
	}
	if h := start(t, "good", &server{stats: down}).Check(t.Context()); h.State != adapter.Warning {
		t.Error(h)
	}
	if h := start(t, "good", &server{}).Check(t.Context()); h.State != adapter.OK || len(h.Details) != 0 {
		t.Error(h)
	}
	if h := start(t, "bad", &server{stats: mixed}).Check(t.Context()); h.State != adapter.Failed || !strings.Contains(h.Message, "API key") {
		t.Error(h)
	}
}

func TestSearch(t *testing.T) {
	s := &server{stats: mixed}
	c := start(t, "good", s)
	l, err := c.SearchTV(t.Context(), "Open Show S01", false)
	if err != nil || len(l) != 2 || s.nzb || l[0].Hash != hash || l[0].Title != "Hashed & more" || l[0].Seeders != 4 || l[0].IMDB != 12 || l[0].Indexer != "T" || l[0].Size != 5 {
		t.Fatalf("%+v %v", l, err)
	}
	if err := c.Resolve(t.Context(), &l[1]); err != nil || l[1].Hash != hash {
		t.Error(l[1], err)
	}
	l, err = c.SearchTV(t.Context(), "Open Show S01", true)
	if err != nil || len(l) != 3 || !l[2].Usenet || l[2].Source == "" || l[2].Indexer != "N" {
		t.Fatalf("%+v %v", l, err)
	}
	if b, err := c.NZB(t.Context(), &l[2]); err != nil || string(b) != "<nzb/>" {
		t.Error(string(b), err)
	}
	// Usenet still works while torrents don't.
	s.noTorrents = true
	if l, err := c.SearchTV(t.Context(), "Open Show", true); err != nil || len(l) != 1 {
		t.Error(l, err)
	}
	for _, c := range []adapter.IndexerService{c, start(t, "good", &server{stats: down}), start(t, "bad", &server{})} {
		_, err := c.SearchTV(t.Context(), "Open Show", false)
		if _, ok := err.(*remote.Outage); !ok {
			t.Error("a failure must not look like nothing was found:", err)
		}
	}
}
