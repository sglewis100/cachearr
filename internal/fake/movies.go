package fake

import (
	"bytes"
	"cmp"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Release is one made-up search result.
type Release struct {
	Title    string
	Hash     string
	Size     int64
	Files    []string // what the mount will hold; empty means one .mkv
	Cached   bool
	AD       bool   // cached on AllDebrid, the same
	RD       bool   // cached on Real-Debrid, which only tells when asked to add it
	RDError  string // what Decypharr says instead when adding it there
	HideHash bool   // the indexer gives only a download link
	AddError string // what Decypharr says when asked to add it
	Lost     bool   // listed when first added, then forgotten, as Decypharr does while starting
	Never    bool   // added, but never appears in the mount
	Bare     bool   // its folder appears, but stays empty
	Broken   bool   // appears, but isn't a video
	Usenet   bool   // offered by a Usenet indexer, and cached on TorBox if Cached says so
	Posted   string // when, as RFC 3339
	Why      string // why Decypharr can't get it ready, if not Own
	Own      bool   // complete at the person's own Usenet provider
}

// World imitates TMDB, Prowlarr, Decypharr and Silo, and keeps a folder as the mount.
type World struct {
	Mount    string
	Dav      string   // a mount of TorBox's own WebDAV
	Hide     bool     // TorBox's WebDAV doesn't show new items yet
	NZBs     int      // files downloaded
	NZBLimit bool     // the indexer says its limit is reached
	Held     []string // Usenet releases in the account
	Posts    []string // given to Decypharr for the own provider, in order
	Busy     bool     // Decypharr is still checking them
	NoOwn    bool     // Decypharr has no provider

	mu          sync.Mutex
	Releases    []Release
	Added       []string          // titles, in order
	URL         string            // where it runs, if a test says so
	Tried       []string          // titles added to Real-Debrid, cached or not
	TriedAD     []string          // and to AllDebrid
	On          map[string]string // where Decypharr added each title
	listed      map[string]bool   // lost releases that were shown once
	Scanned     []string
	Watching    []map[string]any // what Silo says is being played
	Gone        map[string]bool  // hashes TorBox dropped from the account
	Down        map[string]bool  // tmdb, prowlarr, torbox, decypharr, silo
	LibraryRoot string
	ShowRoot    string
	SiloOrder   string            // tmdb or tvdb
	Viewed      map[string]Viewed // by profile and number, like 1|2x3
	People      []string          // other accounts on Silo
	Start       time.Time         // season 2 of Open Show airs around this moment
	Asked       []string          // TV searches, in order
	AskedMovies []string          // movie searches, in order
	Aliases     []string          // other names of Open Show, and of every movie
	Twins       []map[string]any  // more shows, as TMDB describes them
	TVDB        map[int][]string  // titles by season as TheTVDB has them
	AskedTVDB   int
	AskedLists  []string         // what MDBList was asked for
	Long        map[int]int      // minutes of season 1's episodes that don't run 30
	Schedule    []map[string]any // sports events as Sportarr lists them, with "league"
	AskedSports []string         // what Sportarr was asked for
}

// Set changes the world while it's in use.
func (w *World) Set(f func(*World)) { w.mu.Lock(); defer w.mu.Unlock(); f(w) }

// Pixel is the smallest useful PNG.
var Pixel, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

// Open Show is made up: a finished first season, and a second one that's still running.
func (w *World) episodes(season int) (out []map[string]any) {
	if w.Start.IsZero() {
		w.Start = time.Now()
	}
	add := func(n int, title string, at time.Time) {
		runtime := 30
		if m := w.Long[n]; m > 0 && season == 1 {
			runtime = m
		}
		out = append(out, map[string]any{"season_number": season, "episode_number": n, "name": title, "overview": "Something happens.", "air_date": at.Format("2006-01-02"), "runtime": runtime, "at": at})
	}
	switch season {
	case 0:
		add(1, "Making Of", time.Date(2020, 1, 1, 20, 0, 0, 0, time.UTC))
	case 1:
		for n, t := range []string{"Pilot", "Second / Part: Two", "Third", "Finale"} {
			add(n+1, t, time.Date(2020, 1, 6+7*n, 20, 0, 0, 0, time.UTC))
		}
	case 2:
		add(1, "Return", w.Start.Add(-10*24*time.Hour))
		add(2, "TBA", w.Start.Add(2*time.Hour))
		add(3, "Later", w.Start.Add(7*24*time.Hour))
	}
	return out
}

const openShow = 777

var logos = map[string]any{"logos": []any{map[string]any{"file_path": "/other.png", "iso_639_1": nil, "vote_average": 9}, map[string]any{"file_path": "/drawing.svg", "iso_639_1": "en", "vote_average": 9}, map[string]any{"file_path": "/logo.png", "iso_639_1": "en", "vote_average": 5}}}

// logo is a made-up title logo: white bars on nothing.
func logo() []byte {
	m := image.NewNRGBA(image.Rect(0, 0, 500, 120))
	for x := range 500 {
		for y := range 120 {
			if x/40%2 == 0 {
				m.Set(x, y, color.White)
			}
		}
	}
	var b bytes.Buffer
	png.Encode(&b, m)
	return b.Bytes()
}

func (w *World) aliases() (out []map[string]any) {
	for _, a := range w.Aliases {
		out = append(out, map[string]any{"iso_3166_1": "US", "title": a})
	}
	return
}

func (w *World) show() map[string]any {
	return map[string]any{"id": openShow, "name": "Open Show", "original_name": "Open Show", "original_language": "en", "origin_country": []string{"US"}, "overview": "A made-up show.", "first_air_date": "2020-01-06",
		"poster_path": "/poster.jpg", "backdrop_path": "/back.jpg", "images": logos, "genres": []any{map[string]any{"name": "Comedy"}}, "status": "Returning Series", "type": "Scripted", "vote_average": 8.1, "vote_count": 99,
		"networks": []any{map[string]any{"name": "Open TV"}}, "created_by": []any{map[string]any{"name": "Cre Ator"}},
		"seasons":            []any{map[string]any{"season_number": 0}, map[string]any{"season_number": 1}, map[string]any{"season_number": 2}},
		"external_ids":       map[string]any{"imdb_id": "tt0000777", "tvdb_id": 7777},
		"alternative_titles": map[string]any{"results": w.aliases()},
		"content_ratings":    map[string]any{"results": []any{map[string]any{"iso_3166_1": "US", "rating": "TV-PG"}}},
		"aggregate_credits":  map[string]any{"cast": []any{map[string]any{"name": "Pat Example", "profile_path": "/face.jpg", "roles": []any{map[string]any{"character": "The Lead"}}}}}}
}

type film struct {
	id, runtime             int
	imdb, title, date, home string
}

var films = []film{
	{10378, 10, "tt1254207", "Big Buck Bunny", "2008-04-10", "2008-05-30"},
	{45745, 15, "tt1727587", "Sintel", "2010-09-27", "2010-09-30"},
	{999001, 100, "", "Tomorrow's Film", "2099-01-01", ""},
	{999002, 100, "", "Undated Film", "", ""},
}

func (f film) json() map[string]any {
	m := map[string]any{"id": f.id, "imdb_id": f.imdb, "title": f.title, "original_title": f.title, "original_language": "en", "overview": "A made-up summary & more.", "release_date": f.date,
		"runtime": f.runtime, "poster_path": "/poster.jpg", "backdrop_path": "/back.jpg", "images": logos, "genres": []any{map[string]any{"name": "Animation"}},
		"tagline": "A made-up tagline.", "vote_average": 6.5, "vote_count": 1234, "status": "Released", "budget": 150000,
		"credits": map[string]any{"cast": []any{map[string]any{"name": "Pat Example", "character": "The Lead", "profile_path": "/face.jpg"}, map[string]any{"name": "Kim Sample", "character": "The Friend"}},
			"crew": []any{map[string]any{"name": "Dee Rector", "job": "Director"}, map[string]any{"name": "Wri Ter", "job": "Writer"}, map[string]any{"name": "Pro Ducer", "job": "Producer"}}},
		"keywords": map[string]any{"keywords": []any{map[string]any{"name": "open movie"}}}}
	if f.id < 999000 {
		m["belongs_to_collection"] = map[string]any{"id": 77, "name": "Open Movies"}
	}
	if f.home != "" {
		m["release_dates"] = map[string]any{"results": []any{map[string]any{"iso_3166_1": "US", "release_dates": []any{map[string]any{"certification": "PG", "type": 4, "release_date": f.home + "T00:00:00.000Z"}}}}}
	}
	return m
}

func (w *World) Handler() http.Handler {
	type obj = map[string]any
	m := http.NewServeMux()
	m.Handle("/", Handler())
	send := func(rw http.ResponseWriter, code int, v any) {
		rw.Header().Set("Content-Type", "application/json")
		rw.WriteHeader(code)
		json.NewEncoder(rw).Encode(v)
	}
	on := func(service, pattern string, ok func(*http.Request) bool, f func(http.ResponseWriter, *http.Request)) {
		m.HandleFunc(pattern, func(rw http.ResponseWriter, r *http.Request) {
			w.mu.Lock()
			defer w.mu.Unlock()
			switch {
			case w.Down[service]:
				rw.WriteHeader(503)
			case ok != nil && !ok(r):
				send(rw, 401, obj{"success": false, "status_message": "Invalid API key"})
			default:
				f(rw, r)
			}
		})
	}
	w.sports(on, send)
	bearer := func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer good" }

	key := func(r *http.Request) bool { return r.URL.Query().Get("api_key") == "good" }
	on("tmdb", "GET /3/authentication", key, func(rw http.ResponseWriter, r *http.Request) { send(rw, 200, obj{"success": true}) })
	on("tmdb", "GET /3/search/movie", key, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		for _, f := range films {
			if strings.Contains(strings.ToLower(f.title), strings.ToLower(r.URL.Query().Get("query"))) && strings.HasPrefix(f.date, r.URL.Query().Get("year")) {
				out = append(out, f.json())
			}
		}
		send(rw, 200, obj{"results": out})
	})
	on("tmdb", "GET /3/movie/{id}", key, func(rw http.ResponseWriter, r *http.Request) {
		for _, f := range films {
			if strconv.Itoa(f.id) == r.PathValue("id") {
				o := f.json()
				if len(w.Aliases) > 0 {
					o["alternative_titles"] = obj{"titles": w.aliases()}
				}
				send(rw, 200, o)
				return
			}
		}
		send(rw, 404, obj{"success": false})
	})
	some := func(field string, ids ...int) func(http.ResponseWriter, *http.Request) {
		return func(rw http.ResponseWriter, r *http.Request) {
			out := []any{}
			for _, f := range films {
				if slices.Contains(ids, f.id) {
					out = append(out, f.json())
				}
			}
			send(rw, 200, obj{field: out})
		}
	}
	on("tmdb", "GET /3/collection/{id}", key, func(rw http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != "77" {
			send(rw, 404, obj{"success": false})
			return
		}
		parts := []any{}
		for _, f := range films[:3] {
			parts = append(parts, f.json())
		}
		send(rw, 200, obj{"id": 77, "name": "Open Movies Collection", "poster_path": "/open.jpg", "parts": parts})
	})
	on("tmdb", "GET /3/search/collection", key, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		if strings.Contains("open movies", strings.ToLower(r.URL.Query().Get("query"))) {
			out = append(out, obj{"id": 77, "name": "Open Movies Collection", "poster_path": "/open.jpg"})
		}
		send(rw, 200, obj{"results": out})
	})
	w.mdblist(on, send)
	on("tmdb", "GET /3/movie/{id}/recommendations", key, some("results", 45745, 999001))
	on("tmdb", "GET /3/search/tv", key, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		if strings.Contains("open show", strings.ToLower(r.URL.Query().Get("query"))) {
			out = append(out, w.show())
			for _, x := range w.Twins {
				out = append(out, x)
			}
		}
		send(rw, 200, obj{"results": out})
	})
	on("tmdb", "GET /3/tv/{id}", key, func(rw http.ResponseWriter, r *http.Request) {
		for _, x := range w.Twins {
			if r.PathValue("id") == fmt.Sprint(x["id"]) {
				send(rw, 200, x)
				return
			}
		}
		if r.PathValue("id") != strconv.Itoa(openShow) {
			send(rw, 404, obj{"success": false})
			return
		}
		x := w.show()
		for _, p := range strings.Split(r.URL.Query().Get("append_to_response"), ",") {
			if n, err := strconv.Atoi(strings.TrimPrefix(p, "season/")); err == nil {
				x[p] = obj{"episodes": w.episodes(n)}
			}
		}
		send(rw, 200, x)
	})
	on("tmdb", "GET /3/tv/{id}/season/{season}/episode/{number}", key, func(rw http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != strconv.Itoa(openShow) {
			send(rw, 404, obj{"success": false})
			return
		}
		send(rw, 200, obj{"vote_average": 7.5, "vote_count": 12, "external_ids": obj{"imdb_id": "tt0000777"},
			"crew":        []any{obj{"name": "Dee Rector", "job": "Director"}, obj{"name": "Wry Ter", "job": "Teleplay"}, obj{"name": "Wry Ter", "job": "Story"}, obj{"name": "Cam Era", "job": "Editor"}},
			"guest_stars": []any{obj{"name": "Guest Star", "character": "The Visitor", "profile_path": nil}}})
	})
	on("tmdb", "GET /3/find/{id}", key, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		if r.PathValue("id") == "7777" && r.URL.Query().Get("external_source") == "tvdb_id" {
			out = append(out, obj{"id": openShow})
		}
		send(rw, 200, obj{"tv_results": out, "movie_results": []any{}})
	})
	on("tmdb", "GET /3/tv/{id}/recommendations", key, func(rw http.ResponseWriter, r *http.Request) { send(rw, 200, obj{"results": []any{}}) })
	on("tmdb", "GET /3/tv/{id}/episode_groups", key, func(rw http.ResponseWriter, r *http.Request) { send(rw, 200, obj{"results": []any{}}) })
	on("tvmaze", "GET /lookup/shows", nil, func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("thetvdb") != "7777" {
			rw.WriteHeader(404)
			return
		}
		http.Redirect(rw, r, "/shows/5", http.StatusMovedPermanently)
	})
	on("tvmaze", "GET /shows/5/episodes", nil, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		for _, e := range w.episodes(2) {
			out = append(out, obj{"season": 2, "number": e["episode_number"], "name": e["name"], "airdate": e["air_date"], "airstamp": e["at"].(time.Time).Format(time.RFC3339), "runtime": 30})
		}
		send(rw, 200, out)
	})
	tvdbKey := func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer tvdb-token" }
	on("tvdb", "POST /login", nil, func(rw http.ResponseWriter, r *http.Request) {
		var in struct{ APIKey, PIN string }
		if json.NewDecoder(r.Body).Decode(&in); in.APIKey != "good" {
			send(rw, 401, obj{"status": "failure", "message": "InvalidAPIKey", "data": nil})
			return
		}
		send(rw, 200, obj{"status": "success", "data": obj{"token": "tvdb-token"}})
	})
	on("tvdb", "GET /series/{id}/episodes/{order}/eng", tvdbKey, func(rw http.ResponseWriter, r *http.Request) {
		w.AskedTVDB++
		out := []any{}
		if r.PathValue("order") == "official" && r.PathValue("id") == "7777" {
			for season, list := range w.TVDB {
				for n, t := range list {
					out = append(out, obj{"seasonNumber": season, "number": n + 1, "name": t})
				}
			}
		}
		send(rw, 200, obj{"status": "success", "data": obj{"episodes": out}, "links": obj{"next": nil}})
	})
	on("tmdb", "GET /t/p/{size}/{file}", nil, func(rw http.ResponseWriter, r *http.Request) {
		if r.PathValue("file") == "logo.png" {
			rw.Write(logo())
			return
		}
		rw.Write(Pixel)
	})

	pk := func(r *http.Request) bool { return r.Header.Get("X-Api-Key") == "good" }
	on("prowlarr", "GET /api/v1/system/status", pk, func(rw http.ResponseWriter, r *http.Request) {
		send(rw, 200, obj{"appName": "Prowlarr", "version": "2.0.0"})
	})
	on("prowlarr", "GET /api/v1/indexer", pk, func(rw http.ResponseWriter, r *http.Request) {
		send(rw, 200, []any{obj{"id": 1, "enable": true, "protocol": "torrent"}, obj{"id": 2, "enable": true, "protocol": "usenet"}})
	})
	on("prowlarr", "GET /api/v1/indexerstatus", pk, func(rw http.ResponseWriter, r *http.Request) { send(rw, 200, []any{}) })
	on("prowlarr", "GET /api/v1/search", pk, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		tv := r.URL.Query().Get("categories") == "5000"
		words := strings.Fields(strings.ToLower(r.URL.Query().Get("query")))
		if tv {
			w.Asked = append(w.Asked, r.URL.Query().Get("query"))
		} else {
			w.AskedMovies = append(w.AskedMovies, r.URL.Query().Get("query"))
		}
		for n, x := range w.Releases {
			// Like real indexers, a TV search needs every word to be in the name.
			has := strings.Fields(strings.ToLower(strings.NewReplacer(".", " ", "-", " ").Replace(x.Title)))
			if tv && slices.ContainsFunc(words, func(s string) bool { return !slices.Contains(has, s) }) {
				continue
			}
			e := obj{"title": x.Title, "size": x.Size, "indexer": "Fake indexer", "protocol": "torrent", "guid": fmt.Sprint("http://indexer/", x.Title), "seeders": 100 - n, "publishDate": x.Posted, "downloadUrl": fmt.Sprintf("http://%s/1/download?apikey=good&link=%d", r.Host, n)}
			if x.Usenet {
				e["protocol"] = "usenet"
				delete(e, "seeders")
			} else if !x.HideHash {
				e["infoHash"] = strings.ToUpper(x.Hash)
			}
			out = append(out, e)
		}
		send(rw, 200, out)
	})
	on("prowlarr", "GET /1/download", nil, func(rw http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("link"))
		if w.Releases[n].Usenet { // Prowlarr always sends these on to the indexer
			rw.Header().Set("Location", fmt.Sprintf("http://%s/indexer/getnzb?id=%d", r.Host, n))
			rw.WriteHeader(301)
			return
		}
		rw.Header().Set("Location", "magnet:?xt=urn:btih:"+w.Releases[n].Hash)
		rw.WriteHeader(302)
	})
	on("indexer", "GET /indexer/getnzb", nil, func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "" || r.Header.Get("Referer") != "" {
			panic("Prowlarr's key was carried to the indexer")
		}
		n, _ := strconv.Atoi(r.URL.Query().Get("id"))
		w.NZBs++
		if w.NZBLimit {
			fmt.Fprint(rw, `<?xml version="1.0" encoding="UTF-8"?><error code="501" description="Request limit reached"/>`)
			return
		}
		fmt.Fprintf(rw, `<?xml version="1.0" encoding="iso-8859-1"?><nzb><file subject="x"><segments><segment number="1">%s@post</segment></segments></file></nzb>`, w.Releases[n].Hash)
	})

	on("torbox", "GET /v1/api/torrents/checkcached", nil, func(rw http.ResponseWriter, r *http.Request) {
		data := obj{}
		for _, x := range w.Releases {
			if x.Cached && !x.Usenet && strings.Contains(r.URL.Query().Get("hash"), x.Hash) {
				list := []any{}
				for _, f := range x.files() {
					list = append(list, obj{"name": x.Title + "/" + f, "size": x.Size})
				}
				data[x.Hash] = obj{"name": x.Title, "size": x.Size, "files": list}
			}
		}
		send(rw, 200, obj{"success": true, "data": data})
	})

	on("torbox", "GET /v1/api/torrents/mylist", nil, func(rw http.ResponseWriter, r *http.Request) {
		list := []any{}
		for _, x := range w.Releases {
			if slices.Contains(w.Added, x.Title) && !w.Gone[x.Hash] {
				list = append(list, obj{"hash": x.Hash, "name": x.Title})
			}
		}
		send(rw, 200, obj{"success": true, "data": list})
	})

	key1 := func(x Release) string { s := md5.Sum([]byte(x.Hash + "@post")); return hex.EncodeToString(s[:]) }
	on("torbox", "POST /v1/api/usenet/checkcached", bearer, func(rw http.ResponseWriter, r *http.Request) {
		var b struct {
			Hashes []string `json:"hashes"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		for _, x := range w.Releases {
			if x.Usenet && x.Cached && slices.Contains(b.Hashes, key1(x)) {
				list := []any{}
				for _, f := range x.files() {
					list = append(list, obj{"name": x.Title + "/" + f, "size": x.Size})
				}
				send(rw, 200, obj{"success": true, "data": []any{obj{"name": x.Title, "size": x.Size, "hash": "torboxs-own", "files": list}}})
				return
			}
		}
		send(rw, 200, obj{"success": true, "data": obj{}})
	})
	on("torbox", "POST /v1/api/usenet/createusenetdownload", bearer, func(rw http.ResponseWriter, r *http.Request) {
		if r.FormValue("add_only_if_cached") != "true" {
			panic("asked TorBox to download something")
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			panic(err)
		}
		body, _ := io.ReadAll(f)
		for _, x := range w.Releases {
			if !x.Usenet || !strings.Contains(string(body), x.Hash) {
				continue
			}
			if !x.Cached {
				send(rw, 400, obj{"success": false, "error": "DOWNLOAD_NOT_CACHED"})
				return
			}
			w.Held = append(w.Held, x.Title)
			if !w.Hide {
				w.fill(w.Dav, x)
			}
			send(rw, 200, obj{"success": true, "data": obj{"hash": "own-" + x.Hash, "usenetdownload_id": 1}})
			return
		}
	})
	on("torbox", "POST /v1/api/torrents/createtorrent", bearer, func(rw http.ResponseWriter, r *http.Request) {
		if r.FormValue("add_only_if_cached") != "true" {
			panic("asked TorBox to download something")
		}
		for _, x := range w.Releases {
			if x.Usenet || !strings.Contains(r.FormValue("magnet"), x.Hash) {
				continue
			}
			if !x.Cached {
				send(rw, 400, obj{"success": false, "error": "DOWNLOAD_NOT_CACHED"})
				return
			}
			if !slices.Contains(w.Added, x.Title) { // asking again adds no second copy
				w.Added = append(w.Added, x.Title)
			}
			if !w.Hide {
				w.fill(w.Dav, x)
			}
			send(rw, 200, obj{"success": true, "data": obj{"hash": x.Hash, "torrent_id": 1}})
			return
		}
	})
	on("torbox", "GET /v1/api/usenet/mylist", bearer, func(rw http.ResponseWriter, r *http.Request) {
		list := []any{}
		for _, x := range w.Releases {
			if slices.Contains(w.Held, x.Title) && !w.Gone[x.Hash] {
				list = append(list, obj{"hash": "own-" + x.Hash, "name": x.Title, "files": []any{obj{"name": x.Title + "/" + x.files()[0]}}})
			}
		}
		send(rw, 200, obj{"success": true, "data": list})
	})

	on("decypharr", "GET /debug/stats", bearer, func(rw http.ResponseWriter, r *http.Request) {
		out := obj{"uptime": 1}
		if !w.NoOwn {
			out["usenet"] = obj{"providers": 1}
		}
		send(rw, 200, out)
	})
	on("decypharr", "GET /api/browse/nzbs", bearer, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		for _, x := range w.Releases {
			if slices.Contains(w.Posts, x.Title) && x.Own && !w.Busy {
				w.fill(filepath.Join(w.Mount, "nzbs"), x)
				out = append(out, obj{"name": x.Title, "info_hash": "ID-" + x.Hash, "is_dir": true, "active_debrid": "usenet"})
			}
		}
		send(rw, 200, obj{"entries": out, "total": len(out), "total_pages": 1})
	})
	on("decypharr", "POST /sabnzbd/api", nil, func(rw http.ResponseWriter, r *http.Request) {
		if r.FormValue("cat") == "" || r.URL.RawQuery != "" {
			panic("wrong request to Decypharr's SABnzbd")
		}
		switch r.FormValue("mode") + r.FormValue("name") {
		case "addfile":
			f, _, err := r.FormFile("name")
			if err != nil || r.FormValue("action") != "none" {
				panic("wrong file for Decypharr")
			}
			body, _ := io.ReadAll(f)
			for _, x := range w.Releases {
				if x.Usenet && strings.Contains(string(body), x.Hash) {
					w.Posts = append(w.Posts, x.Title)
					send(rw, 200, obj{"status": true, "nzo_ids": []string{"ID-" + x.Hash}})
					return
				}
			}
		case "history":
			out := []any{}
			for _, x := range w.Releases {
				if slices.Contains(w.Posts, x.Title) && !x.Own && !w.Busy && r.FormValue("nzo_ids") == "id-"+x.Hash {
					out = append(out, obj{"nzo_id": "ID-" + x.Hash, "status": "Failed", "fail_message": cmp.Or(x.Why, "missing")})
				}
			}
			send(rw, 200, obj{"history": obj{"slots": out}})
		case "historydelete":
			send(rw, 200, obj{"status": true})
		}
	})
	on("decypharr", "GET /api/browse/__all__", bearer, func(rw http.ResponseWriter, r *http.Request) {
		out := []any{}
		for _, x := range w.Releases {
			_, err := os.Stat(filepath.Join(w.Mount, "__all__", x.Title))
			if err != nil && x.Lost && slices.Contains(w.Added, x.Title) && !w.listed[x.Title] {
				if w.listed == nil {
					w.listed = map[string]bool{}
				}
				w.listed[x.Title], err = true, nil
			}
			if err == nil && strings.Contains(strings.ToLower(x.Title), strings.ToLower(r.URL.Query().Get("search"))) {
				out = append(out, obj{"name": x.Title, "info_hash": x.Hash, "is_dir": true, "active_debrid": w.On[x.Title]})
			}
		}
		send(rw, 200, obj{"entries": out, "total": len(out), "total_pages": 1})
	})
	on("decypharr", "POST /api/add", bearer, func(rw http.ResponseWriter, r *http.Request) {
		for _, x := range w.Releases {
			if !strings.Contains(r.FormValue("urls"), x.Hash) {
				continue
			}
			if r.FormValue("action") != "none" || r.FormValue("debrid") != "torbox" && r.FormValue("debrid") != "rd" && r.FormValue("debrid") != "ad" || r.FormValue("arr") == "" || r.FormValue("downloadUncached") != "" {
				panic("wrong request to Decypharr")
			}
			if r.FormValue("debrid") == "rd" {
				w.Tried = append(w.Tried, x.Title)
				if x.RDError == "" && !x.RD {
					x.RDError = "failed to process torrent: torrent " + x.Title + ": torrent not cached"
				}
				if x.RDError != "" {
					send(rw, 200, []any{obj{"error": x.RDError}})
					return
				}
			}
			if r.FormValue("debrid") == "ad" {
				w.TriedAD = append(w.TriedAD, x.Title)
				if !x.AD {
					send(rw, 200, []any{obj{"error": "failed to process torrent: torrent " + x.Title + ": torrent not cached"}})
					return
				}
			}
			lost := x.Lost && !slices.Contains(w.Added, x.Title)
			w.Added = append(w.Added, x.Title)
			if w.On == nil {
				w.On = map[string]string{}
			}
			if w.On[x.Title] == "" && x.AddError == "" {
				w.On[x.Title] = r.FormValue("debrid")
			}
			if x.AddError == "" && !x.Never && !lost {
				w.Fill(x)
			}
			send(rw, 200, []any{obj{"error": x.AddError}})
			return
		}
	})

	on("silo", "GET /api/v2/libraries", bearer, func(rw http.ResponseWriter, r *http.Request) {
		send(rw, 200, obj{"items": []any{obj{"id": "7", "name": "Movies", "enabled": true, "paths": []string{w.LibraryRoot}}, obj{"id": "8", "name": "Shows", "enabled": true, "paths": []string{w.ShowRoot}, "intro_detection_enabled": true, "episode_order_provider": w.SiloOrder}}})
	})
	w.siloViewed(on, bearer)
	on("silo", "GET /api/v2/admin/sessions", bearer, func(rw http.ResponseWriter, r *http.Request) {
		list := w.Watching
		if list == nil {
			list = []map[string]any{}
		}
		send(rw, 200, obj{"items": list, "page": obj{"has_more": false}})
	})
	on("silo", "GET /api/v2/admin/users/{user}/profiles/{profile}/catalog/items/{id}", bearer, func(rw http.ResponseWriter, r *http.Request) {
		send(rw, 200, obj{"tmdb_id": r.PathValue("id")})
	})
	on("silo", "POST /api/v2/scan", bearer, func(rw http.ResponseWriter, r *http.Request) {
		var b struct {
			ID   string `json:"library_id"`
			Path string `json:"path"`
		}
		json.NewDecoder(r.Body).Decode(&b)
		if _, err := os.Stat(b.Path); err != nil {
			send(rw, 400, obj{"title": "Malformed request", "status": 400, "detail": "Path does not exist"})
			return
		}
		w.Scanned = append(w.Scanned, b.ID+":"+b.Path)
		send(rw, 202, obj{"status": "accepted"})
	})
	return m
}

func (x Release) files() []string {
	if len(x.Files) > 0 {
		return x.Files
	}
	return []string{x.Title + ".mkv"}
}

// Fill puts a release in the mount.
func (w *World) Fill(x Release) { w.fill(filepath.Join(w.Mount, "__all__"), x) }

func (w *World) fill(root string, x Release) {
	dir := filepath.Join(root, x.Title)
	os.MkdirAll(dir, 0o755)
	if x.Bare {
		return
	}
	for _, f := range x.files() {
		b := make([]byte, 200<<10)
		if !x.Broken {
			copy(b, []byte{0x1a, 0x45, 0xdf, 0xa3})
		}
		copy(b[1000:], x.Hash)
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
}
