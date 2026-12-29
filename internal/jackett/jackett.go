// Package jackett searches the user's torrent indexers through Jackett.
package jackett

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Indexer, Type: "jackett", Name: "Jackett", Description: "Searches all the torrent indexers you've set up in Jackett.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://jackett:9117"},
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "At the top right of Jackett's page."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			return &client{remote.New("Jackett", v["url"], true, remote.Key(v["api_key"]))}, nil
		}})
}

type client struct{ c *remote.Client }

const results = "/api/v2.0/indexers/all/results"

func (j *client) Check(ctx context.Context) adapter.Health {
	res, b, err := j.c.Raw(ctx, "GET", results+"/torznab/api?t=indexers&configured=true", nil, 32<<20)
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	if h, bad := j.c.Problem(status, err); bad {
		return h
	}
	var x struct {
		XMLName xml.Name
		Code    string `xml:"code,attr"`
		List    []struct {
			ID string `xml:"id,attr"`
		} `xml:"indexer"`
	}
	bad := xml.Unmarshal(b, &x) != nil
	switch {
	case !bad && x.XMLName.Local == "error" && x.Code == "100":
		return j.c.BadKey()
	case bad || status != 200 || x.XMLName.Local != "indexers":
		return remote.Failed("That address doesn't answer like Jackett.", "Check the address. If Jackett uses a base path, include it.")
	}
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Indexers", Value: fmt.Sprint(len(x.List))}}}
	if len(x.List) == 0 {
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but Jackett has no indexers.", "Open Jackett and add an indexer."
	}
	return h
}

func (j *client) SearchMovie(ctx context.Context, m *adapter.Movie, _ bool) ([]adapter.Release, error) {
	return j.search(ctx, fmt.Sprintf("%s %d", release.Words(m.Title), m.Year), "2000")
}

func (j *client) Search(ctx context.Context, words string, movies, _ bool) ([]adapter.Release, error) {
	category := "5000"
	if movies {
		category = "2000"
	}
	return j.search(ctx, words, category)
}

func (j *client) SearchTV(ctx context.Context, words string, _ bool) ([]adapter.Release, error) {
	return j.search(ctx, release.Words(words), "5000")
}

func (j *client) search(ctx context.Context, words, category string) ([]adapter.Release, error) {
	var all struct {
		Indexers []struct {
			Status int // 2 when it worked
		}
		Results []struct {
			Title, Tracker, InfoHash, MagnetURI, Link, PublishDate string
			Size                                                   int64
			Seeders, IMDB, TMDB, TVDBID                            *int
		}
	}
	s := j.c.Slow()
	if err := s.Need(s.JSON(ctx, "GET", results+"?"+url.Values{"Query": {words}, "Category[]": {category}}.Encode(), nil, &all)); err != nil {
		return nil, err
	}
	worked := false
	for _, i := range all.Indexers {
		worked = worked || i.Status == 2
	}
	if !worked {
		return nil, &remote.Outage{Message: "No indexer is working in Jackett right now."}
	}
	n := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	out := []adapter.Release{}
	for _, r := range all.Results {
		if r.Title == "" {
			continue
		}
		x := adapter.Release{Title: r.Title, Hash: release.Hash(r.InfoHash), Link: r.MagnetURI, Indexer: r.Tracker, Size: r.Size, Seeders: n(r.Seeders), TMDB: n(r.TMDB), IMDB: n(r.IMDB), TVDB: n(r.TVDBID), Posted: release.When(r.PublishDate)}
		if x.Link == "" {
			x.Link = r.Link
		}
		if x.Hash == "" {
			x.Hash = release.MagnetHash(x.Link)
		}
		out = append(out, x)
	}
	return out, nil
}

func (j *client) NZB(context.Context, *adapter.Release) ([]byte, error) {
	return nil, errors.New("Jackett has no Usenet indexers")
}

func (j *client) Resolve(ctx context.Context, r *adapter.Release) error {
	res, b, err := j.c.Follow(ctx, r.Link, 8<<20, "/dl/")
	if err == nil {
		r.Hash, err = release.ReplyHash(res, b)
	}
	return err
}
