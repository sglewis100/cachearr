package omdb

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"cachearr/internal/adapter"
)

func TestScores(t *testing.T) {
	limit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("apikey") != "good":
			w.WriteHeader(401)
			w.Write([]byte(`{"Response":"False","Error":"Invalid API key!"}`))
		case limit:
			w.WriteHeader(401)
			w.Write([]byte(`{"Response":"False","Error":"Request limit reached!"}`))
		case q.Get("i") == "tt2":
			w.Write([]byte(`{"Response":"True","imdbRating":"N/A","imdbVotes":"N/A","Ratings":[]}`))
		case q.Get("i") == "tt3":
			w.Write([]byte(`{"Response":"False","Error":"Error getting data."}`))
		default:
			w.Write([]byte(`{"Response":"True","imdbRating":"9.3","imdbVotes":"3,012,345","Ratings":[{"Source":"Internet Movie Database","Value":"9.3/10"},{"Source":"Rotten Tomatoes","Value":"0%"},{"Source":"Metacritic","Value":"82/100"}]}`))
		}
	}))
	defer srv.Close()
	reg := adapter.NewRegistry()
	Register(reg, srv.URL)
	open := func(key string) *client {
		s, err := reg.List()[0].New(adapter.Values{"api_key": key})
		if err != nil {
			t.Fatal(err)
		}
		return s.(*client)
	}
	c := open("good")
	if h := c.Check(t.Context()); h.State != adapter.OK {
		t.Error(h)
	}
	if h := open("bad").Check(t.Context()); h.State != adapter.Failed {
		t.Error(h)
	}
	if s, err := c.Scores(t.Context(), "tt1"); err != nil || s.IMDB != 9.3 || s.Votes != 3012345 || s.Critics == nil || *s.Critics != 0 {
		t.Errorf("%+v %v", s, err)
	}
	if s, err := c.Scores(t.Context(), "tt2"); err != nil || s == nil || s.IMDB != 0 || s.Critics != nil {
		t.Errorf("%+v %v", s, err)
	}
	if s, err := c.Scores(t.Context(), "tt3"); err != nil || s != nil {
		t.Errorf("%+v %v", s, err)
	}
	limit = true
	if h := c.Check(t.Context()); h.State != adapter.Warning {
		t.Error(h)
	}
	if _, err := c.Scores(t.Context(), "tt1"); err == nil {
		t.Error("the limit isn't an answer")
	}
}
