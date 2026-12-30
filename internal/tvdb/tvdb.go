// Package tvdb gets the orders that TheTVDB numbers episodes in, with a person's own key. TMDB stays the
// source of everything else. It's sent only a show's public TheTVDB or IMDb number.
package tvdb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

const address = "https://api4.thetvdb.com/v4"

func Register(r *adapter.Registry, override string) {
	if override == "" {
		override = address
	}
	r.Register(adapter.Definition{Kind: adapter.Numbering, Type: "tvdb", Name: "TheTVDB", Description: "How TheTVDB numbers episodes, which many releases follow.",
		Fields: []adapter.Field{
			{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true, Help: "Your own project key, from TheTVDB's dashboard.", Link: "https://www.thetvdb.com/dashboard/account/apikey"},
			{Key: "pin", Label: "Subscriber PIN", Type: adapter.Secret, Help: "Only for a key that uses end-user subscriptions. Leave it empty otherwise."},
		},
		New: func(v adapter.Values) (adapter.Service, error) {
			c := &client{key: v["api_key"], pin: v["pin"]}
			c.in = remote.New("TheTVDB", override, false, nil)
			c.c = remote.New("TheTVDB", override, false, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+c.pass()) })
			c.c.Texts = true
			return c, nil
		}})
}

type client struct {
	key, pin string
	in, c    *remote.Client
	mu       sync.Mutex
	token    string
	until    time.Time
}

func (c *client) pass() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token
}

// sign gets a token, which TheTVDB lets work for a month.
func (c *client) sign(ctx context.Context) (int, error) {
	c.mu.Lock()
	fresh := c.token != "" && time.Now().Before(c.until)
	c.mu.Unlock()
	if fresh {
		return http.StatusOK, nil
	}
	body := map[string]string{"apikey": c.key}
	if c.pin != "" {
		body["pin"] = c.pin
	}
	var r struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	status, err := c.in.JSON(ctx, "POST", "/login", body, &r)
	if err != nil || status != http.StatusOK {
		return status, err
	}
	if r.Data.Token == "" {
		return http.StatusUnauthorized, nil
	}
	c.mu.Lock()
	c.token, c.until = r.Data.Token, time.Now().Add(20*24*time.Hour)
	c.mu.Unlock()
	return status, nil
}

func (c *client) get(ctx context.Context, path string, out any) (int, error) {
	if status, err := c.sign(ctx); err != nil || status != http.StatusOK {
		return status, err
	}
	status, err := c.c.JSON(ctx, "GET", path, nil, out)
	if status == http.StatusUnauthorized { // ask for a new one next time
		c.mu.Lock()
		c.token = ""
		c.mu.Unlock()
	}
	return status, err
}

func (c *client) Check(ctx context.Context) adapter.Health {
	c.mu.Lock()
	c.token = "" // the key itself is what's checked
	c.mu.Unlock()
	status, err := c.sign(ctx)
	if status == http.StatusUnauthorized {
		h := c.in.BadKey()
		if c.pin == "" {
			h.Fix = strings.TrimSpace(h.Fix + " If your key uses end-user subscriptions, it needs your subscriber PIN too.")
		}
		return h
	}
	if h, bad := c.in.Problem(status, err); bad {
		return h
	}
	if status != http.StatusOK {
		return c.in.BadKey()
	}
	return adapter.Health{State: adapter.OK, Message: "Connected"}
}

// orders are the ones that releases follow, by what TheTVDB calls them.
var orders = []struct{ kind, name string }{{"official", "Aired order"}, {"dvd", "DVD order"}, {"alternate", "Alternate order"}}

// series finds a show's number here, or 0 if it isn't there.
func (c *client) series(ctx context.Context, tvdb int, imdb string) (int, error) {
	if tvdb > 0 || imdb == "" {
		return tvdb, nil
	}
	var r struct {
		Data []struct {
			Series *struct {
				ID int `json:"id"`
			} `json:"series"`
		} `json:"data"`
	}
	status, err := c.get(ctx, "/search/remoteid/"+url.PathEscape(imdb), &r)
	if status == http.StatusNotFound {
		return 0, nil
	}
	if err := c.c.Need(status, err); err != nil {
		return 0, err
	}
	for _, x := range r.Data {
		if x.Series != nil {
			return x.Series.ID, nil
		}
	}
	return 0, nil
}

func (c *client) Orders(ctx context.Context, tvdb int, imdb string) ([]adapter.Order, error) {
	id, err := c.series(ctx, tvdb, imdb)
	if err != nil || id == 0 {
		return nil, err
	}
	var out []adapter.Order
	for n, o := range orders {
		list, err := c.episodes(ctx, id, o.kind)
		if err != nil {
			return nil, err
		}
		x := adapter.Order{Source: adapter.ByTVDB, Name: o.name, Aired: n == 0}
		for _, e := range list {
			if e.Season > 0 {
				x.Episodes = append(x.Episodes, adapter.Numbered{Season: e.Season, Number: e.Number, Title: e.Title, Aired: e.Aired, Runtime: e.Runtime})
			}
		}
		if len(x.Episodes) > 0 {
			out = append(out, x)
		} else if n == 0 {
			return nil, nil
		}
	}
	return out, nil
}

func (c *client) Episodes(ctx context.Context, tvdb int, imdb string) ([]adapter.Episode, error) {
	id, err := c.series(ctx, tvdb, imdb)
	if err != nil || id == 0 {
		return nil, err
	}
	return c.episodes(ctx, id, orders[0].kind)
}

func (c *client) episodes(ctx context.Context, id int, kind string) (out []adapter.Episode, _ error) {
	seen := map[[2]int]bool{}
	for page := range 40 { // of 500 each
		var r struct {
			Data struct {
				Episodes []struct {
					Season   int    `json:"seasonNumber"`
					Number   int    `json:"number"`
					Title    string `json:"name"`
					Overview string `json:"overview"`
					Aired    string `json:"aired"`
					Runtime  int    `json:"runtime"`
				} `json:"episodes"`
			} `json:"data"`
			Links struct {
				Next string `json:"next"`
			} `json:"links"`
		}
		status, err := c.get(ctx, fmt.Sprintf("/series/%d/episodes/%s/eng?page=%d", id, kind, page), &r)
		if status == http.StatusNotFound || status == http.StatusBadRequest { // it has no such order
			return out, nil
		}
		if err := c.c.Need(status, err); err != nil {
			return nil, err
		}
		for _, e := range r.Data.Episodes {
			if at := [2]int{e.Season, e.Number}; e.Season >= 0 && e.Number > 0 && !seen[at] {
				seen[at] = true
				if len(e.Aired) != 10 {
					e.Aired = ""
				}
				out = append(out, adapter.Episode(e))
			}
		}
		if r.Links.Next == "" || len(r.Data.Episodes) == 0 {
			return out, nil
		}
	}
	return nil, errors.New("TheTVDB's list of episodes doesn't end")
}
