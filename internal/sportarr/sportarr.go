// Package sportarr reads sports schedules from sportarr.net, which asks for no key and lets free projects
// that people run for themselves use it, up to 120 requests a minute and 2,000 an hour. Only what a person
// follows is read, and nothing about them is sent. Its addresses that collect usage data are never called.
package sportarr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"cachearr/internal/remote"
)

const (
	address = "https://sportarr.net"
	api     = "/api/public/v1/"
	page    = 100
	hourly  = 1500 // stays well under what they allow
)

// Hosts are where pictures may come from.
var hosts = map[string]bool{"sportarr.net": true, "r2.thesportsdb.com": true, "www.thesportsdb.com": true}

type Client struct {
	c    *remote.Client
	pics *http.Client
	Gap  time.Duration // between two requests
	fake string        // the host of a stand-in, for tests

	mu   sync.Mutex
	last time.Time
	hour []time.Time // when the latest requests were sent
}

func New(override string) *Client {
	c := &Client{Gap: 550 * time.Millisecond}
	if override == "" {
		override = address
	} else if u, err := url.Parse(override); err == nil {
		c.fake = u.Host
	}
	c.c = remote.New("Sportarr", override, false, nil)
	c.pics = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !c.allowed(r.URL) {
			return errors.New("sent on to another site")
		}
		return nil
	}}
	return c
}

type League struct {
	ID     string   `json:"shortId"`
	Name   string   `json:"name"`
	Sport  string   `json:"sportName"`
	Logo   string   `json:"logoUrl"`
	Others []string `json:"alternateNames"`
	Active bool     `json:"isActive"`
}

type Team struct {
	ID   string `json:"shortId"`
	Name string `json:"name"`
	Logo string `json:"logoUrl"`
}

type Event struct {
	ID       string `json:"shortId"`
	Name     string `json:"name"`
	Season   string `json:"seasonName"`
	Venue    string `json:"venueName"`
	Start    string `json:"scheduledStart"` // UTC; midnight without a time zone when it isn't known
	Day      string `json:"broadcastDate"`
	Zone     string `json:"broadcastTimezone"`
	Status   string `json:"status"`
	Round    string `json:"round"`
	Code     string `json:"episodeCode"`
	Poster   string `json:"posterUrl"`
	Thumb    string `json:"thumbUrl"`
	Fanart   string `json:"fanartUrl"`
	Home     string `json:"homeTeamName"`
	Away     string `json:"awayTeamName"`
	HomeLogo string `json:"homeTeamBadgeUrl"`
	AwayLogo string `json:"awayTeamBadgeUrl"`
	HomeGot  Score  `json:"homeScore"`
	AwayGot  Score  `json:"awayScore"`
}

// Score is what a side got. It's sent as text, a number or nothing, and in cricket it's more than a number.
type Score string

func (s *Score) UnmarshalJSON(b []byte) error {
	*s = Score(strings.TrimSpace(strings.Trim(string(b), `"`)))
	if *s == "null" {
		*s = ""
	}
	return nil
}

// Starts is when it begins, or zero if only the day is known.
func (e *Event) Starts() time.Time {
	t, err := time.Parse(time.RFC3339, e.Start)
	if err != nil || (e.Zone == "" || e.Zone == "UTC") && t.Hour() == 0 && t.Minute() == 0 {
		return time.Time{}
	}
	return t
}

// Off reports whether it isn't taking place, or not on this day.
func (e *Event) Off() bool {
	s := strings.ToLower(e.Status)
	return strings.Contains(s, "postpon") || strings.Contains(s, "cancel") || strings.Contains(s, "abandon")
}

// turn waits until another request may be sent.
func (c *Client) turn(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	for len(c.hour) > 0 && now.Sub(c.hour[0]) > time.Hour {
		c.hour = c.hour[1:]
	}
	if len(c.hour) >= hourly {
		c.mu.Unlock()
		return &remote.Outage{Message: "Sportarr has been asked a lot in the past hour. Cachearr goes on a little later."}
	}
	at := c.last.Add(c.Gap)
	if at.Before(now) {
		at = now
	}
	c.last, c.hour = at, append(c.hour, at)
	c.mu.Unlock()
	select {
	case <-time.After(time.Until(at)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	if err := c.turn(ctx); err != nil {
		return err
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return c.c.Need(c.c.JSON(ctx, "GET", api+path, nil, out))
}

type list[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
}

func all[T any](ctx context.Context, c *Client, path string, q url.Values, most int) (out []T, whole bool, err error) {
	for n := 1; n <= most; n++ {
		var l list[T]
		q.Set("page", fmt.Sprint(n))
		q.Set("page_size", fmt.Sprint(page))
		if err := c.get(ctx, path, q, &l); err != nil {
			return nil, false, err
		}
		out = append(out, l.Items...)
		if len(out) >= l.Total || len(l.Items) == 0 {
			return out, true, nil
		}
	}
	return out, false, nil
}

func (c *Client) Leagues(ctx context.Context) ([]League, error) {
	l, _, err := all[League](ctx, c, "leagues", url.Values{}, 30)
	return l, err
}

func (c *Client) Teams(ctx context.Context, league string) ([]Team, error) {
	l, _, err := all[Team](ctx, c, "leagues/"+url.PathEscape(league)+"/teams", url.Values{}, 10)
	return l, err
}

// Events reads what a league has between two days, either of which can be empty. Backwards starts at the latest.
// It gives at most this many hundred, and says whether that was all.
func (c *Client) Events(ctx context.Context, league, team, from, to string, backwards bool, most int) ([]Event, bool, error) {
	q := url.Values{"league": {league}, "order": {"asc"}}
	for k, v := range map[string]string{"team": team, "from": from, "to": to} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if backwards {
		q.Set("order", "desc")
	}
	return all[Event](ctx, c, "events", q, most)
}

// Found is a league or team that a search found. A team says nothing about its leagues.
type Found struct {
	Kind string `json:"entityType"`
	ID   string `json:"shortId"`
	Name string `json:"name"`
}

func (c *Client) Search(ctx context.Context, words string) ([]Found, error) {
	var out struct {
		Results []Found `json:"results"`
	}
	err := c.get(ctx, "search", url.Values{"q": {words}, "types": {"team"}, "limit": {"25"}}, &out)
	return out.Results, err
}

// TeamEvents gives a few events of a team in any league, the latest first.
func (c *Client) TeamEvents(ctx context.Context, team string) ([]struct {
	Event
	League string `json:"leagueName"`
}, error) {
	var l list[struct {
		Event
		League string `json:"leagueName"`
	}]
	err := c.get(ctx, "events", url.Values{"team": {team}, "order": {"desc"}, "page": {"1"}, "page_size": {"50"}}, &l)
	return l.Items, err
}

func (c *Client) allowed(u *url.URL) bool {
	return u.Scheme == "https" && hosts[u.Hostname()] || c.fake != "" && u.Host == c.fake
}

// Picture downloads one, as a JPEG, PNG or WebP.
func (c *Client) Picture(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || !c.allowed(u) || strings.EqualFold(path.Ext(u.Path), ".svg") {
		return nil, errors.New("not an address pictures may come from")
	}
	if err := c.turn(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Cachearr")
	res, err := c.pics.Do(req)
	if err != nil {
		return nil, &remote.Outage{Message: "A picture couldn't be downloaded."}
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 12<<20))
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, &remote.Outage{Message: "A picture couldn't be downloaded."}
	}
	return b, nil
}
