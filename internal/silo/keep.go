package silo

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/mediaserver"
	"cachearr/internal/remote"
)

// A key reaches the profiles of the account it belongs to, except those with a PIN.

type profile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Locked bool   `json:"has_pin"`
}

type page struct {
	More bool   `json:"has_more"`
	Next string `json:"next_cursor"`
}

func (s *client) profiles(ctx context.Context) ([]profile, error) {
	var r struct {
		Items []profile `json:"items"`
	}
	return r.Items, s.c.Need(s.c.JSON(ctx, "GET", "/api/v2/profiles", nil, &r))
}

// as is the client acting for one profile.
func (s *client) as(profile string) *remote.Client {
	c := *s.c
	c.Auth = func(r *http.Request) {
		s.c.Auth(r)
		r.Header.Set("X-Profile-Id", profile)
	}
	return &c
}

func (s *client) Others(ctx context.Context) (string, error) {
	mine, err := s.profiles(ctx)
	if err != nil {
		return "", err
	}
	var names []string
	for _, p := range mine {
		if p.Locked {
			names = append(names, p.Name+" (has a PIN)")
		}
	}
	var me struct {
		ID string `json:"id"`
	}
	if err := s.c.Need(s.c.JSON(ctx, "GET", "/api/v2/account/me", nil, &me)); err != nil {
		return "", err
	}
	for cursor := ""; ; {
		var r struct {
			Items []struct {
				ID   string `json:"id"`
				Name string `json:"username"`
			} `json:"items"`
			Page page `json:"page"`
		}
		status, err := s.c.JSON(ctx, "GET", "/api/v2/admin/users?limit=100&cursor="+url.QueryEscape(cursor), nil, &r)
		if status == 403 {
			return "Cachearr's key isn't allowed to see who else uses Silo, so it can't move their progress.", nil
		}
		if err := s.c.Need(status, err); err != nil {
			return "", err
		}
		for _, u := range r.Items {
			if u.ID != me.ID {
				names = append(names, u.Name)
			}
		}
		if !r.Page.More || r.Page.Next == "" || r.Page.Next == cursor {
			return mediaserver.Stay("Silo lets Cachearr move progress only for the account its key belongs to.", names), nil
		}
		cursor = r.Page.Next
	}
}

type entry struct {
	ID     string `json:"content_id"`
	Title  string `json:"title"`
	TMDB   string `json:"tmdb_id"`
	TVDB   string `json:"tvdb_id"`
	IMDB   string `json:"imdb_id"`
	Season int    `json:"season_number"`
	Files  []struct {
		ID string `json:"file_id"`
	} `json:"files"`
	Data *struct {
		Position float64 `json:"position_seconds"`
		Length   float64 `json:"duration_seconds"`
		Played   bool    `json:"played"`
	} `json:"user_data"`
}

func (s *client) series(ctx context.Context, c *remote.Client, show *adapter.Show) (out []string, _ error) {
	for cursor := ""; ; {
		var r struct {
			Items []entry `json:"items"`
			Page  page    `json:"page"`
		}
		path := "/api/v2/catalog?type=series&skip_total=true&limit=200"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		if err := c.Need(c.JSON(ctx, "GET", path, nil, &r)); err != nil {
			return nil, err
		}
		for _, x := range r.Items {
			if x.TMDB == strconv.Itoa(show.TMDB) || show.TVDB > 0 && x.TVDB == strconv.Itoa(show.TVDB) || show.IMDB != "" && x.IMDB == show.IMDB || strings.EqualFold(x.Title, show.Title) {
				out = append(out, x.ID)
			}
		}
		if !r.Page.More || r.Page.Next == "" || r.Page.Next == cursor {
			return out, nil
		}
		cursor = r.Page.Next
	}
}

func (s *client) Viewed(ctx context.Context, folder string, show *adapter.Show) ([]adapter.Viewed, error) {
	people, err := s.profiles(ctx)
	if err != nil {
		return nil, err
	}
	var out []adapter.Viewed
	paths := map[string]map[string]string{} // of files, by series
	for _, who := range people {
		if who.Locked {
			continue
		}
		c := s.as(who.ID)
		list, err := s.series(ctx, c, show)
		if err != nil {
			return nil, err
		}
		for _, id := range list {
			at := "/api/v2/catalog/series/" + url.PathEscape(id) + "/seasons"
			if paths[id] == nil {
				var r struct {
					Items []struct {
						ID   string `json:"id"`
						Path string `json:"file_path"`
					} `json:"items"`
				}
				if err := c.Need(c.JSON(ctx, "GET", "/api/v2/admin/items/"+url.PathEscape(id)+"/files", nil, &r)); err != nil {
					return nil, err
				}
				paths[id] = map[string]string{}
				for _, f := range r.Items {
					if mediaserver.Under(filepath.Clean(f.Path), folder) {
						paths[id][f.ID] = f.Path
					}
				}
			}
			if len(paths[id]) == 0 {
				continue
			}
			var seasons struct {
				Items []entry `json:"items"`
			}
			if err := c.Need(c.JSON(ctx, "GET", at, nil, &seasons)); err != nil {
				return nil, err
			}
			for _, n := range seasons.Items {
				var r struct {
					Items []entry `json:"items"`
				}
				if err := c.Need(c.JSON(ctx, "GET", at+"/"+strconv.Itoa(n.Season)+"/episodes", nil, &r)); err != nil {
					return nil, err
				}
				for _, x := range r.Items {
					for _, f := range x.Files {
						if paths[id][f.ID] == "" {
							continue
						}
						v := adapter.Viewed{User: who.ID, Name: who.Name, Item: x.ID, Path: paths[id][f.ID]}
						if d := x.Data; d != nil {
							v.Watched, v.Position, v.Length = d.Played, int64(d.Position*1000), int64(d.Length*1000)
						}
						out = append(out, v)
					}
				}
			}
		}
	}
	return out, nil
}

func (s *client) SetViewed(ctx context.Context, now, want adapter.Viewed) error {
	c := s.as(now.User)
	if now.Watched != want.Watched || now.Position > 0 { // both also clear the position
		how := "DELETE"
		if want.Watched {
			how = "POST"
		}
		if err := c.Need(c.JSON(ctx, how, "/api/v2/watched/"+url.PathEscape(now.Item), nil, nil)); err != nil {
			return err
		}
	}
	if want.Position <= 0 {
		return nil
	}
	item := map[string]any{"media_item_id": now.Item, "position_ms": want.Position, "duration_ms": max(want.Length, 0), "force_overwrite": true}
	var r struct {
		Summary struct {
			Failed int `json:"failed"`
		} `json:"summary"`
	}
	if err := c.Need(c.JSON(ctx, "POST", "/api/v2/sync/progress", map[string]any{"items": []any{item}}, &r)); err != nil {
		return err
	}
	if r.Summary.Failed > 0 {
		return &remote.Outage{Message: "Silo didn't take over someone's progress."}
	}
	return nil
}

// Renew does nothing: Silo takes the details of an episode from its number each time.
func (s *client) Renew(context.Context, string, *adapter.Show) error { return nil }
