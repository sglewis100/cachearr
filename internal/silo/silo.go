// Package silo tells a Silo server which folders changed.
package silo

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"

	"cachearr/internal/adapter"
	"cachearr/internal/mediaserver"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.MediaServer, Type: "silo", Name: "Silo", Description: "Shows new movies in Silo as soon as they're ready.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://silo:8080"},
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "Create an account key while signed in to Silo as an admin."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			return &client{remote.New("Silo", v["url"], true, remote.Bearer(v["api_key"]))}, nil
		}})
}

type client struct{ c *remote.Client }

type library struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
	On    bool     `json:"enabled"`

	Chapters bool `json:"chapter_thumbnails_enabled"`
	Previews bool `json:"trickplay_enabled"`
	Generate bool `json:"trickplay_generate"` // off, it only uses previews that are already there
	Markers  bool `json:"intro_detection_enabled"`

	Type  string `json:"type"`
	Order string `json:"episode_order_provider"`
}

var orders = map[string]string{"tmdb": adapter.ByTMDB, "tvdb": adapter.ByTVDB}

func (s *client) Inspect(ctx context.Context) ([]string, []adapter.MediaLibrary, error) {
	libs, status, err := s.libraries(ctx)
	if err := s.c.Need(status, err); err != nil {
		return nil, nil, err
	}
	var out []adapter.MediaLibrary
	for _, x := range libs {
		l := adapter.MediaLibrary{Name: x.Name, Folders: x.Paths, Order: orders[x.Order]}
		if x.Previews && x.Generate {
			l.Risky = append(l.Risky, "Generate missing previews with FFmpeg")
		}
		if x.Chapters {
			l.Risky = append(l.Risky, "Generate chapter thumbnails")
		}
		if x.Markers {
			l.Risky = append(l.Risky, "Detect intro and credits markers")
		}
		out = append(out, l)
	}
	return nil, out, nil
}

func (s *client) libraries(ctx context.Context) ([]library, int, error) {
	var r struct {
		Items     []library `json:"items"`
		Libraries []library `json:"libraries"`
	}
	status, err := s.c.JSON(ctx, "GET", "/api/v2/libraries", nil, &r)
	return append(r.Items, r.Libraries...), status, err
}

func (s *client) Check(ctx context.Context) adapter.Health {
	libs, status, err := s.libraries(ctx)
	if status == 403 {
		return remote.Failed("The key works, but it isn't allowed to start scans.", "Use an account key that belongs to a Silo admin.")
	}
	if h, bad := s.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return remote.Failed("That address doesn't answer like Silo.", "Check the address, and that Silo is up to date.")
	}
	return adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Libraries", Value: fmt.Sprint(len(libs))}}}
}

func (s *client) Refresh(ctx context.Context, folder string) error {
	libs, status, err := s.libraries(ctx)
	if err := s.c.Need(status, err); err != nil {
		return err
	}
	for _, l := range libs {
		for _, p := range l.Paths {
			if mediaserver.Under(folder, p) {
				return s.c.Need(s.c.JSON(ctx, "POST", "/api/v2/scan", map[string]string{"library_id": l.ID, "path": mediaserver.Present(filepath.Clean(folder), p)}, nil))
			}
		}
	}
	return mediaserver.Uncovered("Silo", folder)
}

// Playing lists what Silo is showing to anyone, paused or not.
func (s *client) Playing(ctx context.Context) ([]adapter.Playing, error) {
	var out []adapter.Playing
	for cursor := ""; ; {
		var r struct {
			Items []struct {
				Type    string `json:"media_type"`
				Item    string `json:"media_item_id"`
				User    string `json:"user_id"`
				Profile string `json:"profile_id"`
				Title   string `json:"media_title"`
				Series  string `json:"series_title"`
				Season  int    `json:"season_number"`
				Episode int    `json:"episode_number"`
			} `json:"items"`
			Page struct {
				More bool   `json:"has_more"`
				Next string `json:"next_cursor"`
			} `json:"page"`
		}
		path := "/api/v2/admin/sessions?limit=200"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		if err := s.c.Need(s.c.JSON(ctx, "GET", path, nil, &r)); err != nil {
			return nil, err
		}
		for _, x := range r.Items {
			p := adapter.Playing{Episode: x.Type == "episode" || x.Episode > 0, Title: x.Title, Season: x.Season, Number: x.Episode}
			if p.Episode {
				p.Title = x.Series
			} else {
				var item struct {
					TMDB string `json:"tmdb_id"`
				}
				status, err := s.c.JSON(ctx, "GET", "/api/v2/admin/users/"+url.PathEscape(x.User)+"/profiles/"+url.PathEscape(x.Profile)+"/catalog/items/"+url.PathEscape(x.Item), nil, &item)
				if err == nil && status == 200 {
					p.TMDB, _ = strconv.Atoi(item.TMDB)
				} else {
					p.Title = "" // it could be any movie
				}
			}
			out = append(out, p)
		}
		if !r.Page.More || r.Page.Next == "" || r.Page.Next == cursor {
			return out, nil
		}
		cursor = r.Page.Next
	}
}
