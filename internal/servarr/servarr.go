// Package servarr reads the libraries of Sonarr and Radarr, for importing them. It never changes anything there.
package servarr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	for _, x := range []struct {
		typ, name, port, about string
		shows                  bool
	}{{"sonarr", "Sonarr", "8989", "Import TV shows from Sonarr.", true}, {"radarr", "Radarr", "7878", "Import movies from Radarr.", false}} {
		r.Register(adapter.Definition{Kind: adapter.Manager, Type: x.typ, Name: x.name, Description: x.about,
			Fields: []adapter.Field{
				{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://" + x.typ + ":" + x.port},
				{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "In " + x.name + ", under Settings, General, Security. Cachearr only reads from " + x.name + " and never changes anything there."},
			},
			New: func(v adapter.Values) (adapter.Service, error) {
				return &client{remote.New(x.name, v["url"], true, remote.Header("X-Api-Key", v["api_key"])), x.name, x.shows}, nil
			}})
	}
}

type client struct {
	c     *remote.Client
	name  string
	shows bool
}

func (a *client) Shows() bool { return a.shows }

func (a *client) Check(ctx context.Context) adapter.Health {
	var x struct {
		App     string `json:"appName"`
		Version string `json:"version"`
	}
	status, err := a.c.JSON(ctx, "GET", "/api/v3/system/status", nil, &x)
	if h, bad := a.c.Problem(status, err); bad {
		return h
	}
	if status == http.StatusNotFound || x.App == "" {
		return remote.Failed("That address doesn't answer like "+a.name+".", "Check the address. If "+a.name+" uses a URL base, include it. Version 3 or later is needed.")
	}
	if !strings.EqualFold(x.App, a.name) {
		return remote.Failed("That's "+x.App+", not "+a.name+".", "Check the address and port.")
	}
	return adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Version", Value: x.Version}}}
}

func (a *client) get(ctx context.Context, path string, out any) error {
	res, b, err := a.c.Slow().Raw(ctx, "GET", path, nil, 256<<20) // thousands of titles come in one reply
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	if err := a.c.Need(status, err); err != nil {
		return err
	}
	if json.Unmarshal(b, out) != nil {
		return a.c.Need(0, remote.ErrNotJSON)
	}
	return nil
}

type title struct {
	ID         int      `json:"id"`
	Title      string   `json:"title"`
	Year       int      `json:"year"`
	TMDB       int      `json:"tmdbId"`
	TVDB       int      `json:"tvdbId"`
	Monitored  bool     `json:"monitored"`
	New        string   `json:"monitorNewItems"` // "none" if new seasons aren't
	Genres     []string `json:"genres"`
	Tags       []int    `json:"tags"`
	Quality    int      `json:"qualityProfileId"`
	Added      string   `json:"added"`
	Ended      bool     `json:"ended"`
	HasFile    bool     `json:"hasFile"`
	SizeOnDisk int64    `json:"sizeOnDisk"`
	Statistics struct {
		Files    int   `json:"episodeFileCount"`
		Episodes int   `json:"episodeCount"` // that aired and are monitored or there
		Size     int64 `json:"sizeOnDisk"`
	} `json:"statistics"`
	File struct {
		Quality struct {
			Quality struct {
				Resolution int `json:"resolution"`
			} `json:"quality"`
		} `json:"quality"`
	} `json:"movieFile"`
}

func (a *client) Titles(ctx context.Context) ([]adapter.Managed, error) {
	path := "/api/v3/movie"
	if a.shows {
		path = "/api/v3/series"
	}
	var list []title
	if err := a.get(ctx, path, &list); err != nil {
		return nil, err
	}
	var tags []struct {
		ID    int    `json:"id"`
		Label string `json:"label"`
	}
	var profiles []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	if err := a.get(ctx, "/api/v3/tag", &tags); err != nil {
		return nil, err
	}
	if err := a.get(ctx, "/api/v3/qualityprofile", &profiles); err != nil {
		return nil, err
	}
	label, profile := map[int]string{}, map[int]string{}
	for _, t := range tags {
		label[t.ID] = t.Label
	}
	for _, p := range profiles {
		profile[p.ID] = p.Name
	}
	out := make([]adapter.Managed, 0, len(list))
	for _, t := range list {
		m := adapter.Managed{ID: t.ID, TMDB: t.TMDB, TVDB: t.TVDB, Title: t.Title, Year: t.Year, Monitored: t.Monitored, Follow: t.Monitored && t.New != "none", Quality: profile[t.Quality],
			Genres: append([]string{}, t.Genres...), Tags: []string{}, Ended: t.Ended, Files: t.Statistics.Files, Episodes: t.Statistics.Episodes, Size: max(t.SizeOnDisk, t.Statistics.Size), Resolution: t.File.Quality.Quality.Resolution}
		if t.HasFile {
			m.Files = 1
		}
		for _, n := range t.Tags {
			if label[n] != "" {
				m.Tags = append(m.Tags, label[n])
			}
		}
		if at, err := time.Parse(time.RFC3339, t.Added); err == nil && at.Year() > 1970 {
			m.Added = at.Unix()
		}
		out = append(out, m)
	}
	return out, nil
}

func (a *client) Episodes(ctx context.Context, id int) ([]adapter.ManagedEpisode, error) {
	var list []struct {
		Season    int    `json:"seasonNumber"`
		Number    int    `json:"episodeNumber"`
		Aired     string `json:"airDate"`
		Monitored bool   `json:"monitored"`
		HasFile   bool   `json:"hasFile"`
	}
	if err := a.get(ctx, fmt.Sprintf("/api/v3/episode?seriesId=%d", id), &list); err != nil {
		return nil, err
	}
	out := make([]adapter.ManagedEpisode, 0, len(list))
	for _, e := range list {
		out = append(out, adapter.ManagedEpisode{Season: e.Season, Number: e.Number, Aired: e.Aired, Monitored: e.Monitored, HasFile: e.HasFile})
	}
	return out, nil
}

// Naming reads how files are named there.
func (a *client) Naming(ctx context.Context) (*adapter.ManagedNames, error) {
	var x struct {
		MovieFolder string `json:"movieFolderFormat"`
		Movie       string `json:"standardMovieFormat"`
		ShowFolder  string `json:"seriesFolderFormat"`
		Season      string `json:"seasonFolderFormat"`
		Episode     string `json:"standardEpisodeFormat"`
		Several     int    `json:"multiEpisodeStyle"`
		Colon       any    `json:"colonReplacementFormat"` // a word in Radarr, a number in Sonarr
	}
	if err := a.get(ctx, "/api/v3/config/naming", &x); err != nil {
		return nil, err
	}
	n := &adapter.ManagedNames{Folder: x.MovieFolder, File: x.Movie, Colon: "smart"}
	if a.shows {
		n = &adapter.ManagedNames{Folder: x.ShowFolder, Season: x.Season, File: x.Episode, Repeat: x.Several == 1 || x.Several == 2, Colon: "smart"}
	}
	switch strings.ToLower(fmt.Sprint(x.Colon)) {
	case "delete", "0":
		n.Colon = "delete"
	case "dash", "1":
		n.Colon = "dash"
	}
	return n, nil
}
