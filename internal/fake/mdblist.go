package fake

import (
	"net/http"
)

// mdblist answers like MDBList, below /mdblist, with the key "good". Its lists have the made-up movies.
func (w *World) mdblist(on func(string, string, func(*http.Request) bool, func(http.ResponseWriter, *http.Request)), send func(http.ResponseWriter, int, any)) {
	type obj = map[string]any
	key := func(r *http.Request) bool { return r.URL.Query().Get("apikey") == "good" }
	list := func(pattern string, f func(r *http.Request) any) {
		on("mdblist", "GET /mdblist"+pattern, key, func(rw http.ResponseWriter, r *http.Request) {
			w.AskedLists = append(w.AskedLists, r.URL.Path+"?"+r.URL.Query().Get("rank")+r.URL.Query().Get("provider"))
			send(rw, 200, f(r))
		})
	}
	movie := func(rank, id int, title string, year int) obj {
		return obj{"id": id, "rank": rank, "title": title, "mediatype": "movie", "release_year": year, "ids": obj{"tmdb": id, "mdblist": "m1"}, "poster": "https://image.tmdb.org/t/p/w500/list.jpg", "genres": []string{"science-fiction"}}
	}
	show := obj{"id": openShow, "rank": 1, "title": "Open Show", "mediatype": "show", "release_year": 2020, "poster": "https://elsewhere.example/p.jpg"}
	list("/user", func(*http.Request) any { return obj{"username": "alex"} })
	list("/lists/official/{slug}/items", func(r *http.Request) any {
		if r.URL.Query().Get("mediatype") == "show" {
			return obj{"movies": []any{}, "shows": []any{show}}
		}
		return obj{"movies": []any{movie(1, 45745, "Sintel", 2010), movie(2, 10378, "Big Buck Bunny", 2008), movie(3, 999001, "Tomorrow's Film", 2099)}, "shows": []any{}}
	})
	list("/justwatch/streaming-charts/{kind}", func(*http.Request) any {
		return obj{"results": []any{obj{"rank": 1, "title": "Sintel", "year": 2010, "ids": obj{"tmdb": 45745}}, obj{"rank": 2, "title": "Not matched", "ids": obj{"tmdb": nil}}}}
	})
	list("/tmdb/{kind}/{id}", func(r *http.Request) any {
		if r.PathValue("id") != "10378" {
			return obj{"id": 1, "franchises": []any{}}
		}
		return obj{"id": 1, "franchises": []any{obj{"list_id": 5, "kind": "collection", "name": "Open Movies"}, obj{"list_id": 6, "kind": "universe", "name": "Blender Universe", "poster": "/blender.jpg"}}}
	})
	list("/lists/{id}/items", func(r *http.Request) any {
		return obj{"movies": []any{movie(1, 10378, "Big Buck Bunny", 2008)}, "shows": []any{show}}
	})
	list("/lists/user", func(*http.Request) any { return []any{obj{"id": 21, "name": "Rainy days", "items": 2}} })
	list("/lists/liked", func(*http.Request) any {
		return obj{"lists": []any{obj{"id": 22, "name": "Best of space", "user_name": "kim", "items": 1}}}
	})
}
