// Package omdb gets IMDb's and Rotten Tomatoes' scores from the Open Movie Database, with a person's own
// key. It's sent only a title's public IMDb number, and its data is for personal use.
package omdb

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

const address = "https://www.omdbapi.com"

func Register(r *adapter.Registry, override string) {
	if override == "" {
		override = address
	}
	r.Register(adapter.Definition{Kind: adapter.Ratings, Type: "omdb", Name: "OMDb", Description: "Scores from IMDb and from Rotten Tomatoes' critics.",
		Fields: []adapter.Field{{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true,
			Help: "Free, for personal use. Choose the free account, and confirm the email that comes with the key.", Link: "https://www.omdbapi.com/apikey.aspx"}},
		New: func(v adapter.Values) (adapter.Service, error) {
			key := v["api_key"]
			return &client{remote.New("OMDb", override, false, func(r *http.Request) { q := r.URL.Query(); q.Set("apikey", key); r.URL.RawQuery = q.Encode() })}, nil
		}})
}

type client struct{ c *remote.Client }

type reply struct {
	Response string `json:"Response"`
	Error    string `json:"Error"`
	Score    string `json:"imdbRating"`
	Votes    string `json:"imdbVotes"`
	Ratings  []struct {
		Source string `json:"Source"`
		Value  string `json:"Value"`
	} `json:"Ratings"`
}

func (c *client) Check(ctx context.Context) adapter.Health {
	var r reply
	status, err := c.c.JSON(ctx, "GET", "/?i=tt0111161", nil, &r)
	if strings.Contains(strings.ToLower(r.Error), "limit") {
		return adapter.Health{State: adapter.Warning, Message: "Today's lookups are used up. Scores come back tomorrow."}
	}
	if h, bad := c.c.Problem(status, err); bad {
		return h
	}
	if status != 200 || r.Response != "True" {
		return c.c.BadKey()
	}
	return adapter.Health{State: adapter.OK, Message: "Connected"}
}

// Scores returns nil if OMDb doesn't have the title.
func (c *client) Scores(ctx context.Context, imdb string) (*adapter.Scores, error) {
	var r reply
	status, err := c.c.JSON(ctx, "GET", "/?i="+url.QueryEscape(imdb), nil, &r)
	if strings.Contains(strings.ToLower(r.Error), "limit") {
		return nil, &remote.Outage{Message: "OMDb's lookups for today are used up."}
	}
	if err := c.c.Need(status, err); err != nil {
		return nil, err
	}
	if r.Response != "True" {
		return nil, nil
	}
	s := &adapter.Scores{}
	s.IMDB, _ = strconv.ParseFloat(r.Score, 64) // "N/A" is none
	s.Votes, _ = strconv.Atoi(strings.ReplaceAll(r.Votes, ",", ""))
	for _, x := range r.Ratings {
		if n, err := strconv.Atoi(strings.TrimSuffix(x.Value, "%")); err == nil && x.Source == "Rotten Tomatoes" {
			s.Critics = &n
		}
	}
	return s, nil
}
