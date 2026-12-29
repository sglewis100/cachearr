// Package nzbhydra searches the user's Usenet and torrent indexers through NZBHydra2.
package nzbhydra

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/release"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	r.Register(adapter.Definition{Kind: adapter.Indexer, Type: "nzbhydra2", Name: "NZBHydra2", Description: "Searches the Usenet and torrent indexers you've set up in NZBHydra2. Usenet results are used only if Usenet is on for TorBox.",
		Fields: []adapter.Field{
			{Key: "url", Label: "Address", Type: adapter.URL, Required: true, Default: "http://nzbhydra2:5076"},
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "In NZBHydra2, open Config, then Main."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			return &client{remote.New("NZBHydra2", v["url"], true, remote.Key(v["api_key"])), v["api_key"]}, nil
		}})
}

type client struct {
	c   *remote.Client
	key string
}

type attr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

type item struct {
	Title string `xml:"title"`
	Link  string `xml:"link"`
	GUID  string `xml:"guid"`
	Date  string `xml:"pubDate"`
	Size  int64  `xml:"size"`
	Attrs []attr `xml:"attr"`
}

func (i *item) get(name string) string {
	for _, a := range i.Attrs {
		if a.Name == name {
			return a.Value
		}
	}
	return ""
}

func (i *item) number(name string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(i.get(name), "tt"))
	return n
}

type reply struct {
	XMLName xml.Name
	Code    string `xml:"code,attr"` // for errors, which arrive as a success
	Server  struct {
		Title string `xml:"title,attr"`
	} `xml:"server"`
	Items []item `xml:"channel>item"`
}

var errKey = errors.New("wrong API key")

func call(ctx context.Context, c *remote.Client, path string) (*reply, int, error) {
	res, b, err := c.Raw(ctx, "GET", path, nil, 32<<20)
	if err != nil {
		return nil, 0, err
	}
	x := &reply{}
	if xml.Unmarshal(b, x) != nil {
		return nil, res.StatusCode, remote.ErrNotJSON
	}
	if x.XMLName.Local == "error" {
		if x.Code == "100" {
			return nil, res.StatusCode, errKey
		}
		return nil, 500, nil
	}
	return x, res.StatusCode, nil
}

// working counts the indexers that are on, and those that aren't paused after failures.
// NZBHydra2 can be set to keep this to itself, so known tells whether it answered.
func (h *client) working(ctx context.Context) (on, up int, known bool) {
	var list []struct {
		State string `json:"state"`
	}
	if status, err := h.c.JSON(ctx, "POST", "/api/stats/indexers", map[string]string{"apikey": h.key}, &list); err != nil || status != 200 {
		return 0, 0, false
	}
	for _, i := range list {
		if i.State != "DISABLED_USER" {
			on++
		}
		if i.State == "ENABLED" {
			up++
		}
	}
	return on, up, true
}

func (h *client) Check(ctx context.Context) adapter.Health {
	x, status, err := call(ctx, h.c, "/api?t=caps")
	if errors.Is(err, errKey) {
		return h.c.BadKey()
	}
	if p, bad := h.c.Problem(status, err); bad {
		return p
	}
	if status != 200 || !strings.HasPrefix(x.Server.Title, "NZBHydra") {
		return remote.Failed("That address doesn't answer like NZBHydra2.", "Check the address. If NZBHydra2 uses a URL base, include it.")
	}
	out := adapter.Health{State: adapter.OK, Message: "Connected"}
	if on, up, known := h.working(ctx); known {
		out.Details = []adapter.Detail{{Label: "Indexers working", Value: fmt.Sprintf("%d of %d", up, on)}}
		if up == 0 {
			out.State, out.Message, out.Fix = adapter.Warning, "Connected, but no indexer is working.", "Open NZBHydra2 to add an indexer or see what's wrong."
		}
	}
	return out
}

func (h *client) SearchMovie(ctx context.Context, m *adapter.Movie, usenet bool) ([]adapter.Release, error) {
	return h.search(ctx, fmt.Sprintf("%s %d", release.Words(m.Title), m.Year), "2000", usenet)
}

func (h *client) Search(ctx context.Context, words string, movies, usenet bool) ([]adapter.Release, error) {
	category := "5000"
	if movies {
		category = "2000"
	}
	return h.search(ctx, words, category, usenet)
}

func (h *client) SearchTV(ctx context.Context, words string, usenet bool) ([]adapter.Release, error) {
	return h.search(ctx, release.Words(words), "5000", usenet)
}

func (h *client) search(ctx context.Context, words, category string, usenet bool) ([]adapter.Release, error) {
	if _, up, known := h.working(ctx); known && up == 0 {
		return nil, &remote.Outage{Message: "No indexer is working in NZBHydra2 right now."}
	}
	q := url.Values{"t": {"search"}, "q": {words}, "cat": {category}, "limit": {"500"}}.Encode()
	slow := h.c.Slow()
	ask := func(path string) ([]item, error) {
		x, status, err := call(ctx, slow, path+"?"+q)
		if errors.Is(err, errKey) {
			status, err = 401, nil
		}
		if err := slow.Need(status, err); err != nil {
			return nil, err
		}
		return x.Items, nil
	}
	// Torrents and Usenet have an address each. One can fail without spoiling the other.
	list, failure := ask("/torznab/api")
	out := []adapter.Release{}
	for _, i := range list {
		if i.Title == "" {
			continue
		}
		x := adapter.Release{Title: i.Title, Hash: release.Hash(i.get("infohash")), Link: i.get("magneturl"), Indexer: i.get("hydraIndexerName"), Size: i.Size, Seeders: i.number("seeders"), TMDB: i.number("tmdbid"), IMDB: i.number("imdb"), TVDB: i.number("tvdbid"), Posted: release.When(i.Date)}
		if x.Link == "" {
			x.Link = i.Link
		}
		if x.Hash == "" {
			x.Hash = release.MagnetHash(x.Link)
		}
		out = append(out, x)
	}
	if usenet {
		list, err := ask("/api")
		if err != nil {
			failure = err
		}
		for _, i := range list {
			if i.Title == "" || i.Link == "" {
				continue
			}
			from := i.get("hydraIndexerName")
			out = append(out, adapter.Release{Title: i.Title, Link: i.Link, Indexer: from, Size: i.Size, TMDB: i.number("tmdbid"), IMDB: i.number("imdb"), TVDB: i.number("tvdbid"), Posted: release.When(i.get("usenetdate"), i.Date), Usenet: true, Source: release.Source(from, i.GUID, i.Title, i.Size)})
		}
	}
	if len(out) == 0 && failure != nil {
		return nil, failure
	}
	return out, nil
}

func (h *client) NZB(ctx context.Context, r *adapter.Release) ([]byte, error) {
	res, b, err := h.c.Follow(ctx, r.Link, 95<<20, "/getnzb/") // TorBox takes files under 100 MB
	if err != nil {
		return nil, err
	}
	return release.ReplyNZB(res, b)
}

func (h *client) Resolve(ctx context.Context, r *adapter.Release) error {
	res, b, err := h.c.Follow(ctx, r.Link, 8<<20, "/gettorrent/")
	if err == nil {
		r.Hash, err = release.ReplyHash(res, b)
	}
	return err
}
