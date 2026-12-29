package remote

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

const hops = 5 // redirects to follow for one file

// Away follows the redirects in a reply. Prowlarr answers a download with the file's address on the
// indexer's own site, for Usenet always. That site gets a plain request: no key, cookie or
// address of where it came from. A reply that leads elsewhere, such as to a magnet link, is returned as it is.
func (c *Client) Away(ctx context.Context, res *http.Response, b []byte, err error, limit int64) (*http.Response, []byte, error) {
	plain := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for n := 0; err == nil && res.StatusCode >= 300 && res.StatusCode < 400; n++ {
		u, bad := res.Location()
		if bad != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			return res, b, nil
		}
		if n == hops {
			return nil, nil, errors.New("the indexer's link leads nowhere")
		}
		// The person's own service may point to another one at home. A site outside may not.
		if n > 0 && u.Host != res.Request.URL.Host && inside(ctx, u) {
			return nil, nil, errors.New("the indexer gave no usable link")
		}
		u.User = nil
		var req *http.Request
		if req, err = http.NewRequestWithContext(ctx, "GET", u.String(), nil); err != nil {
			return nil, nil, errors.New("the indexer gave no usable link")
		}
		req.Header.Set("User-Agent", "Cachearr")
		if res, err = plain.Do(req); err != nil {
			return nil, nil, clean(err)
		}
		b, err = io.ReadAll(io.LimitReader(res.Body, limit+1))
		res.Body.Close()
		if err == nil && int64(len(b)) > limit {
			err = errors.New("the reply was too large")
		}
	}
	return res, b, clean(err)
}

// inside reports whether an address is on the person's own network.
func inside(ctx context.Context, u *url.URL) bool {
	list, _ := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	for _, a := range list {
		if a.IP.IsPrivate() || a.IP.IsLoopback() || a.IP.IsLinkLocalUnicast() || a.IP.IsUnspecified() {
			return true
		}
	}
	return false
}
