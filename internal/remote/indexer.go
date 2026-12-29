package remote

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Slow is the same client for calls that wait for other services, such as a search on every indexer.
func (c *Client) Slow() *Client {
	h, s := *c.HTTP, *c
	h.Timeout = 100 * time.Second
	s.HTTP = &h
	return &s
}

// Key sends the key the way most indexers want it.
func Key(key string) func(*http.Request) {
	return func(r *http.Request) {
		q := r.URL.Query()
		q.Set("apikey", key)
		r.URL.RawQuery = q.Encode()
	}
}

// Follow downloads what a result links to. These links can carry an address that only works
// elsewhere, so only the part from one of the given paths on is used, always at the service's own address.
// If that sends it on to the indexer, it goes there without the key.
func (c *Client) Follow(ctx context.Context, link string, limit int64, paths ...string) (*http.Response, []byte, error) {
	if u, err := url.Parse(link); err == nil {
		p := u.EscapedPath()
		for _, x := range paths {
			if n := strings.Index(p, x); n >= 0 && !strings.Contains(u.Path, "..") {
				res, b, err := c.Raw(ctx, "GET", p[n:]+"?"+u.RawQuery, nil, limit)
				return c.Away(ctx, res, b, err, limit)
			}
		}
	}
	return nil, nil, errors.New("the indexer gave no usable link")
}
