package tmdb

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"cachearr/internal/adapter"
)

func (c *client) Card(ctx context.Context, kind string, id int) (*adapter.Card, error) {
	if kind == "show" {
		var s show
		status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/tv/%d", id), nil, &s)
		if status == http.StatusNotFound {
			return nil, nil
		} else if err := c.api.Need(status, err); err != nil {
			return nil, err
		}
		x := s.convert()
		return &adapter.Card{Listed: adapter.Listed{Kind: kind, TMDB: id, Title: x.Title, Year: x.Year, Poster: x.Poster, Genres: x.Genres}, Released: x.First}, nil
	}
	var m movie
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/movie/%d", id), nil, &m)
	if status == http.StatusNotFound {
		return nil, nil
	} else if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	x := m.convert()
	o := &adapter.Card{Listed: adapter.Listed{Kind: kind, TMDB: id, Title: x.Title, Year: x.Year, Poster: x.Poster, Genres: x.Genres}, Released: x.Cinema}
	if x.Collection != nil {
		o.Collection = x.Collection.ID
	}
	return o, nil
}

type collection struct {
	ID     int     `json:"id"`
	Name   string  `json:"name"`
	Poster string  `json:"poster_path"`
	Parts  []movie `json:"parts"`
}

func (c collection) convert() adapter.Collected {
	o := adapter.Collected{ID: c.ID, Name: c.Name, Poster: strings.TrimPrefix(c.Poster, "/")}
	slices.SortStableFunc(c.Parts, func(a, b movie) int { // release order, undated last
		return strings.Compare(cmp.Or(a.Released, "9999"), cmp.Or(b.Released, "9999"))
	})
	for _, m := range c.Parts {
		if x := m.convert(); x.TMDB > 0 && x.Title != "" {
			o.Parts = append(o.Parts, adapter.Listed{Kind: "movie", TMDB: x.TMDB, Title: x.Title, Year: x.Year, Poster: x.Poster})
		}
	}
	return o
}

func (c *client) Collected(ctx context.Context, id int) (*adapter.Collected, error) {
	var r collection
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/collection/%d", id), nil, &r)
	if status == http.StatusNotFound {
		return nil, nil
	} else if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	o := r.convert()
	return &o, nil
}

func (c *client) SearchCollections(ctx context.Context, query string) ([]adapter.Collected, error) {
	var r struct {
		Results []collection `json:"results"`
	}
	if err := c.api.Need(c.api.JSON(ctx, "GET", "/3/search/collection?"+url.Values{"query": {query}, "include_adult": {"false"}}.Encode(), nil, &r)); err != nil {
		return nil, err
	}
	out := []adapter.Collected{}
	for _, x := range r.Results {
		if x.ID > 0 && x.Name != "" {
			out = append(out, x.convert())
		}
	}
	return out, nil
}
