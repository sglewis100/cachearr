package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAway(t *testing.T) {
	var site *httptest.Server
	site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "" || r.Header.Get("Referer") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("told the indexer too much: %v", r.Header)
		}
		switch r.URL.Path {
		case "/file":
			if r.URL.Query().Get("apikey") != "indexers" {
				t.Error("the indexer's own key is part of its link")
			}
			w.Write([]byte("<nzb/>"))
		case "/moved":
			http.Redirect(w, r, "/file?apikey=indexers", 302)
		case "/round":
			http.Redirect(w, r, "/round", 302)
		case "/home": // a site outside that points into the person's network
			http.Redirect(w, r, strings.Replace(site.URL, "127.0.0.1", "localhost", 1)+"/file", 302)
		case "/magnet":
			w.Header().Set("Location", "magnet:?xt=urn:btih:x")
			w.WriteHeader(302)
		default:
			w.WriteHeader(404)
		}
	}))
	defer site.Close()
	own := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "mine" {
			t.Error("no key for the service itself")
		}
		w.Header().Set("Location", site.URL+r.URL.RequestURI())
		w.WriteHeader(301)
	}))
	defer own.Close()
	c := New("Prowlarr", own.URL, true, Header("X-Api-Key", "mine"))
	get := func(path string, limit int64) (int, string, error) {
		res, b, err := c.Raw(t.Context(), "GET", path, nil, 1000)
		res, b, err = c.Away(t.Context(), res, b, err, limit)
		if err != nil {
			if strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "apikey") {
				t.Error("the error carries an address:", err)
			}
			return 0, "", err
		}
		return res.StatusCode, string(b), nil
	}
	for _, p := range []string{"/file?apikey=indexers", "/moved"} {
		if s, b, err := get(p, 1000); s != 200 || b != "<nzb/>" || err != nil {
			t.Error(p, s, b, err)
		}
	}
	if s, _, err := get("/magnet", 1000); s != 302 || err != nil {
		t.Error("a magnet link is for the caller:", s, err)
	}
	if s, _, err := get("/gone", 1000); s != 404 || err != nil {
		t.Error(s, err)
	}
	for _, p := range []string{"/round", "/home"} {
		if _, _, err := get(p, 1000); err == nil {
			t.Error("followed", p)
		}
	}
	if _, _, err := get("/file?apikey=indexers", 2); err == nil {
		t.Error("too large")
	}
}
