package library

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"cachearr/internal/adapter"
	"cachearr/internal/fake"
	"cachearr/internal/integrations"
)

// Several indexers are all asked. One that's down doesn't stop the rest, and a torrent both have is listed once.
func TestSeveralIndexers(t *testing.T) {
	h := newHome(t, fake.Release{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264-ONE", Hash: hash("a"), Size: 2e9, Cached: true}, fake.Release{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-TWO", Hash: hash("b"), Size: 3e9, Cached: true})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/stats.get", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"data":{"torrents":2}}`))
	})
	mux.HandleFunc("GET /api/search.torrents", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"success":true,"data":[{"hash":"` + hash("a") + `","name":"Big.Buck.Bunny.2008.1080p.WEB-DL.H264-ONE","size":2000000000},{"hash":"` + hash("d") + `","name":"Big.Buck.Bunny.2008.720p.WEB-DL.H264-RATS","size":1000000000}]}`))
	})
	s := httptest.NewServer(mux)
	defer s.Close()
	if _, err := h.conn.Save(t.Context(), "sam", "", integrations.Input{Type: "ratssearch", Values: adapter.Values{"url": s.URL}}); err != nil {
		t.Fatal(err)
	}
	m := h.add(bunny)
	d := h.look(m.ID, "", false)
	if d.Copy == nil || d.Copy.Hash != hash("b") || len(d.Results) != 3 {
		t.Fatalf("%s %+v", d.Note, d.Results)
	}
	h.w.Down["prowlarr"] = true
	if d = h.look(m.ID, "", true); len(d.Results) != 2 {
		t.Errorf("%s %+v", d.Note, d.Results)
	}
}
