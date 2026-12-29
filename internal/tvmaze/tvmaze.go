// Package tvmaze gets exact air times from TVmaze, since TMDB gives only dates. TVmaze needs no
// key, and is sent only a show's public TVDB or IMDb number. Its data is licensed CC BY-SA.
package tvmaze

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"cachearr/internal/remote"
)

const address = "https://api.tvmaze.com"

type Client struct{ c *remote.Client }

func New(override string) *Client {
	if override == "" {
		override = address
	}
	return &Client{remote.New("TVmaze", override, false, nil)}
}

// Airing is an episode as TVmaze numbers it: when it starts, and how long it lasts.
type Airing struct {
	Season, Number int
	Title          string
	Aired          string // YYYY-MM-DD
	Starts         time.Time
	Runtime        int
}

var place = regexp.MustCompile(`/shows/(\d+)$`)

// Times returns the episodes in their order there. A show TVmaze doesn't have gives none.
func (t *Client) Times(ctx context.Context, tvdb int, imdb string) ([]Airing, error) {
	q := ""
	switch {
	case tvdb > 0:
		q = fmt.Sprintf("thetvdb=%d", tvdb)
	case imdb != "":
		q = "imdb=" + url.QueryEscape(imdb)
	default:
		return nil, nil
	}
	res, _, err := t.c.Raw(ctx, "GET", "/lookup/shows?"+q, nil, 1<<20)
	if err != nil {
		return nil, t.c.Need(0, err)
	}
	m := place.FindStringSubmatch(res.Header.Get("Location"))
	if m == nil {
		return nil, nil
	}
	var list []struct {
		Season  int    `json:"season"`
		Number  int    `json:"number"`
		Title   string `json:"name"`
		Aired   string `json:"airdate"`
		Starts  string `json:"airstamp"` // empty if unknown
		Runtime int    `json:"runtime"`
	}
	if err := t.c.Need(t.c.JSON(ctx, "GET", "/shows/"+m[1]+"/episodes", nil, &list)); err != nil {
		return nil, err
	}
	var out []Airing
	for _, e := range list {
		if e.Number > 0 {
			at, _ := time.Parse(time.RFC3339, e.Starts)
			out = append(out, Airing{e.Season, e.Number, e.Title, e.Aired, at, e.Runtime})
		}
	}
	return out, nil
}
