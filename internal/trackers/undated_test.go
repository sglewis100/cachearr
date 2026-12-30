package trackers

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

// What has no date goes in each tracker's own words, and only if the tracker doesn't have it.
func TestUndated(t *testing.T) {
	var posted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method == "POST" {
			b, _ := io.ReadAll(r.Body)
			posted = append(posted, r.URL.Path+" "+string(b))
			w.WriteHeader(201)
			fmt.Fprint(w, `{}`)
			return
		}
		switch {
		case r.URL.Path == "/sync/watched" && q.Get("mediatype") == "movie":
			fmt.Fprint(w, `{"movies":[{"id":1,"tmdb":1}],"pagination":{"next_cursor":null}}`)
		case r.URL.Path == "/sync/watched" && q.Get("cursor") == "":
			fmt.Fprint(w, `{"episodes":[],"pagination":{"next_cursor":"more"}}`)
		case r.URL.Path == "/sync/watched":
			fmt.Fprint(w, `{"episodes":[{"tmdb":77,"season":1,"episode":1,"show":5}],"pagination":{"next_cursor":null}}`)
		case r.URL.Path == "/api/proxy/history" && q.Get("type") == "movie" && q.Get("page") == "1":
			fmt.Fprint(w, `{"total_pages":2,"results":[]}`)
		case r.URL.Path == "/api/proxy/history" && q.Get("type") == "movie":
			fmt.Fprint(w, `{"total_pages":2,"results":[{"media":{"tmdb_id":1}}]}`)
		case r.URL.Path == "/api/proxy/history" && q.Get("show_tmdb_id") == "5":
			fmt.Fprint(w, `{"total_pages":1,"scope":{"show_tmdb_id":5},"results":[{"media":{"tmdb_id":77,"season_number":1,"episode_number":1}}]}`)
		case r.URL.Path == "/api/v1/media/movie/tmdb/1/history/", r.URL.Path == "/api/v1/media/tv/tmdb/5/1/1/history/":
			fmt.Fprint(w, `{"results":[{"end_date":null,"status":3}]}`)
		case r.URL.Path == "/api/v1/media/movie/tmdb/2/history/": // only planned
			fmt.Fprint(w, `{"results":[{"end_date":null,"status":1}]}`)
		default:
			w.WriteHeader(404)
			fmt.Fprint(w, `{}`)
		}
	}))
	defer srv.Close()
	if h := bundle([]adapter.Seen{{TMDB: 1}}, true); h.Movies[0].At != "1970-01-01T00:00:01Z" {
		t.Error("Simkl gets", h.Movies[0].At)
	}
	list := []adapter.Seen{{TMDB: 1}, {Episode: true, TMDB: 5, Season: 1, Number: 1}, {TMDB: 2}, {Episode: true, TMDB: 5, Season: 1, Number: 2}}
	for typ, want := range map[string][]string{
		"mdblist": {`/sync/watched {"movies":[{"ids":{"tmdb":2},"watched_at":"1970-01-01T12:00:00Z"}],"shows":[{"ids":{"tmdb":5},"seasons":[{"number":1,"episodes":[{"number":2,"watched_at":"1970-01-01T12:00:00Z"}]}]}]}`},
		"scrob": {`/api/proxy/history {"media_type":"movie","source":"cachearr","tmdb_id":2,"watched_at":null}`,
			`/api/proxy/history {"episode_number":2,"media_type":"episode","season_number":1,"series_tmdb_id":5,"source":"cachearr","watched_at":null}`},
		"yamtrack": {`/api/v1/media/movie/ {"source":"tmdb","media_id":"2","status":3,"end_date":null}`,
			`/api/v1/media/episode/ {"source":"tmdb","media_id":"5","season_number":1,"episode_number":2,"end_date":null}`},
	} {
		posted = nil
		d, _ := NewRegistry(map[string]string{"mdblist": srv.URL}).Get(typ)
		s, _ := d.New(adapter.Values{"url": srv.URL, "api_key": "k", "token": "k"})
		r, err := s.(adapter.TrackerService).Send(t.Context(), list)
		if err != nil || len(r) != 4 || slices.ContainsFunc(r, func(e error) bool { return e != nil }) {
			t.Error(typ, r, err)
		}
		if !slices.Equal(posted, want) {
			t.Errorf("%s got\n%s", typ, strings.Join(posted, "\n"))
		}
	}
}
