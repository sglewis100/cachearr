// Package arr answers the few read-only questions that Bazarr asks Radarr and Sonarr, from
// Cachearr's library. Bazarr can't read a library in any other way. Nothing can be changed here.
package arr

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"cachearr/internal/events"
	"cachearr/internal/library"
	"cachearr/internal/live"
	"cachearr/internal/release"
	"cachearr/internal/secret"
)

// The versions Cachearr answers with. Bazarr repeats them, which shows that it's connected to
// Cachearr and not to the real thing. Its behavior depends on the first numbers.
const (
	Radarr = "6.0.99.8484"
	Sonarr = "4.0.99.8484"
)

type Server struct {
	db    *sql.DB
	box   *secret.Box
	lib   *library.Service
	hub   *live.Hub
	log   *slog.Logger
	on    func(context.Context) (bool, error) // whether an admin added Bazarr
	Pause time.Duration                       // to gather changes before telling Bazarr

	mu sync.Mutex
}

func New(db *sql.DB, box *secret.Box, lib *library.Service, hub *live.Hub, log *slog.Logger, on func(context.Context) (bool, error)) *Server {
	return &Server{db: db, box: box, lib: lib, hub: hub, log: log, on: on, Pause: 2 * time.Second}
}

const keyName = "bazarr.key"

// Key is what Bazarr has to send. It's made the first time someone needs it.
func (s *Server) Key(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, err := s.saved(ctx)
	if err != nil || k != "" {
		return k, err
	}
	return s.renew(ctx, s.db)
}

func (s *Server) saved(ctx context.Context) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key=?", keyName).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	sealed, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return "", nil // damaged, so a new one is made
	}
	b, err := s.box.Open(sealed, keyName)
	if err != nil {
		return "", nil // secret.key was replaced
	}
	return string(b), nil
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func (s *Server) renew(ctx context.Context, x execer) (string, error) {
	k := strings.ToLower(rand.Text())
	_, err := x.ExecContext(ctx, "INSERT INTO settings VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", keyName, base64.StdEncoding.EncodeToString(s.box.Seal([]byte(k), keyName)))
	return k, err
}

// NewKey replaces the key, so the old one stops working.
func (s *Server) NewKey(ctx context.Context, actor string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	k, err := s.renew(ctx, tx)
	if err != nil {
		return "", err
	}
	if err := events.Add(ctx, tx, actor, "bazarr.key_changed", "", ""); err != nil {
		return "", err
	}
	return k, tx.Commit()
}

func (s *Server) allowed(r *http.Request) (bool, error) {
	q := r.URL.Query()
	given := r.Header.Get("X-Api-Key")
	for _, k := range []string{"apikey", "access_token"} { // the second is for the live feed
		if given == "" {
			given = q.Get(k)
		}
	}
	if given == "" {
		return false, nil
	}
	if on, err := s.on(r.Context()); err != nil || !on {
		return false, err
	}
	s.mu.Lock()
	k, err := s.saved(r.Context())
	s.mu.Unlock()
	return k != "" && subtle.ConstantTimeCompare([]byte(k), []byte(given)) == 1, err
}

func send(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

type o = map[string]any

// Handler serves /radarr/ and /sonarr/, each as if it were that app.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, f func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			v, err := f(r)
			switch {
			case errors.Is(err, library.ErrNotFound):
				send(w, http.StatusNotFound, o{"message": "NotFound"})
			case r.Context().Err() != nil:
			case err != nil:
				s.log.Error("could not answer Bazarr", "path", r.URL.Path, "error", err)
				send(w, http.StatusInternalServerError, o{"message": "Something went wrong."})
			default:
				send(w, http.StatusOK, v)
			}
		})
	}
	for app, version := range map[string]string{"radarr": Radarr, "sonarr": Sonarr} {
		base := "/" + app
		status := func(*http.Request) (any, error) {
			return o{"appName": strings.ToUpper(app[:1]) + app[1:], "instanceName": "Cachearr", "version": version, "urlBase": base}, nil
		}
		handle("GET "+base+"/api/system/status", status)
		handle("GET "+base+"/api/v3/system/status", status)
		none := func(*http.Request) (any, error) { return []any{}, nil }
		handle("GET "+base+"/api/v3/tag", none)
		handle("GET "+base+"/api/v3/languageprofile", none)
		handle("GET "+base+"/api/v3/qualityprofile", func(*http.Request) (any, error) { return []o{{"id": 1, "name": "Cachearr"}}, nil })
		handle("GET "+base+"/api/v3/history", func(*http.Request) (any, error) {
			return o{"page": 1, "pageSize": 10, "totalRecords": 0, "records": []any{}}, nil
		})
		root := func(ctx context.Context) (string, error) {
			c, err := s.lib.Settings(ctx)
			if app == "radarr" {
				return c.Folder, err
			}
			return c.Shows, err
		}
		handle("GET "+base+"/api/v3/rootfolder", func(r *http.Request) (any, error) {
			dir, err := root(r.Context())
			if err != nil || dir == "" {
				return []any{}, err
			}
			return []o{{"id": 1, "path": strings.TrimRight(dir, "/") + "/", "accessible": true, "unmappedFolders": []any{}}}, nil
		})
		// Bazarr's folder picker, for people whose paths differ. It only gets to see the library folder.
		handle("GET "+base+"/api/v3/filesystem", func(r *http.Request) (any, error) {
			dir, err := root(r.Context())
			if err != nil || dir == "" {
				return o{"directories": []any{}, "files": []any{}}, err
			}
			return o{"directories": []o{{"type": "folder", "name": filepath.Base(dir), "path": dir}}, "files": []any{}}, nil
		})
		// Bazarr asks for a rescan after saving subtitles. Media servers notice those by themselves.
		handle("POST "+base+"/api/v3/command", func(*http.Request) (any, error) {
			return o{"id": 1, "name": "Rescan", "status": "completed"}, nil
		})
		mux.HandleFunc("GET "+base+"/api/v3/MediaCover/{id}/{file}", s.cover(app))
		mux.HandleFunc("POST "+base+"/signalr/messages/negotiate", s.negotiate)
		mux.HandleFunc("GET "+base+"/signalr/messages", s.feed(app))
	}

	handle("GET /radarr/api/v3/movie", func(r *http.Request) (any, error) { return s.movies(r.Context(), 0) })
	handle("GET /radarr/api/v3/movie/{id}", func(r *http.Request) (any, error) {
		return one(r, func(id int64) ([]o, error) { return s.movies(r.Context(), id) })
	})
	all := func(r *http.Request) (any, error) { return s.series(r.Context(), 0) }
	handle("GET /sonarr/api/v3/series", all)
	handle("GET /sonarr/api/v3/series/{$}", all)
	handle("GET /sonarr/api/v3/series/{id}", func(r *http.Request) (any, error) {
		return one(r, func(id int64) ([]o, error) { return s.series(r.Context(), id) })
	})
	handle("GET /sonarr/api/v3/episode", func(r *http.Request) (any, error) {
		id, err := show(r)
		if err != nil {
			return nil, err
		}
		return s.episodes(r.Context(), id, 0)
	})
	handle("GET /sonarr/api/v3/episode/{id}", func(r *http.Request) (any, error) {
		return one(r, func(id int64) ([]o, error) { return s.episodes(r.Context(), 0, id) })
	})
	handle("GET /sonarr/api/v3/episodeFile", func(r *http.Request) (any, error) {
		id, err := show(r)
		if err != nil {
			return nil, err
		}
		return s.episodeFiles(r.Context(), id, 0)
	})
	handle("GET /sonarr/api/v3/episodeFile/{id}", func(r *http.Request) (any, error) {
		return one(r, func(id int64) ([]o, error) { return s.episodeFiles(r.Context(), 0, id) })
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { send(w, http.StatusNotFound, o{"message": "NotFound"}) })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, err := s.allowed(r)
		if err != nil {
			s.log.Error("could not check Bazarr's key", "error", err)
			send(w, http.StatusInternalServerError, o{"message": "Something went wrong."})
			return
		}
		if !ok {
			send(w, http.StatusUnauthorized, o{"error": "Unauthorized"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		mux.ServeHTTP(w, r)
	})
}

func one(r *http.Request, get func(id int64) ([]o, error)) (any, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return nil, library.ErrNotFound
	}
	list, err := get(id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, library.ErrNotFound
	}
	return list[0], nil
}

func show(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.URL.Query().Get("seriesId"), 10, 64)
	if err != nil || id < 1 {
		return 0, library.ErrNotFound
	}
	return id, nil
}

func (s *Server) movies(ctx context.Context, only int64) ([]o, error) {
	list, err := s.lib.NumberedMovies(ctx, only)
	out := make([]o, len(list))
	for n, m := range list {
		i := m.Info
		f := file(m.Video, release.Parse(m.Video.Release), i.Language)
		f["movieId"], f["relativePath"] = m.ID, filepath.Base(m.Video.Path)
		out[n] = o{"id": m.ID, "title": i.Title, "originalTitle": i.Original, "originalLanguage": spoken(i.Language), "alternateTitles": titles(i.Aliases),
			"sortTitle": strings.ToLower(i.Title), "year": i.Year, "overview": i.Overview, "tmdbId": i.TMDB, "imdbId": i.IMDB, "images": images("radarr", m.ID),
			"path": m.Folder, "rootFolderPath": filepath.Dir(m.Folder), "monitored": true, "qualityProfileId": 1, "tags": []any{}, "added": when(m.Created),
			"hasFile": true, "movieFileId": m.Video.ID, "movieFile": f, "sizeOnDisk": m.Video.Size, "runtime": i.Runtime, "genres": i.Genres}
	}
	return out, err
}

func (s *Server) series(ctx context.Context, only int64) ([]o, error) {
	list, err := s.lib.NumberedShows(ctx, only)
	out := make([]o, len(list))
	for n, x := range list {
		i := x.Info
		ended := i.Stage == "Ended" || i.Stage == "Canceled"
		out[n] = o{"id": x.ID, "title": i.Title, "originalTitle": i.Original, "originalLanguage": spoken(i.Language), "alternateTitles": titles(i.Aliases),
			"sortTitle": strings.ToLower(i.Title), "year": i.Year, "overview": i.Overview, "tvdbId": i.TVDB, "tmdbId": i.TMDB, "imdbId": i.IMDB, "images": images("sonarr", x.ID),
			"path": x.Folder, "rootFolderPath": filepath.Dir(x.Folder), "monitored": true, "qualityProfileId": 1, "tags": []any{}, "added": when(x.Created),
			"seriesType": x.Kind, "ended": ended, "runtime": i.Runtime, "genres": i.Genres, "statistics": o{"episodeFileCount": x.Episodes}}
	}
	return out, err
}

func (s *Server) episodes(ctx context.Context, show, only int64) ([]o, error) {
	list, err := s.lib.NumberedEpisodes(ctx, show, only, 0)
	out := make([]o, len(list))
	for n, e := range list {
		out[n] = o{"id": e.ID, "seriesId": e.Show, "seasonNumber": e.Season, "episodeNumber": e.Number, "title": e.Title, "airDate": e.Aired,
			"monitored": true, "hasFile": true, "episodeFileId": e.Video.ID, "episodeFile": episodeFile(e)}
	}
	return out, err
}

func (s *Server) episodeFiles(ctx context.Context, show, only int64) ([]o, error) {
	list, err := s.lib.NumberedEpisodes(ctx, show, 0, only)
	out := make([]o, len(list))
	for n, e := range list {
		out[n] = episodeFile(e)
	}
	return out, err
}

func episodeFile(e library.NumberedEpisode) o {
	i, _ := release.ParseShow(e.Video.Release)
	f := file(e.Video, i, "")
	f["seriesId"], f["seasonNumber"] = e.Show, e.Season
	return f
}

// file describes a video by its release's name. Languages are left out when the name doesn't say.
func file(v library.Video, i release.Info, original string) o {
	source := map[string]string{"Remux": "Remux", "BluRay": "Bluray", "WEB-DL": "WEBDL", "WEBRip": "WEBRip", "HDTV": "HDTV", "DVD": "DVD"}[i.Source]
	name := source
	switch {
	case source == "":
		name = "Unknown"
	case i.Resolution > 0:
		name += "-" + strconv.Itoa(i.Resolution) + "p"
	}
	codec := map[string]string{"H.265": "x265", "H.264": "x264", "AV1": "AV1"}[i.Codec]
	langs := i.Languages
	if len(langs) == 0 && original != "" && !i.Multi {
		langs = []string{original}
	}
	spoke := []o{}
	for _, l := range langs {
		if x, ok := spoken(l).(o); ok {
			spoke = append(spoke, x)
		}
	}
	return o{"id": v.ID, "path": v.Path, "size": v.Size, "dateAdded": when(v.LinkedAt), "sceneName": v.Release, "releaseGroup": i.Group, "languages": spoke,
		"quality":   o{"quality": o{"id": 1, "name": name, "source": strings.ToLower(source), "resolution": i.Resolution}},
		"mediaInfo": o{"videoCodec": codec, "audioCodec": ""}}
}

func spoken(code string) any {
	t, err := language.Parse(code)
	if err != nil {
		return nil
	}
	n := display.English.Languages().Name(t)
	if n == "" {
		return nil
	}
	return o{"id": 1, "name": n}
}

func titles(list []string) []o {
	out := make([]o, len(list))
	for n, t := range list {
		out[n] = o{"title": t}
	}
	return out
}

func when(at int64) string { return time.Unix(at, 0).UTC().Format(time.RFC3339) }

// images are in the order that Bazarr counts on for movies.
func images(app string, id int64) []o {
	base := "/" + app + "/MediaCover/" + strconv.FormatInt(id, 10)
	return []o{{"coverType": "poster", "url": base + "/poster.jpg"}, {"coverType": "fanart", "url": base + "/fanart.jpg"}}
}

func (s *Server) cover(app string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		var poster, backdrop string
		var err error
		if app == "radarr" {
			var list []library.NumberedMovie
			if list, err = s.lib.NumberedMovies(r.Context(), max(id, -1)); id > 0 && len(list) > 0 {
				poster, backdrop = list[0].Info.Poster, list[0].Info.Backdrop
			}
		} else {
			var list []library.NumberedShow
			if list, err = s.lib.NumberedShows(r.Context(), max(id, -1)); id > 0 && len(list) > 0 {
				poster, backdrop = list[0].Info.Poster, list[0].Info.Backdrop
			}
		}
		size, name := "w342", poster
		if strings.HasPrefix(r.PathValue("file"), "fanart") {
			size, name = "w1280", backdrop
		}
		var b []byte
		if err == nil && name != "" {
			b, err = s.lib.Art(r.Context(), size, name)
		}
		if err != nil || len(b) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", http.DetectContentType(b))
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Write(b)
	}
}
