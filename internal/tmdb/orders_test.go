package tmdb

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"cachearr/internal/adapter"
)

func TestOrders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/tv/5/episode_groups":
			w.Write([]byte(`{"results":[{"description":"","episode_count":4,"group_count":2,"id":"aa","name":"Disney+","network":{"id":2739},"type":4},{"id":"bb","name":"Absolute","type":2},{"id":"cc","name":"Gone","type":3}],"id":5}`))
		case "/3/tv/episode_group/aa":
			w.Write([]byte(`{"id":"aa","name":"Disney+","type":4,"groups":[
				{"id":"1","name":"Specials","order":0,"episodes":[{"season_number":0,"episode_number":9,"order":0}]},
				{"id":"2","name":"Season 2","order":1,"episodes":[
					{"air_date":"2015-10-14","episode_number":1,"name":"The Lost","order":2,"season_number":2,"show_id":5},
					{"air_date":"2015-06-20","episode_number":6,"name":"The Siege","order":0,"season_number":0,"show_id":5},
					{"air_date":"2015-06-20","episode_number":6,"name":"The Siege","order":1,"season_number":0,"show_id":5}]}]}`))
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"success":false}`))
		}
	}))
	defer srv.Close()
	reg := adapter.NewRegistry()
	Register(reg, srv.URL)
	s, err := reg.List()[0].New(adapter.Values{"api_key": "good"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.(adapter.MetadataSource).Orders(t.Context(), 5)
	if err != nil || len(list) != 1 || list[0].Name != "Disney+" || len(list[0].Episodes) != 3 {
		t.Fatal(list, err)
	}
	for n, want := range [][]int{{0, 6}, {0, 6}, {2, 1}} {
		if e := list[0].Episodes[n]; e.Season != 2 || e.Number != n+1 || !slices.Equal(e.TMDB, want) {
			t.Error(n, e)
		}
	}
	if list, err := s.(adapter.MetadataSource).Orders(t.Context(), 6); err != nil || list != nil {
		t.Error(list, err)
	}
}
