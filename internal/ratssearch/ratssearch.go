// Package ratssearch searches the torrents that the user's own Rats Search has collected.
package ratssearch

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Indexer, Type: "ratssearch", Name: "Rats Search", Description: "Searches the torrents your own Rats Search has collected. It joins the BitTorrent network to find them, and has no sign-in, so keep it private.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://rats-search:8095", Help: "Turn on the REST API in its settings first."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			return &client{remote.New("Rats Search", v["url"], true, nil)}, nil
		}})
}

type client struct{ c *remote.Client }

func (c *client) Check(ctx context.Context) adapter.Health {
	var x struct {
		Success bool `json:"success"`
		Data    struct {
			Torrents *int `json:"torrents"`
		} `json:"data"`
	}
	status, err := c.c.JSON(ctx, "GET", "/api/stats.get", nil, &x)
	if h, bad := c.c.Problem(status, err); bad {
		return h
	}
	if status != 200 || !x.Success || x.Data.Torrents == nil {
		return remote.Failed("That address doesn't answer like Rats Search.", "Check the address, and that its REST API is on.")
	}
	h := adapter.Health{State: adapter.OK, Message: "Connected", Details: []adapter.Detail{{Label: "Torrents collected", Value: fmt.Sprint(*x.Data.Torrents)}}}
	if *x.Data.Torrents == 0 {
		h.State, h.Message, h.Fix = adapter.Warning, "Connected, but it hasn't collected any torrents yet.", "A new one needs time to find them. Check that its indexer is on."
	}
	return h
}

func (c *client) SearchMovie(ctx context.Context, m *adapter.Movie, _ bool) ([]adapter.Release, error) {
	return c.search(ctx, fmt.Sprintf("%s %d", release.Words(m.Title), m.Year))
}

func (c *client) Search(ctx context.Context, words string, _, _ bool) ([]adapter.Release, error) {
	return c.search(ctx, words)
}

func (c *client) SearchTV(ctx context.Context, words string, _ bool) ([]adapter.Release, error) {
	return c.search(ctx, release.Words(words))
}

func (c *client) search(ctx context.Context, words string) ([]adapter.Release, error) {
	var x struct {
		Success bool `json:"success"`
		Data    []struct {
			Hash    string `json:"hash"`
			Name    string `json:"name"`
			Size    int64  `json:"size"`
			Seeders int    `json:"seeders"`
		} `json:"data"`
	}
	if err := c.c.Need(c.c.JSON(ctx, "GET", "/api/search.torrents?"+url.Values{"text": {words}, "type": {"video"}, "limit": {"300"}}.Encode(), nil, &x)); err != nil {
		return nil, err
	}
	if !x.Success {
		return nil, &remote.Outage{Message: "Rats Search couldn't search right now."}
	}
	out := []adapter.Release{}
	for _, r := range x.Data {
		if h := release.Hash(r.Hash); h != "" && r.Name != "" {
			out = append(out, adapter.Release{Title: r.Name, Hash: h, Link: "magnet:?xt=urn:btih:" + h, Indexer: "Rats Search", Size: r.Size, Seeders: max(0, r.Seeders)})
		}
	}
	return out, nil
}

func (c *client) NZB(context.Context, *adapter.Release) ([]byte, error) {
	return nil, errors.New("Rats Search has no Usenet releases")
}

// Resolve has nothing to look up: every result comes with its hash.
func (c *client) Resolve(context.Context, *adapter.Release) error {
	return errors.New("Rats Search gave no hash")
}
