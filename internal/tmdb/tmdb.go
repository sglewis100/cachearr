// Package tmdb gets movie details and artwork from TMDB, using each user's own key.
package tmdb

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

const (
	apiAddress   = "https://api.themoviedb.org"
	imageAddress = "https://image.tmdb.org"
)

func Register(r *adapter.Registry, override string) {
	api, images := apiAddress, imageAddress
	if override != "" {
		api, images = override, override
	}
	r.Register(adapter.Definition{Kind: adapter.Metadata, Type: "tmdb", Name: "TMDB", Description: "Movie details, release dates and artwork.",
		Fields: []adapter.Field{{Key: "api_key", Label: "API key", Type: adapter.Secret, Required: true,
			Help: "Free with a TMDB account. Either the API key or the longer read access token works.", Link: "https://www.themoviedb.org/settings/api"}},
		New: func(v adapter.Values) (adapter.Service, error) {
			key := v["api_key"]
			auth := remote.Bearer(key)
			if !strings.Contains(key, ".") { // the short, older kind of key goes in the address
				auth = func(r *http.Request) { q := r.URL.Query(); q.Set("api_key", key); r.URL.RawQuery = q.Encode() }
			}
			c := &client{remote.New("TMDB", api, false, auth), remote.New("TMDB", images, false, nil)}
			c.api.Texts = true
			return c, nil
		}})
}

type client struct{ api, images *remote.Client }

func (c *client) Check(ctx context.Context) adapter.Health {
	var r struct {
		Success *bool `json:"success"`
	}
	status, err := c.api.JSON(ctx, "GET", "/3/authentication", nil, &r)
	if h, bad := c.api.Problem(status, err); bad {
		return h
	}
	if status != 200 || r.Success != nil && !*r.Success {
		return c.api.BadKey()
	}
	return adapter.Health{State: adapter.OK, Message: "Connected"}
}

type images struct {
	Logos []struct {
		File     string  `json:"file_path"`
		Language string  `json:"iso_639_1"`
		Score    float64 `json:"vote_average"`
	} `json:"logos"`
}

// logo picks the best liked English one, or else one without a language. TMDB can't resize drawings (SVG).
func (x images) logo() string {
	best, top := "", -1.0
	for _, l := range x.Logos {
		score := l.Score
		if l.Language == "en" {
			score += 100
		}
		if strings.HasSuffix(l.File, ".png") && score > top {
			best, top = strings.TrimPrefix(l.File, "/"), score
		}
	}
	return best
}

type movie struct {
	ID       int    `json:"id"`
	IMDB     string `json:"imdb_id"`
	Title    string `json:"title"`
	Original string `json:"original_title"`
	Language string `json:"original_language"`
	Overview string `json:"overview"`
	Released string `json:"release_date"`
	Runtime  int    `json:"runtime"`
	Poster   string `json:"poster_path"`
	Backdrop string `json:"backdrop_path"`
	Images   images `json:"images"`
	Genres   []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Tagline    string  `json:"tagline"`
	Score      float64 `json:"vote_average"`
	Votes      int     `json:"vote_count"`
	Status     string  `json:"status"`
	Budget     int64   `json:"budget"`
	Collection *struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"belongs_to_collection"`
	Credits struct {
		Cast []struct {
			Name      string `json:"name"`
			Character string `json:"character"`
			Photo     string `json:"profile_path"`
		} `json:"cast"`
		Crew []struct {
			Name string `json:"name"`
			Job  string `json:"job"`
		} `json:"crew"`
	} `json:"credits"`
	Keywords struct {
		Keywords []struct {
			Name string `json:"name"`
		} `json:"keywords"`
	} `json:"keywords"`
	Titles struct {
		Titles []struct {
			Title string `json:"title"`
		} `json:"titles"`
	} `json:"alternative_titles"`
	Dates struct {
		Results []struct {
			Country string `json:"iso_3166_1"`
			Dates   []struct {
				Rating string `json:"certification"`
				Type   int    `json:"type"`
				Date   string `json:"release_date"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
}

func (m movie) convert() adapter.Movie {
	o := adapter.Movie{TMDB: m.ID, IMDB: m.IMDB, Title: m.Title, Original: m.Original, Language: m.Language, Overview: m.Overview, Runtime: m.Runtime,
		Poster: strings.TrimPrefix(m.Poster, "/"), Backdrop: strings.TrimPrefix(m.Backdrop, "/"), Logo: m.Images.logo()}
	if len(m.Released) >= 10 {
		o.Cinema = m.Released[:10]
		o.Year, _ = strconv.Atoi(m.Released[:4])
	}
	for _, g := range m.Genres {
		o.Genres = append(o.Genres, g.Name)
	}
	for _, t := range m.Titles.Titles {
		o.Aliases = append(o.Aliases, t.Title)
	}
	earliest := func(p *string, d string) {
		if *p == "" || d < *p {
			*p = d
		}
	}
	for _, country := range m.Dates.Results {
		for _, d := range country.Dates {
			if country.Country == "US" && o.Rating == "" {
				o.Rating = d.Rating
			}
			if len(d.Date) < 10 {
				continue
			}
			switch d.Type {
			case 4, 6: // digital, or shown on TV
				earliest(&o.Digital, d.Date[:10])
			case 5:
				earliest(&o.Physical, d.Date[:10])
			}
		}
	}
	o.Tagline, o.Score, o.Votes, o.Stage, o.Budget = m.Tagline, m.Score, m.Votes, m.Status, m.Budget
	if m.Collection != nil && m.Collection.ID > 0 {
		o.Collection = &adapter.Collection{ID: m.Collection.ID, Name: m.Collection.Name}
	}
	o.Directors, o.Writers, o.Producers = m.crew("Director"), m.crew("Screenplay"), m.crew("Producer")
	if len(o.Writers) == 0 {
		o.Writers = m.crew("Writer")
	}
	if len(o.Writers) == 0 {
		o.Writers = m.crew("Writer")
	}
	for n, p := range m.Credits.Cast { // TMDB lists the leads first
		if n == 15 {
			break
		}
		o.Cast = append(o.Cast, adapter.Person{Name: p.Name, Role: p.Character, Photo: strings.TrimPrefix(p.Photo, "/")})
	}
	for _, k := range m.Keywords.Keywords {
		o.Keywords = append(o.Keywords, k.Name)
	}
	return o
}

func (m movie) crew(job string) (names []string) {
	for _, p := range m.Credits.Crew {
		if p.Job == job && !slices.Contains(names, p.Name) {
			names = append(names, p.Name)
		}
	}
	return names
}

func (c *client) SearchMovies(ctx context.Context, query string) ([]adapter.Movie, error) {
	q := url.Values{"query": {query}, "include_adult": {"false"}}
	// "Dune 2021" should find the 2021 movie.
	if w := strings.Fields(query); len(w) > 1 {
		if y := strings.Trim(w[len(w)-1], "()"); len(y) == 4 && (strings.HasPrefix(y, "19") || strings.HasPrefix(y, "20")) {
			if _, err := strconv.Atoi(y); err == nil {
				out, err := c.search(ctx, url.Values{"query": {strings.Join(w[:len(w)-1], " ")}, "include_adult": {"false"}, "year": {y}})
				if err != nil || len(out) > 0 {
					return out, err
				}
			}
		}
	}
	return c.search(ctx, q)
}

func (c *client) search(ctx context.Context, q url.Values) ([]adapter.Movie, error) {
	var r struct {
		Results []movie `json:"results"`
	}
	if err := c.api.Need(c.api.JSON(ctx, "GET", "/3/search/movie?"+q.Encode(), nil, &r)); err != nil {
		return nil, err
	}
	out := []adapter.Movie{}
	for _, m := range r.Results {
		out = append(out, m.convert())
	}
	return out, nil
}

// Movie returns nil if TMDB no longer has the movie.
func (c *client) Movie(ctx context.Context, id int) (*adapter.Movie, error) {
	var m movie
	status, err := c.api.JSON(ctx, "GET", fmt.Sprintf("/3/movie/%d?append_to_response=release_dates,alternative_titles,credits,keywords,images&include_image_language=en,null", id), nil, &m)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	o := m.convert()
	return &o, nil
}

func (c *client) Collection(ctx context.Context, id int) ([]adapter.Movie, error) {
	return c.some(ctx, fmt.Sprintf("/3/collection/%d", id))
}

func (c *client) Recommended(ctx context.Context, id int) ([]adapter.Movie, error) {
	return c.some(ctx, fmt.Sprintf("/3/movie/%d/recommendations", id))
}

// some reads a short list of movies. A list TMDB no longer has is empty.
func (c *client) some(ctx context.Context, path string) ([]adapter.Movie, error) {
	var r struct {
		Results []movie `json:"results"`
		Parts   []movie `json:"parts"`
	}
	status, err := c.api.JSON(ctx, "GET", path, nil, &r)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err := c.api.Need(status, err); err != nil {
		return nil, err
	}
	out := []adapter.Movie{}
	for _, m := range append(r.Results, r.Parts...) {
		if m.ID > 0 && m.Title != "" {
			out = append(out, m.convert())
		}
	}
	return out, nil
}

func (c *client) Image(ctx context.Context, size, file string) ([]byte, error) {
	res, b, err := c.images.Raw(ctx, "GET", "/t/p/"+size+"/"+file, nil, 12<<20)
	if err != nil {
		return nil, c.images.Need(0, err)
	}
	if err := c.images.Need(res.StatusCode, nil); err != nil {
		return nil, err
	}
	if !strings.HasPrefix(http.DetectContentType(b), "image/") {
		return nil, &remote.Outage{Message: "TMDB sent something that isn't a picture."}
	}
	return b, nil
}
