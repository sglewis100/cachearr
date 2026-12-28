// Package silo tells a Silo server which folders changed.
package silo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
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

func under(folder, root string) bool {
	root = filepath.Clean(root)
	return folder == root || strings.HasPrefix(folder, strings.TrimSuffix(root, "/")+"/")
}

// present climbs from a folder that was removed to one that's still there, since Silo refuses
// to scan a missing path. It never goes above the library's own folder.
func present(folder, root string) string {
	root = filepath.Clean(root)
	for folder != root {
		if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		folder = filepath.Dir(folder)
	}
	return folder
}

func (s *client) Refresh(ctx context.Context, folder string) error {
	libs, status, err := s.libraries(ctx)
	if err := s.c.Need(status, err); err != nil {
		return err
	}
	for _, l := range libs {
		for _, p := range l.Paths {
			if under(folder, p) {
				return s.c.Need(s.c.JSON(ctx, "POST", "/api/v2/scan", map[string]string{"library_id": l.ID, "path": present(filepath.Clean(folder), p)}, nil))
			}
		}
	}
	return &remote.Outage{Message: "No Silo library covers " + folder + ". Add that folder to a library in Silo."}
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
