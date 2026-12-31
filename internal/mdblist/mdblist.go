// Package mdblist reads lists from MDBList through its API, with a person's own key.
package mdblist

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

const Address = "https://api.mdblist.com"

// most is how many titles of a list are kept.
const most = 200

func Register(r *adapter.Registry, override string) {
	r.Register(adapter.Definition{Kind: adapter.Lists, Type: "mdblist", Name: "MDBList", Description: "Charts of what's popular, and collections such as the Marvel movies.",
		Fields: []adapter.Field{{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true,
			Help: "Free with an MDBList account. Open Preferences there and look for API Access.", Link: "https://mdblist.com/preferences/"}},
		New: func(v adapter.Values) (adapter.Service, error) { return Open(override, v["api_key"]), nil }})
}

// Open uses MDBList with a key. The address is only given for tests.
func Open(address, key string) adapter.ListSource {
	if address == "" {
		address = Address
	}
	return &client{remote.New("MDBList", address, false, func(r *http.Request) { q := r.URL.Query(); q.Set("apikey", key); r.URL.RawQuery = q.Encode() })}
}

type client struct{ c *remote.Client }

func (c *client) get(ctx context.Context, where string, out any) error {
	status, err := c.c.JSON(ctx, "GET", where, nil, out)
	return c.need(status, err)
}

func (c *client) need(status int, err error) error {
	if err == nil && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return &remote.Outage{Message: "MDBList didn't accept the key. Copy it again, or make a new one there."}
	}
	if status == http.StatusTooManyRequests {
		return &remote.Outage{Message: "MDBList's requests for now are used up. Cachearr tries again later."}
	}
	return c.c.Need(status, err)
}

func (c *client) Check(ctx context.Context) adapter.Health {
	var u struct {
		Username string `json:"username"`
		Name     string `json:"name"`
	}
	status, err := c.c.JSON(ctx, "GET", "/user", nil, &u)
	if err == nil && status == http.StatusForbidden {
		return c.c.BadKey()
	}
	if h, bad := c.c.Problem(status, err); bad {
		return h
	}
	if status != 200 {
		return c.c.BadKey()
	}
	return adapter.Health{State: adapter.OK, Message: "Connected"}
}

// item is a title in any of its answers. What can come in several shapes is read by hand.
type item struct {
	ID     int             `json:"id"`
	Title  string          `json:"title"`
	Media  string          `json:"mediatype"`
	Year   int             `json:"release_year"`
	Short  int             `json:"year"`
	Poster json.RawMessage `json:"poster"`
	Genres json.RawMessage `json:"genres"`
	IDs    struct {
		TMDB json.RawMessage `json:"tmdb"`
	} `json:"ids"`
}

func (x item) convert(kind string) (adapter.Listed, bool) {
	o := adapter.Listed{Kind: kind, TMDB: x.ID, Title: strings.TrimSpace(x.Title), Year: x.Year, Poster: poster(x.Poster), Genres: names(x.Genres)}
	if o.Year == 0 {
		o.Year = x.Short
	}
	var n json.Number
	if json.Unmarshal(x.IDs.TMDB, &n) == nil && n != "" {
		if v, err := n.Int64(); err == nil {
			o.TMDB = int(v)
		}
	}
	if x.Media == "movie" || x.Media == "show" {
		o.Kind = x.Media
	}
	return o, o.TMDB > 0 && o.Title != "" && (o.Kind == "movie" || o.Kind == "show")
}

// poster gives the name of a picture at TMDB. Pictures kept anywhere else aren't used, as that place would
// then be asked for them.
func poster(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	if !strings.HasPrefix(s, "/") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() != "image.tmdb.org" {
			return ""
		}
		s = u.Path
	}
	return path.Base(s)
}

// names reads genres, which are words, or things with a word in them.
func names(raw json.RawMessage) []string {
	var list []any
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var out []string
	for _, x := range list {
		if m, ok := x.(map[string]any); ok {
			for _, k := range []string{"title", "name", "genre"} {
				if s, ok := m[k].(string); ok {
					x = s
					break
				}
			}
		}
		if s, ok := x.(string); ok && s != "" {
			if s = title(s); !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// alike are the genres MDBList has under two names, or that need capitals.
var alike = map[string]string{"Sci Fi": "Science Fiction", "Reality Tv": "Reality", "Talk Show": "Talk", "Tv Movie": "TV Movie"}

// title makes "science-fiction" into "Science Fiction", so every list says it the same way. The many kinds of
// anime are all Anime.
func title(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "anime") {
		return "Anime"
	}
	w := strings.Fields(strings.ReplaceAll(s, "-", " "))
	for i, x := range w {
		if x != "and" {
			w[i] = strings.ToUpper(x[:1]) + x[1:]
		}
	}
	s = strings.Join(w, " ")
	if a := alike[s]; a != "" {
		return a
	}
	return s
}

// strange is for an answer without a list in it, which isn't the same as an empty list.
var strange = &remote.Outage{Message: "MDBList's answer had no list in it."}

func (c *client) items(ctx context.Context, where string, kind string) ([]adapter.Listed, error) {
	var r struct {
		Movies []item `json:"movies"`
		Shows  []item `json:"shows"`
	}
	sep := "?"
	if strings.Contains(where, "?") {
		sep = "&"
	}
	if err := c.get(ctx, fmt.Sprintf("%s%slimit=%d&append_to_response=poster,genres", where, sep, most), &r); err != nil {
		return nil, err
	}
	if r.Movies == nil && r.Shows == nil {
		return nil, strange
	}
	out := []adapter.Listed{}
	for _, part := range []struct {
		kind string
		list []item
	}{{"movie", r.Movies}, {"show", r.Shows}} {
		if kind != "" && kind != part.kind {
			continue
		}
		for _, x := range part.list {
			if t, ok := x.convert(part.kind); ok {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

func (c *client) Official(ctx context.Context, slug, kind string) ([]adapter.Listed, error) {
	return c.items(ctx, "/lists/official/"+url.PathEscape(slug)+"/items?mediatype="+kind, kind)
}

func (c *client) Items(ctx context.Context, list int) ([]adapter.Listed, error) {
	return c.items(ctx, fmt.Sprintf("/lists/%d/items", list), "")
}

func (c *client) Streaming(ctx context.Context, kind string, days int, country, provider string) ([]adapter.Listed, error) {
	q := url.Values{"rank": {fmt.Sprint(days)}, "country": {country}}
	if provider != "" {
		q.Set("provider", provider)
	}
	var r struct {
		Results []item `json:"results"`
	}
	if err := c.get(ctx, "/justwatch/streaming-charts/"+kind+"?"+q.Encode(), &r); err != nil {
		return nil, err
	}
	if r.Results == nil {
		return nil, strange
	}
	out := []adapter.Listed{}
	for _, x := range r.Results {
		if t, ok := x.convert(kind); ok { // without a TMDB number there's nothing to add
			out = append(out, t)
		}
	}
	return out, nil
}

func (c *client) Franchises(ctx context.Context, kind string, tmdb int) ([]adapter.Franchise, error) {
	var r struct {
		Franchises []struct {
			List   int             `json:"list_id"`
			Kind   string          `json:"kind"`
			Name   string          `json:"name"`
			Poster json.RawMessage `json:"poster"`
		} `json:"franchises"`
	}
	status, err := c.c.JSON(ctx, "GET", fmt.Sprintf("/tmdb/%s/%d?append_to_response=franchises", kind, tmdb), nil, &r)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := c.need(status, err); err != nil {
		return nil, err
	}
	var out []adapter.Franchise
	for _, f := range r.Franchises {
		if f.List > 0 && f.Name != "" {
			out = append(out, adapter.Franchise{List: f.List, Universe: f.Kind == "universe", Name: f.Name, Poster: poster(f.Poster)})
		}
	}
	return out, nil
}

func (c *client) Own(ctx context.Context) ([]adapter.OwnList, error) {
	type list struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		By    string `json:"user_name"`
		Items int    `json:"items"`
	}
	var mine []list
	if err := c.get(ctx, "/lists/user", &mine); err != nil {
		return nil, err
	}
	var liked struct {
		Lists []list `json:"lists"`
	}
	if err := c.get(ctx, "/lists/liked", &liked); err != nil {
		return nil, err
	}
	out, seen := []adapter.OwnList{}, map[int]bool{}
	for n := range mine {
		mine[n].By = ""
	}
	for _, x := range append(mine, liked.Lists...) {
		if x.ID > 0 && x.Name != "" && !seen[x.ID] {
			seen[x.ID] = true
			out = append(out, adapter.OwnList{ID: x.ID, Name: x.Name, By: x.By, Count: x.Items})
		}
	}
	return out, nil
}
